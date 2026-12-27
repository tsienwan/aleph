package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 下载之前先定好存成什么：从资源名认出片名、书名（names 包），拿去和资料库核对（check），
// 再看所选的目录里是不是已经有这一部的文件夹（homeFor）。页面看到的“会存成”和提交时真正用的是同一个结果。
//
// 资料库只在打开弹窗、交出下载时才问；搜出几百条时一条都不问。任何时候都不自动拿第一条：
// 名字、类型、年份（书是作者）都对得上，而且只有一部，才算认准。

const (
	matchTimeout = 10 * time.Second // 网页上核对最多等多久
	findTTL      = time.Hour        // 同样的搜索词多久以内用上次的结果
	placeTTL     = 10 * time.Minute // Lumibox 支不支持整理名字，记多久
	placeWait    = 5 * time.Second  // 问它支不支持最多等多久：不能拖慢搜索
	matchMax     = 12               // 一次最多给页面几部候选
)

// 核对的结果。
const (
	matchOK         = "ok"         // 认准了
	matchMaybe      = "maybe"      // 只有一个候选，要人点“就是它”
	matchPick       = "pick"       // 几部同名，要人选
	matchNone       = "none"       // 没对上，先按资源名里的
	matchDown       = "down"       // 资料库连不上，先按资源名里的
	matchTaken      = "taken"      // 标准的名字被另一部占着，要换个名字
	matchOwn        = "own"        // 按用户自己写的
	matchRules      = "rules"      // 只按资源名拆的，没有去核对
	matchOther      = "other"      // “其他”：不核对，原样存
	matchRemembered = "remembered" // 用户明确记过的名字
)

// saveAs 是定好的一种存法：核对时给页面，按“下载”时页面原样交回来。
// 漫画、小说的 season 是第几卷，episode 是第几话。没写的数字是 null，和第 0 季分得开。
type saveAs struct {
	Kind        names.Kind `json:"kind"` // movie | series | comic | novel | other
	Title       string     `json:"title"`
	Author      string     `json:"author"`
	Year        int        `json:"year"` // 0 是不知道
	Season      *int       `json:"season"`
	SeasonTo    *int       `json:"season_to"`
	Episode     *int       `json:"episode"`
	EpisodeTo   *int       `json:"episode_to"`
	Point       int        `json:"point"` // 第 7.5 话是 episode 7、point 5
	Loose       bool       `json:"loose"` // 只归到一个文件夹，里面的名字都不动
	Unsure      bool       `json:"unsure"`
	Source      string     `json:"source"`
	ID          string     `json:"id"`
	FolderStyle string     `json:"folder_style,omitempty"` // 空为自动，title 仅片名，year 片名加年份；只影响最外层目录
	Folder      string     `json:"folder"`                 // 在所选目录里的哪个文件夹；“其他”是空的
	Lang        string     `json:"lang"`
	Scope       string     `json:"scope,omitempty"` // 预览时的连接，换过以后要重新确认
}

func saveOf(t names.Target, source, id, lang string) saveAs {
	return saveAs{Kind: t.Kind, Title: names.Clean(t.Title), Author: t.Author, Year: t.Year, Season: t.Season, SeasonTo: t.SeasonTo,
		Episode: t.Episode, EpisodeTo: t.EpisodeTo, Point: t.Point, Loose: t.Loose, Unsure: t.Unsure, Source: source, ID: id, Lang: lang}
}

// target 是换回 names 用的样子；片名、作者重新清理过。ext 是资源名自己带着的扩展名。
func (s saveAs) target(ext string) names.Target {
	t := names.Target{Kind: s.Kind, Title: names.Clean(s.Title), Year: s.Year, Ext: ext}
	switch {
	case s.Kind == names.Other || s.Kind == names.Movie:
		return t
	case s.Kind.Book():
		t.Year, t.Author, t.Point, t.Unsure = 0, names.Author(s.Author), s.Point, s.Unsure
	}
	if t.Loose = s.Loose; !t.Loose {
		t.Season, t.SeasonTo, t.Episode, t.EpisodeTo = s.Season, s.SeasonTo, s.Episode, s.EpisodeTo
	}
	return t
}

// check 核对页面交来的存法写得对不对，返回哪里不对。
func (s saveAs) check() (code, msg string) {
	most, both := 99, s.Episode != nil && s.EpisodeTo != nil && *s.EpisodeTo < *s.Episode || s.Season != nil && s.SeasonTo != nil && *s.SeasonTo < *s.Season
	if s.Kind.Book() {
		most = 9999
	}
	in := func(n *int, most int) bool { return n == nil || *n >= 0 && *n <= most }
	switch {
	case !slices.Contains([]names.Kind{names.Movie, names.Series, names.Comic, names.Novel, names.Other}, s.Kind) ||
		s.Lang != "" && !langRe.MatchString(s.Lang) || len(s.Folder) > 255 || s.Folder != "" && !validName(s.Folder):
		return "bad_request", "要存成的样子不对。"
	case len(s.Title) > 1000 || s.Kind != names.Other && names.Clean(s.Title) == "":
		return "bad_work_title", "写个名字，最多三十个字左右。"
	case s.Year != 0 && (s.Year < 1900 || s.Year > 2099) || s.Year == 0 && s.FolderStyle == "year":
		return "bad_year", "年份写四位数，不知道就空着。"
	case s.FolderStyle != "" && mediaOf(s.Kind) != "video" || !store.ValidFolderStyle(s.FolderStyle, s.Year):
		return "bad_request", "请核对作品目录格式和年份。"
	case !in(s.Season, most) || !in(s.SeasonTo, most) || !in(s.Episode, 9999) || !in(s.EpisodeTo, 9999) || both ||
		s.SeasonTo != nil && s.Season == nil || s.EpisodeTo != nil && s.Episode == nil || s.Point < 0 || s.Point > 9:
		return "bad_unit", "季、集、卷、话写数字，几卷写成 1-12，不知道就空着。"
	case (s.Source != "" || s.ID != "") && !(pick{kind: mediaOf(s.Kind), source: s.Source, id: s.ID}).valid():
		return "bad_request", "选的这一条不对。"
	}
	return "", ""
}

// mediaOf 是一种资源放在哪一类媒体库里；“其他”不进媒体库。
func mediaOf(k names.Kind) string {
	switch k {
	case names.Movie, names.Series:
		return "video"
	case names.Comic, names.Novel:
		return string(k)
	}
	return ""
}

// ---------- Lumibox 支不支持 ----------

// placing 记着 Lumibox 支不支持按标准的名字存，免得每次搜索都去问。
type placing struct {
	mu  sync.Mutex
	of  store.Lumibox // 问的是哪个 Lumibox
	at  time.Time
	yes bool
}

// canPlace 说 Lumibox 能不能整理名字：ok 能，old 是旧版，空的是没连上、还不知道。
func (a *lb) canPlace(ctx context.Context) string {
	word := map[bool]string{true: "ok", false: "old"}
	cfg := a.o.Store.Lumibox()
	if cfg.URL == "" {
		return ""
	}
	p := &a.placed
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.of.URL == cfg.URL && p.of.Token == cfg.Token && time.Since(p.at) < placeTTL {
		return word[p.yes]
	}
	ctx, cancel := context.WithTimeout(ctx, placeWait)
	defer cancel()
	info, err := lumibox.New(cfg.URL, cfg.Token).Token(ctx)
	if err != nil {
		return ""
	}
	p.of, p.at, p.yes = cfg, time.Now(), info.OfflinePlace > 0
	return word[p.yes]
}

// ---------- 认资源名 ----------

// shelf 是这个目录属于哪种书库：漫画库或小说库，等于库目录或在它下面都算。几种库都占着、或者是视频库时是空的。
func shelf(l store.Libraries, dst string) names.Kind {
	best, kind, tie := 0, "", false
	for _, k := range []string{"video", "comic", "novel"} {
		long := 0
		for _, d := range l.Of(k) {
			if within(dst, d) {
				long = max(long, len(d))
			}
		}
		if long == 0 {
			continue
		}
		if tie = long == best; long > best {
			best, kind = long, k
		}
	}
	if tie || kind == "video" {
		return ""
	}
	return names.Kind(kind)
}

// read 认一个资源名。as 是用户自己选的类型，没选时看名字、索引的分类和要存到哪里。
func (a *lb) read(title string, cats []int, as names.Kind, dst string) names.Guess {
	if as != "" {
		return names.ParseAs(title, cats, as)
	}
	return names.ParseIn(title, cats, shelf(a.libraries(), dst))
}

// linkName 从磁力链的 dn 或者网址里的文件名取出资源名；不是链接的原样返回，链接里没有名字时是空的。
func linkName(s string) string {
	if !validLink(s) {
		return s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	if strings.EqualFold(u.Scheme, "magnet") {
		return strings.TrimSpace(u.Query().Get("dn"))
	}
	name := path.Base(u.Path)
	if name == "/" || name == "." {
		return ""
	}
	if n := len(name) - len(".torrent"); n > 0 && strings.EqualFold(name[n:], ".torrent") {
		name = name[:n]
	}
	return name
}

// ---------- 资料库 ----------

// work 是资料库里的一部作品，核对用的样子。
type work struct {
	metaResult
	kind   names.Kind // 空的是来源没说
	title  string     // 起文件夹名用的：去掉了季
	year   int        // 首播、上映的年份；0 是不知道
	season *int       // Bangumi 一季一个条目，这是条目名里写的季
	lone   bool       // 只找到后面某一季的条目，没有第一季的
}

// metaFind 在一个来源里搜，同样的词一小时内用上次的结果；搜到的每一条也记下来，选中时不用再取一遍。
func (a *lb) metaFind(ctx context.Context, source, media, q, lang string) ([]metaResult, error) {
	if r := []rune(q); len(r) > 100 {
		q = string(r[:100])
	}
	key := strings.Join([]string{source, media, q, textLang(lang)}, "\x00")
	if v, ok := a.looked.get(key); ok {
		return v.([]metaResult), nil
	}
	var list []metaResult
	var err error
	switch {
	case a.demo():
		list, err = demoFind(ctx, source, media, q)
	case source == "tmdb":
		list, err = tmdbSearch(ctx, a.o.Store.Get().Meta.TMDBKey, q, lang)
	case source == "bangumi":
		list, err = bgmSearch(ctx, media, q, lang)
	case source == "openlibrary":
		list, err = olSearch(ctx, q)
	default:
		err = errors.New("不认识的来源")
	}
	if err != nil {
		return nil, err
	}
	a.looked.put(key, list, findTTL)
	for _, r := range list {
		a.looked.put(oneKey(r.Source, r.ID, lang), r, findTTL)
	}
	return list, nil
}

func oneKey(source, id, lang string) string {
	return strings.Join([]string{"one", source, id, textLang(lang)}, "\x00")
}

// metaOne 按来源和编号取一条：刚搜到过的用记着的，不然去问一次。
func (a *lb) metaOne(ctx context.Context, source, id, lang string) (metaResult, error) {
	if v, ok := a.looked.get(oneKey(source, id, lang)); ok {
		return v.(metaResult), nil
	}
	return a.fetchInfo(ctx, source, id, lang)
}

// workOf 把一条搜索结果换成核对用的样子。media 是 video、comic 或 novel。
func workOf(r metaResult, media string) work {
	w := work{metaResult: r, title: r.Title}
	w.year, _ = strconv.Atoi(r.Year)
	switch r.Source {
	case "tmdb":
		if w.kind = names.Movie; strings.HasPrefix(r.ID, "tv:") {
			w.kind = names.Series
		}
	case "openlibrary":
		w.kind = names.Novel
	default:
		w.kind = bgmKind(r.Platform, media)
	}
	if r.Source == "bangumi" && w.kind != names.Movie && media == "video" {
		w.title, w.season = names.SplitSeason(r.Title)
		all := make([]string, 0, len(r.names))
		for _, n := range r.names {
			base, season := names.SplitSeason(n)
			if all = append(all, base); w.season == nil {
				w.season = season
			}
		}
		w.names = all
	}
	return w
}

// bgmKind 是 Bangumi 的分类对应的类型；没写、写得含糊的返回空。
func bgmKind(platform, media string) names.Kind {
	if platform == "" || platform == "其他" {
		return ""
	}
	if media == "video" {
		if slices.Contains([]string{"剧场版", "劇場版", "电影", "電影"}, platform) {
			return names.Movie
		}
		return names.Series
	}
	switch platform {
	case "漫画", "漫畫":
		return names.Comic
	case "小说", "小說", "轻小说", "輕小說":
		return names.Novel
	}
	return names.Other // 画集、公式书
}

func (w work) named(titles ...string) bool {
	return slices.ContainsFunc(titles, func(t string) bool {
		return slices.ContainsFunc(w.names, func(n string) bool { return names.Same(t, n) })
	})
}

func (w work) aliased(title string) bool {
	return slices.ContainsFunc(w.aliases, func(n string) bool { return names.Same(title, n) })
}

func (w work) by(author string) bool {
	return slices.ContainsFunc(w.authors, func(x string) bool { return names.SameAuthor(author, x) })
}

// verdict 是核对的结果。认准时 works 只有一部；work 是书按哪一种读法对上的。
type verdict struct {
	state string
	works []work
	read  names.Work
}

// check 拿认出来的名字去和资料库核对。有几个来源时按顺序问，对上了就不问后面的。
func (a *lb) check(ctx context.Context, g names.Guess, lang string) verdict {
	media := mediaOf(g.Kind)
	if media == "" || len(g.Titles) == 0 {
		return verdict{state: matchNone}
	}
	tmdb := a.demo() || a.o.Store.Get().Meta.TMDBKey != ""
	best, failed := verdict{state: matchNone}, false
	for _, src := range metaSources(media, tmdb) {
		if src == "tmdb" && !tmdb {
			continue
		}
		ask := a.checkVideo
		if g.Kind.Book() {
			ask = a.checkBook
		}
		v, err := ask(ctx, src, g, lang)
		if err != nil {
			failed = true
		}
		if v.state == matchOK || v.state == matchPick {
			return v
		}
		if v.state == matchMaybe && best.state == matchNone {
			best = v
		}
	}
	if failed && best.state == matchNone {
		best.state = matchDown
	}
	return best
}

// gather 把几次搜到的合在一起，同一条只留一份；换一种语言搜到的名字并进去，标题留着第一次的。
type gather struct {
	media string
	list  []work
}

func (x *gather) add(list []metaResult) {
	for _, r := range list {
		w := workOf(r, x.media)
		at := slices.IndexFunc(x.list, func(o work) bool { return o.Source == w.Source && o.ID == w.ID })
		if at < 0 {
			w.names = slices.Clone(w.names)
			x.list = append(x.list, w)
			continue
		}
		x.list[at].names = append(x.list[at].names, w.names...)
	}
}

// checkVideo 在一个来源里核对影视。
func (a *lb) checkVideo(ctx context.Context, source string, g names.Guess, lang string) (verdict, error) {
	got := gather{media: "video"}
	for _, title := range g.Titles {
		list, err := a.metaFind(ctx, source, "video", title, lang)
		if err != nil {
			return judgeVideo(g, got.list), err
		}
		got.add(list)
		if v := judgeVideo(g, got.list); v.state == matchOK {
			return v, nil
		}
	}
	same := func() bool { return slices.ContainsFunc(got.list, func(w work) bool { return w.named(g.Titles...) }) }
	if source == "tmdb" && !same() { // TMDB 只给一种语言的名字：换一种再搜，按编号对回来
		for _, title := range g.Titles {
			other := otherLang(title, lang)
			if other == "" {
				continue
			}
			list, err := a.metaFind(ctx, source, "video", title, other)
			if err != nil {
				return judgeVideo(g, got.list), err
			}
			got.add(list)
		}
	}
	if g.Numbered != "" && !same() { // “雾港 1999”也可能整个是片名
		list, err := a.metaFind(ctx, source, "video", g.Numbered, lang)
		if err != nil {
			return judgeVideo(g, got.list), err
		}
		whole := gather{media: "video"}
		whole.add(list)
		n := g
		n.Titles, n.Year = []string{g.Numbered}, 0
		if v := judgeVideo(n, whole.list); v.state != matchNone {
			return v, nil
		}
	}
	return judgeVideo(g, got.list), nil
}

// otherLang 是第一次没对上时再用哪种语言搜：外文名用英文，中文名用另一种中文。和第一次一样时是空的。
func otherLang(title, lang string) string {
	want := "en"
	if strings.ContainsFunc(title, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		if want = "zh-TW"; textLang(lang) == "zh-TW" {
			want = "zh-CN"
		}
	}
	if tmdbLang(want) == tmdbLang(lang) {
		return ""
	}
	return want
}

// judgeVideo 看搜到的里面有没有就是它的。认准要名字、类型、年份都对，而且只有一部：
// 电影没写年份的只能当候选；第二季及以后，写的多半是那一季的年份，不早于首播年就行。
func judgeVideo(g names.Guess, list []work) verdict {
	list = firstSeasons(g, list)
	var sure, same, near []work
	for _, w := range list {
		if w.kind != "" && w.kind != g.Kind {
			continue
		}
		known := g.Year > 0 && w.year > 0
		diff := g.Year - w.year
		fits := known && (diff >= -1 && diff <= 1 || g.Kind == names.Series && g.Season != nil && *g.Season > 1 && diff >= 0)
		named := w.named(g.Titles...) || slices.ContainsFunc(g.Titles, w.aliased)
		switch {
		case named && w.kind != "" && (fits || g.Kind == names.Series && (g.Year == 0 || w.lone)):
			sure = append(sure, w)
		case named && (!known || fits):
			same = append(same, w)
		case !named && w.kind != "" && fits:
			near = append(near, w)
		}
	}
	return settle(sure, same, near)
}

// settle 从最有把握的一组里定结果。名字对得上的有几部就让人选；名字不等的，只有一部才值得问一句“是不是它”。
func settle(sure, same, near []work) verdict {
	switch {
	case len(sure) == 1:
		return verdict{state: matchOK, works: sure}
	case len(sure) > 1:
		return verdict{state: matchPick, works: sure}
	case len(same) == 1:
		return verdict{state: matchMaybe, works: same}
	case len(same) > 1:
		return verdict{state: matchPick, works: same}
	case len(near) == 1:
		return verdict{state: matchMaybe, works: near}
	}
	return verdict{state: matchNone}
}

// firstSeasons 把 Bangumi 里“第二季”“第三季”这些条目归到第一季那条上：一部剧只有一个文件夹。
// 没有第一季的条目时，留下要下的那一季的，不知道首播年。
func firstSeasons(g names.Guess, list []work) []work {
	later := func(w work) bool { return w.season != nil && *w.season > 1 }
	alike := func(a, b work) bool { return a.Source == b.Source && a.kind == b.kind && a.named(b.names...) }
	var out []work
	for i, w := range list {
		if !later(w) {
			out = append(out, w)
			continue
		}
		better := func(j int, o work) bool {
			if j == i || !alike(w, o) {
				return false
			}
			if !later(o) {
				return true
			}
			mine, theirs := g.Season != nil && *w.season == *g.Season, g.Season != nil && *o.season == *g.Season
			return theirs && !mine || theirs == mine && j < i
		}
		found := false
		for j, o := range list {
			found = found || better(j, o)
		}
		if !found {
			w.lone, w.year = true, 0
			out = append(out, w)
		}
	}
	return out
}

// checkBook 在一个来源里核对漫画、小说。“甲 - 乙”这种分不清谁是书名的，几种读法都拿去查。
func (a *lb) checkBook(ctx context.Context, source string, g names.Guess, lang string) (verdict, error) {
	best := verdict{state: matchNone}
	asked := []string{}
	got := gather{media: string(g.Kind)}
	rank := map[string]int{matchNone: 0, matchMaybe: 1, matchPick: 2, matchOK: 3}
	for _, r := range g.Works() {
		if !slices.ContainsFunc(asked, func(s string) bool { return names.Same(s, r.Title) }) {
			asked = append(asked, r.Title)
			list, err := a.metaFind(ctx, source, string(g.Kind), r.Title, lang)
			if err != nil {
				return best, err
			}
			got.add(list)
		}
		v := judgeBook(g.Kind, r, source, got.list)
		if v.state == matchOK {
			return v, nil
		}
		if rank[v.state] > rank[best.state] {
			best = v
		}
	}
	return best, nil
}

// judgeBook 看一种读法有没有对上的。认准要书名相等（只有别名相等时，作者也要对得上）、漫画还是小说一致、
// 写了作者的作者对得上，而且只有一部；有系列的主条目时只看主条目。
// 没写作者时：漫画只有一部同名就算认准，小说重名太多，只当候选。Open Library 要书名和作者都对得上。
func judgeBook(kind names.Kind, r names.Work, source string, list []work) verdict {
	var sure, same []work
	for _, w := range list {
		if w.kind != "" && w.kind != kind {
			continue
		}
		named, by := w.named(r.Title), r.Author != "" && w.by(r.Author)
		alias := !named && w.aliased(r.Title)
		if !named && !alias {
			continue
		}
		switch {
		case w.kind != "" && (by || named && r.Author == "" && kind == names.Comic && source != "openlibrary"):
			sure = append(sure, w)
		case r.Author == "" || by || len(w.authors) == 0 || scripts(r.Author, w.authors):
			same = append(same, w)
		}
	}
	v := settle(mains(sure), mains(same), nil)
	v.read = r
	return v
}

// scripts 报告作者是不是一边写汉字、一边写外文：比不出来，只能让人看一眼。
func scripts(author string, others []string) bool {
	han := func(s string) bool {
		return strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) })
	}
	return !slices.ContainsFunc(others, func(o string) bool { return han(o) == han(author) })
}

// mains 在有系列的主条目时只留主条目。
func mains(list []work) []work {
	var out []work
	for _, w := range list {
		if w.Series {
			out = append(out, w)
		}
	}
	if len(out) > 0 {
		return out
	}
	return list
}

// target 是照这部作品存的样子：名字、年份用资料库的，第几季第几集用资源名里的；书的作者先用资源名里写的。
func (w work) target(g names.Guess, r names.Work) names.Target {
	t := g.Target()
	if t.Title = w.title; w.kind.Book() || g.Kind.Book() {
		if t.Author = r.Author; t.Author == "" {
			t.Author = names.Author(w.Author)
		}
		return t
	}
	t.Year = w.year
	return t
}

// ---------- 已有的文件夹 ----------

// home 是一部作品该放进所选目录里的哪个文件夹。
type home struct {
	folder string
	joined bool // 是已经有的
	taken  bool // 这个名字是另一部的
}

// owner 是一个文件夹里放着哪一部，从作品资料和下载计划里来。
type owner struct {
	media, source, id string
	kind              names.Kind
	year              int
	later             bool // 资料是后面某一季的条目
}

// shelfView 是所选目录现在的样子：有哪些文件夹（连同还没下完、将要建的），各放着哪一部。
type shelfView struct {
	dirs  []string
	files []string
	own   map[string][]owner
}

// shelfOf 整理出所选目录现在的样子。entries 是刚列出来的，资料和计划里有、列不出来的不算。
func (a *lb) shelfOf(dst string, entries []lumibox.Entry) shelfView {
	v := shelfView{own: map[string][]owner{}}
	for _, e := range entries {
		if e.IsDir {
			v.dirs = append(v.dirs, e.Name)
		} else {
			v.files = append(v.files, e.Name)
		}
	}
	if a.demo() {
		v.own = demoOwners
		return v
	}
	if a.news != nil {
		for _, p := range a.plansFor(a.o.Store.Lumibox().URL) {
			if p.Dst != dst || p.Folder == "" {
				continue
			}
			if !p.Done && !slices.Contains(v.dirs, p.Folder) {
				v.dirs = append(v.dirs, p.Folder)
			}
			v.own[p.Folder] = append(v.own[p.Folder], owner{media: mediaOf(names.Kind(p.Kind)), source: p.Source, id: p.ID, kind: names.Kind(p.Kind), year: p.Year})
		}
	}
	if a.o.Infos != nil {
		connection := a.o.Store.Lumibox().Connection
		for _, it := range a.o.Infos.In(dst) {
			if it.Connection != "" && it.Connection != connection {
				continue
			}
			_, season := names.SplitSeason(it.Title)
			o := owner{media: it.Kind, source: it.Source, id: it.SourceID, later: it.Source == "bangumi" && season != nil}
			if it.Connection == connection && it.Gone == 0 {
				o.year, _ = strconv.Atoi(it.Year)
				if o.source == "tmdb" {
					switch {
					case strings.HasPrefix(o.id, "movie:"):
						o.kind = names.Movie
					case strings.HasPrefix(o.id, "tv:"):
						o.kind = names.Series
					}
				}
			}
			v.own[it.Name] = append(v.own[it.Name], o)
		}
	}
	return v
}

func (s saveAs) standardFolder(t names.Target) string {
	if s.FolderStyle == "title" {
		return names.Folder(t.Title, 0)
	}
	return t.Folder()
}

// 指定作品目录格式后只认目标目录，不因旧目录的资料编号相同而换回去。
// 不把网页传来的 folder 当作路径。片名、年份和文件名仍按同一份作品资料计算。
func (s saveAs) home(t names.Target, v shelfView) home {
	if s.FolderStyle == "" {
		return homeFor(t, s.Source, s.ID, v)
	}
	dir := s.standardFolder(t)
	if !validName(dir) || slices.ContainsFunc(v.files, func(f string) bool { return strings.EqualFold(f, dir) }) {
		return home{folder: dir, taken: true}
	}
	h := home{folder: dir}
	for _, d := range v.dirs {
		if !strings.EqualFold(d, dir) {
			continue
		}
		if h.joined && d != h.folder {
			return home{folder: dir, taken: true}
		}
		for _, o := range v.own[d] {
			if o.media != "video" || o.conflicts(t, s.Source, s.ID) {
				return home{folder: d, taken: true}
			}
		}
		h = home{folder: d, joined: true}
	}
	return h
}

// 片名相同也可能是不同年份的作品。后续季的条目和播出年份不能用来区分版本。
func (o owner) conflicts(t names.Target, source, id string) bool {
	if o.kind != "" && o.kind != t.Kind {
		return true
	}
	if t.Kind == names.Series && (o.later || source == "bangumi" && t.Year == 0) {
		return false
	}
	if id != "" && o.id != "" && o.source == source {
		return o.id != id
	}
	return t.Year != 0 && o.year != 0 && t.Year != o.year
}

// homeFor 定下放进哪个文件夹。只认真有的和正要建的，依次看：资料的编号相同的；标准名一样的；
// 剧去掉年份以后同名、书去掉作者以后同名，而且只有一个的。说不准就用标准名新建，不去猜。
func homeFor(t names.Target, source, id string, v shelfView) home {
	std := t.Folder()
	if std == "" {
		return home{}
	}
	media := mediaOf(t.Kind)
	// 名字里写着别的季的旧文件夹，不把这一季放进去
	fits := func(dir string) bool {
		if t.Kind != names.Series {
			return true
		}
		_, _, season := names.ReadFolder(dir)
		return season == nil || t.Season != nil && t.SeasonTo == nil && *season == *t.Season
	}
	// other 报告这个文件夹里放着的是另一部
	other := func(dir string) bool {
		mine, others := false, false
		for _, o := range v.own[dir] {
			if media == "video" && o.media == media && o.conflicts(t, source, id) {
				return true
			}
			switch {
			case o.media != media:
				others = true
			case id == "" || o.id == "" || o.source != source || o.id == id:
				mine = true
			case o.later || source == "bangumi" && t.Kind == names.Series && t.Year == 0: // 编号是某一季的，不说明是另一部
				mine = true
			default:
				others = true
			}
		}
		return others && !mine
	}
	var hits []string
	std1, have := "", false
	for _, d := range v.dirs {
		if strings.EqualFold(d, std) && (!have || d == std) {
			std1, have = d, true
		}
		if id != "" && fits(d) && slices.ContainsFunc(v.own[d], func(o owner) bool { return o.media == media && o.source == source && o.id == id }) {
			hits = append(hits, d)
		}
	}
	if len(hits) == 1 {
		return home{folder: hits[0], joined: true}
	}
	if have && slices.Contains(hits, std1) {
		return home{folder: std1, joined: true}
	}
	if have {
		return home{folder: std1, joined: !other(std1), taken: other(std1)}
	}
	hits = nil
	for _, d := range v.dirs {
		if alikeDir(t, d) && fits(d) && !other(d) {
			hits = append(hits, d)
		}
	}
	if len(hits) == 1 {
		return home{folder: hits[0], joined: true}
	}
	return home{folder: std}
}

// alikeDir 报告一个不是标准名的文件夹是不是同一部的。电影只认标准名。
// 剧：去掉年份同名，两边都写了年份的要一样。书：去掉作者同名，两边都写了作者的要对得上；只有一边写了的，漫画算，小说不算。
func alikeDir(t names.Target, dir string) bool {
	switch {
	case t.Kind == names.Series:
		title, year, _ := names.ReadFolder(dir)
		return names.Same(title, t.Title) && (year == 0 || t.Year == 0 || year == t.Year)
	case t.Kind.Book():
		title, author := names.SplitAuthor(dir)
		if !names.Same(title, t.Title) {
			return false
		}
		if author != "" && t.Author != "" {
			return names.SameAuthor(author, t.Author)
		}
		return t.Kind == names.Comic || author == t.Author
	}
	return false
}

// ---------- 接口 ----------

// matchWork 是给页面的一部候选。
type matchWork struct {
	Source   string     `json:"source"`
	ID       string     `json:"id"`
	Kind     names.Kind `json:"kind"`
	Title    string     `json:"title"`
	Original string     `json:"original"`
	Author   string     `json:"author"`
	Year     int        `json:"year"`
	Poster   string     `json:"poster"`
}

// matchView 是给页面的“会存成”。
type matchView struct {
	Overview   string       `json:"overview,omitempty"`
	Existing   bool         `json:"existing,omitempty"`
	Correction string       `json:"correction,omitempty"` // 只允许改预览时的版本
	Remembered bool         `json:"remembered,omitempty"` // 文件夹被占用时仍可撤销
	State      string       `json:"state"`
	Save       saveAs       `json:"save"`
	Poster     string       `json:"poster"`
	Joined     bool         `json:"joined"` // 放进已经有的文件夹
	Lines      []names.Line `json:"lines"`
	Rest       string       `json:"rest"` // 没写到的文件怎样：raw | keep | unread，空的是没有
	Results    []matchWork  `json:"results"`
}

func viewOf(state string, t names.Target, source, id, lang string, h home) matchView {
	v := matchView{State: state, Save: saveOf(t, source, id, lang), Joined: h.joined, Lines: t.Lines(h.folder), Rest: t.Rest(), Results: []matchWork{}}
	if v.Save.Folder = h.folder; h.taken {
		v.State = matchTaken
	}
	return v
}

func (s saveAs) preview(state string, t names.Target, sh shelfView) matchView {
	v := viewOf(state, t, s.Source, s.ID, s.Lang, s.home(t, sh))
	v.Save.FolderStyle = s.FolderStyle
	return v
}

func (v *matchView) results(kind names.Kind, list []work) {
	for _, w := range list[:min(len(list), matchMax)] {
		if w.kind == "" {
			w.kind = kind
		}
		v.Results = append(v.Results, matchWork{w.Source, w.ID, w.kind, w.title, w.Original, w.Author, w.year, posterURL(w.poster)})
	}
}

// settled 把核对的结果变成要存的样子。没认准的用规则拆的名字；书有几种读法时，已经有的文件夹对得上哪一种就用哪一种。
func settled(g names.Guess, v verdict, lang string, sh shelfView) matchView {
	if v.state == matchOK {
		w := v.works[0]
		t := w.target(g, v.read)
		out := viewOf(matchOK, t, w.Source, w.ID, lang, homeFor(t, w.Source, w.ID, sh))
		out.Poster = posterURL(w.poster)
		out.Overview = clipText(w.Overview, 300)
		return out
	}
	t := g.Target()
	h := homeFor(t, "", "", sh)
	if !h.joined {
		for _, r := range g.Works() {
			o := t
			o.Title, o.Author = r.Title, r.Author
			if x := homeFor(o, "", "", sh); x.joined {
				t, h = o, x
				break
			}
		}
	}
	out := viewOf(v.state, t, "", "", lang, h)
	out.results(g.Kind, v.works)
	return out
}

// 资料库选项只传来源和编号，海报、片名由服务端查回。
type workPick struct {
	Source string `json:"source"`
	ID     string `json:"id"`
}

// matchReq 是问“这一条会存成什么”。资源用搜到的编号，或者名字（也可以是粘贴的链接，名字从里面取）。
type matchReq struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Kind  names.Kind `json:"kind"`  // 自己选的类型，没选就空着
	Dst   string     `json:"dst"`   // 要存到哪个目录
	Lang  string     `json:"lang"`  // 界面语言，片名用这种语言的
	Quick bool       `json:"quick"` // 只按资源名算，不问资料库，马上就有
	Pick  *workPick  `json:"pick"`
	Save  *saveAs    `json:"save"` // 自己写的
}

// match 说一条资源会存成什么。
func (s *resources) match(w http.ResponseWriter, r *http.Request) {
	var in matchReq
	if !readJSON(w, r, &in) {
		return
	}
	title, cats, follow, ok := s.titled(w, in.ID, in.Name)
	if !ok {
		return
	}
	dst := cleanDir(in.Dst)
	if dst == "" {
		writeErr(w, http.StatusBadRequest, "bad_path", "目录要写成以 / 开头的路径。")
		return
	}
	if in.Lang != "" && !langRe.MatchString(in.Lang) || in.Kind != "" && in.Kind != names.Other && mediaOf(in.Kind) == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "要存成的样子不对。")
		return
	}
	a := s.a
	cfg := a.o.Store.Lumibox()
	if in.Save != nil && in.Save.Scope != "" && in.Save.Scope != namingScope(cfg) {
		handFail(w, errDownloadStale)
		return
	}
	var c *lumibox.Client
	if !a.demo() {
		if c = a.client(w); c == nil {
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), matchTimeout)
	defer cancel()
	entries, err := a.entries(ctx, c, dst)
	if err != nil {
		dstFail(w, err)
		return
	}
	g := a.read(title, cats, "", dst)
	key := correctionKey(cfg, g, a.demo())
	remembered := a.news.Correction(key)
	sh := a.shelfOf(dst, entries)
	var view matchView
	automatic := in.Save == nil && in.Pick == nil && (in.Kind == "" || in.Kind == g.Kind)
	custom := follow != nil && follow.rule.SaveTitle != ""
	if automatic && !custom && remembered.Title == "" {
		view, _ = a.existingWork(ctx, c, dst, entries, g, in.Lang, nil)
	}
	if automatic && custom {
		view = a.followView(ctx, c, dst, entries, follow, title, cats, in.Lang, sh)
	} else if remembered.Title != "" && automatic {
		t := correctedTarget(g, remembered)
		sv := saveOf(t, remembered.Source, remembered.ID, in.Lang)
		sv.FolderStyle = remembered.FolderStyle
		view = sv.preview(matchRemembered, t, sh)
		view.Remembered = true
		if remembered.Source != "" {
			if v, ok := a.looked.get(oneKey(remembered.Source, remembered.ID, in.Lang)); ok {
				cached := v.(metaResult)
				view.Poster, view.Overview = posterURL(cached.poster), clipText(cached.Overview, 300)
			}
		}
	} else if !view.Existing {
		var code, msg string
		view, code, msg = a.compose(ctx, in, title, cats, dst, sh)
		if code != "" {
			writeErr(w, http.StatusBadRequest, code, msg)
			return
		}
	}
	// 只在最终选中的目录复用本地资料。指定年份后不再去另一个同名版本借封面。
	if view.Joined && (view.Remembered || in.Save != nil) {
		a.useSelectedWork(ctx, c, dst, entries, &view)
	}
	view.Save.Scope = namingScope(cfg)
	if view.Save.Scope != namingScope(a.o.Store.Lumibox()) {
		handFail(w, errDownloadStale)
		return
	}
	if follow != nil && !follow.active(a.o.Store.Get()) {
		handFail(w, errDownloadStale)
		return
	}
	if !custom && a.news != nil && key != "" && g.Kind == view.Save.Kind {
		view.Correction = correctionStamp(key, remembered)
	}
	writeJSON(w, http.StatusOK, view)
}

// compose 按请求里说的方式算出要存的样子：自己写的、选中的、只按规则的，或者去核对。
func (a *lb) compose(ctx context.Context, in matchReq, title string, cats []int, dst string, sh shelfView) (view matchView, code, msg string) {
	if in.Save != nil {
		in.Kind = in.Save.Kind
	}
	g := a.read(title, cats, in.Kind, dst)
	switch {
	case in.Save != nil:
		sv := *in.Save
		if sv.Lang == "" {
			sv.Lang = in.Lang
		}
		if code, msg = sv.check(); code != "" {
			return view, code, msg
		}
		t := sv.target(g.Ext)
		view = sv.preview(matchOwn, t, sh)
		if sv.Source != "" {
			if v, ok := a.looked.get(oneKey(sv.Source, sv.ID, sv.Lang)); ok {
				cached := v.(metaResult)
				view.Poster, view.Overview = posterURL(cached.poster), clipText(cached.Overview, 300)
			}
		}
		return view, "", ""
	case in.Pick != nil:
		media := mediaOf(g.Kind)
		if media == "" {
			media = "video"
		}
		if !(pick{kind: media, source: in.Pick.Source, id: in.Pick.ID}).valid() {
			return view, "bad_request", "选的这一条不对。"
		}
		one, err := a.metaOne(ctx, in.Pick.Source, in.Pick.ID, in.Lang)
		if err != nil {
			return view, "meta_failed", metaWhy(err)
		}
		w := workOf(one, media)
		if want := w.kind; want != "" && want != names.Other && want != g.Kind { // 选的是剧，名字看着像电影：照剧重新认一遍
			g = a.read(title, cats, want, dst)
		} else if g.Kind == names.Other {
			g = a.read(title, cats, names.Movie, dst)
		}
		if w.season != nil && *w.season > 1 {
			w = a.firstSeason(ctx, w, in.Lang)
		}
		// 规则没认出第几集、模型认出来了的。问的时候没指定是哪一类、现在换了一类的，也用得上
		for _, k := range []names.Kind{in.Kind, ""} {
			if v, ok := a.looked.get(askKey(title, k)); ok && g.Kind != names.Movie && g.Season == nil && g.Episode == nil && !g.Pack && !g.Loose {
				h := v.(names.Guess)
				g.Season, g.Episode = h.Season, h.Episode
			}
		}
		read := names.Work{Title: w.title}
		for _, x := range g.Works() { // 选的这本和哪种读法对得上，就用那种读法里的作者
			if w.named(x.Title) || w.aliased(x.Title) {
				read = x
				break
			}
		}
		if len(w.authors) > 0 && read.Author != "" && !w.by(read.Author) {
			read.Author = ""
		}
		t := w.target(g, read)
		view = viewOf(matchOK, t, w.Source, w.ID, in.Lang, homeFor(t, w.Source, w.ID, sh))
		view.Poster = posterURL(w.poster)
		view.Overview = clipText(w.Overview, 300)
		return view, "", ""
	case g.Target().Kind == names.Other:
		return viewOf(matchOther, names.Target{Kind: names.Other, Ext: g.Ext}, "", "", in.Lang, home{}), "", ""
	case in.Quick:
		return settled(g, verdict{state: matchRules}, in.Lang, sh), "", ""
	}
	return settled(g, a.check(ctx, g, in.Lang), in.Lang, sh), "", ""
}

// firstSeason 给选中的“第二季”条目找它的第一季；找不到就用它自己，去掉名字里的季，不写年份。
func (a *lb) firstSeason(ctx context.Context, w work, lang string) work {
	got := gather{media: "video"}
	if list, err := a.metaFind(ctx, w.Source, "video", w.title, lang); err == nil {
		got.add(list)
	}
	for _, o := range got.list {
		if (o.season == nil || *o.season == 1) && o.kind == w.kind && o.named(w.names...) {
			return o
		}
	}
	w.lone, w.year = true, 0
	return w
}

// titled 找出要认的资源名：搜到的编号，或者直接给的名字、链接。不行时已经写好响应。
func (s *resources) titled(w http.ResponseWriter, id, name string) (title string, cats []int, follow *followToken, ok bool) {
	if id != "" {
		f, ok := s.pickUp(id)
		if !ok {
			writeErr(w, http.StatusGone, "resource_gone", "这条结果过期了，重新搜一次。")
			return "", nil, nil, false
		}
		return f.Title, f.Cats, f.follow, true
	}
	if name = strings.TrimSpace(name); name == "" || len(name) > maxLinkLen || !utf8.ValidString(name) {
		writeErr(w, http.StatusBadRequest, "bad_request", "没有说是哪一条。")
		return "", nil, nil, false
	}
	return linkName(name), nil, nil, true
}

// pickUp 找出网页上搜到的一条；过期了、是 Agent 搜到的都不算。
func (s *resources) pickUp(id string) (found, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.m[id]
	return f, ok && !f.agent && s.valid(f, time.Now())
}

// guess 认一个粘贴的链接（或者名字），只算不联网。用 POST：链接里可能带着密钥，不该出现在网址里。
func (s *resources) guess(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Dst  string `json:"dst"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	title, _, _, ok := s.titled(w, "", in.Name)
	if !ok {
		return
	}
	tidy := "ok"
	if !s.a.demo() {
		tidy = s.a.canPlace(r.Context())
	}
	writeJSON(w, http.StatusOK, map[string]any{"title": clip(title, 300), "guess": s.a.read(title, nil, "", cleanDir(in.Dst)), "tidy": tidy})
}

// entries 列出要存到的目录。
func (a *lb) entries(ctx context.Context, c *lumibox.Client, dst string) ([]lumibox.Entry, error) {
	if a.demo() {
		return demoDirs[dst], nil
	}
	return a.list(ctx, c, dst)
}

// dstFail 把列不出要存到的目录写成响应：目录不在了要换一个，别的是 Lumibox 的问题。
func dstFail(w http.ResponseWriter, err error) {
	var le *lumibox.Error
	if errors.As(err, &le) && le.Status == http.StatusNotFound {
		writeErr(w, http.StatusConflict, "dst_gone", "这个目录不在了，换一个。")
		return
	}
	fail(w, err)
}

func metaWhy(err error) string {
	var me *metaError
	if errors.As(err, &me) {
		return me.msg + "。"
	}
	return "查资料失败，过一会儿再试。"
}

// libraries 是选好的媒体库目录；演示时是虚构的那几个。
func (a *lb) libraries() store.Libraries {
	if a.demo() {
		return demoLibraries
	}
	return a.o.Store.Lumibox().Libraries
}

// demo 报告现在给不给演示数据：用 -demo 启动，又没有接 Lumibox。
func (a *lb) demo() bool { return a.o.Demo && a.o.Store.Lumibox().URL == "" }
