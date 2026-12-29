package server

import (
	"context"
	"errors"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 作品资料：选定一条以后取回来存下（applyInfo），以后缺什么补什么（fillInfo），给页面看的样子（infoView）。
//
// 所有者在详情页上选定、和下载完成以后自动存，走的是同一个 applyInfo。补全只用存着的来源编号去取，不发任何名字，
// 不动所有者选的标题、封面和已有的简介，也不往网盘里写。

const (
	infoOld     = 150 * 24 * time.Hour // 资料、生平多久以后重新取一次
	infoRetry   = time.Hour            // 同一部作品多久最多自动补一次
	episodesOld = 24 * time.Hour       // 有几集还没标题时，多久以后再去问
	airedOld    = 30 * 24 * time.Hour  // 播出这么久还没有标题的，不再为它去问
	maxSeasons  = 20
	maxEpisodes = 400
)

// pick 是给哪部作品用哪一条资料。
type pick struct {
	kind, dir, name  string
	source, id, lang string
	manual           bool // 所有者自己点的：换掉现在的资料。自动的只在还没有资料时存
}

var metaIDs = map[string]*regexp.Regexp{"tmdb": tmdbIDRe, "bangumi": bgmIDRe, "openlibrary": olIDRe}

// valid 报告来源和编号的写法对不对、这一类能不能用这个来源。
func (p pick) valid() bool {
	re := metaIDs[p.source]
	return re != nil && re.MatchString(p.id) && slices.Contains(metaSources(p.kind, true), p.source)
}

// applied 是取好的一份资料，写进网盘的文件从它来。
type applied struct {
	info  store.Info
	cast  []store.Shown
	img   []byte // 封面；没有或者没取到时是空的
	ctype string
	kept  bool // 存进了 Aleph 的资料库；所选目录不是媒体库时不存
}

// fetchInfo 按来源和编号取一条资料。
func (a *lb) fetchInfo(ctx context.Context, source, id, lang string) (metaResult, error) {
	switch source {
	case "tmdb":
		return tmdbDetail(ctx, a.o.Store.Get().Meta.TMDBKey, id, lang)
	case "bangumi":
		return bgmDetail(ctx, id, lang)
	case "openlibrary":
		return olDetail(ctx, id)
	}
	return metaResult{}, errors.New("不认识的来源")
}

// info 把取回来的一条变成存下来的样子，和里面提到的人。
func (d metaResult) info(p pick) (store.Info, []store.Person) {
	now := time.Now().UnixMilli()
	it := store.Info{Kind: p.kind, Dir: p.dir, Name: p.name, Source: p.source, SourceID: p.id,
		Title: lineText(d.Title, 200), Original: lineText(d.Original, 200), Author: d.Author, Year: d.Year,
		Overview: bodyText(d.Overview, maxDescRunes), Lang: d.lang, Cover: d.poster, Updated: now,
		Genres: d.genres, Tagline: lineText(d.tagline, 200), Countries: d.countries}
	if p.source == "tmdb" {
		it.Backdrop, it.BackdropAt = d.backdrop, now
	}
	if it.Original == it.Title {
		it.Original = ""
	}
	if it.Overview == "" {
		it.Lang = ""
	}
	if d.rating > 0 && d.rating <= 10 {
		it.Rating = math.Round(d.rating*10) / 10
	}
	if d.minutes > 0 && d.minutes < 24*60 {
		it.Minutes = d.minutes
	}
	if !d.partial {
		it.Filled = now
	}
	var people []store.Person
	for _, x := range d.people {
		c := store.Credit{Ref: x.ref, Role: x.role, Job: x.job}
		if x.ref == "" {
			c.Name, c.Photo, c.About = x.name, x.photo, x.about
		} else {
			people = append(people, store.Person{Ref: x.ref, Name: x.name, Photo: x.photo})
		}
		it.People = append(it.People, c)
	}
	return it, people
}

// castOf 把还没存进人物库的人接到名单上，和 store.Infos.Cast 的结果一样。
func castOf(it store.Info, people []store.Person) (list []store.Shown) {
	for _, c := range it.People {
		if at := slices.IndexFunc(people, func(p store.Person) bool { return p.Ref == c.Ref }); c.Ref != "" && at >= 0 {
			c.Name, c.Photo = people[at].Name, people[at].Photo
		}
		list = append(list, store.Shown{Credit: c})
	}
	return list
}

// 只有自动整理的下载计划可以在片库外配资料。手动选片在等待网盘或资料站后仍须属于当前片库。
func (t target) infoAllowed(cfg store.Lumibox, connection string, requireLibrary bool) bool {
	return connection != "" && connection == cfg.Connection && t.c != nil && t.c.Matches(cfg.URL, cfg.Token) &&
		inDriveScope(cfg, t.dir) && !hiddenPath(cfg, t.full) && (!requireLibrary || cfg.Libraries.Has(t.kind, t.dir))
}

// takeInfo 取一条资料存下来，等到文字和封面都好了才返回；人的照片随后在后台取。
// 自动存的时候已经有资料了（多半是所有者刚选的）就用已有的那份，什么都不改。
func (a *lb) takeInfo(ctx context.Context, t target, p pick) (applied, error) {
	cfg := a.o.Store.Lumibox()
	current := func() bool { return t.infoAllowed(a.o.Store.Lumibox(), cfg.Connection, p.manual) }
	if !current() {
		return applied{}, errDownloadStale
	}
	keep := a.o.Infos != nil && cfg.Libraries.Has(p.kind, p.dir)
	if a.o.Infos != nil {
		defer a.o.Infos.Fetching()()
	}
	if keep && !p.manual {
		if it, had := a.o.Infos.Get(p.kind, p.dir, p.name); had && it.Gone == 0 && it.Connection == cfg.Connection {
			return a.withCover(ctx, it), nil
		}
	}
	d, err := a.fetchInfo(ctx, p.source, p.id, p.lang)
	if err != nil {
		return applied{}, err
	}
	if !current() {
		return applied{}, errDownloadStale
	}
	it, people := d.info(p)
	it.Connection = cfg.Connection
	cover := a.pics.want(it.Cover, maxMetaImage, true)
	if keep {
		if list, err := a.parts(ctx, t); err == nil {
			want := episodesIn(t, it, list)
			it.Episodes, it.EpisodesAt = a.episodes(ctx, it, want, seasonsOf(want), p.lang)
		}
	}
	waitFor(ctx, cover, imageTry)
	if !current() {
		return applied{}, errDownloadStale
	}
	if keep {
		_, err := a.o.Infos.Change(p.kind, p.dir, p.name, func(now *store.Info, had bool) ([]store.Person, bool) {
			if !current() || had && !p.manual && now.Connection == cfg.Connection && now.Gone == 0 {
				return nil, false
			}
			if now.Connection == cfg.Connection {
				it.Wrote = now.Wrote
			}
			*now = it
			return people, true
		})
		if err != nil {
			return applied{}, &saveError{err}
		}
		it, _ = a.o.Infos.Get(p.kind, p.dir, p.name)
		if it.Connection != cfg.Connection || !current() {
			return applied{}, errDownloadStale
		}
		return a.withCover(ctx, it), nil
	}
	out := applied{info: it, cast: castOf(it, people)}
	out.readCover(a)
	return out, nil
}

// withCover 把资料库里的一份资料配上人和封面；封面还没取到时等一等。
func (a *lb) withCover(ctx context.Context, it store.Info) applied {
	out := applied{info: it, kept: true}
	out.cast, _ = a.o.Infos.Cast(it)
	waitFor(ctx, a.pics.want(it.Cover, maxMetaImage, false), imageTry)
	out.readCover(a)
	return out
}

func (x *applied) readCover(a *lb) {
	if f := x.info.CoverFile(); f != "" && a.o.Infos != nil {
		if b, err := a.o.Infos.ReadImage(f); err == nil {
			x.img, x.ctype = b, savedType(b)
		}
	}
}

// saveError 是没能存下来，和取不到资料分开说。
type saveError struct{ err error }

func (e *saveError) Error() string { return "保存失败：" + e.err.Error() }

// metaApply 用选定的一条资料：按来源和编号重新取一次（不信浏览器交来的标题和图片地址），存起来，再写一份到 Lumibox。
func (a *lb) metaApply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind   string `json:"kind"`
		Dir    string `json:"dir"`
		Name   string `json:"name"`
		Source string `json:"source"`
		ID     string `json:"id"`
		Lang   string `json:"lang"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	cfg := a.o.Store.Lumibox()
	p := pick{kind: in.Kind, dir: libDir(cfg.Libraries, in.Kind, in.Dir), name: in.Name, source: in.Source, id: in.ID, lang: in.Lang, manual: true}
	if !inDriveScope(cfg, p.dir) || !validName(p.name) || !p.valid() {
		writeErr(w, http.StatusBadRequest, "bad_request", "选的这一条不对。")
		return
	}
	if a.o.Infos == nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "没有地方保存资料。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	t, err := a.lookupIn(ctx, cfg, p.kind, p.dir, p.name)
	if err != nil {
		a.notFoundOrFail(w, err)
		return
	}
	if !t.infoAllowed(a.o.Store.Lumibox(), cfg.Connection, true) {
		handFail(w, errDownloadStale)
		return
	}
	got, files, err := a.applyInfo(ctx, t, p)
	if errors.Is(err, errDownloadStale) {
		handFail(w, err)
		return
	}
	var se *saveError
	if errors.As(err, &se) {
		writeErr(w, http.StatusInternalServerError, "save_failed", se.Error())
		return
	}
	if err != nil {
		metaFail(w, err)
		return
	}
	out := map[string]any{"ok": true, "title": got.info.Title, "has_cover": got.info.CoverFile() != ""}
	out["files"] = append([]fileState{}, files...)
	for _, f := range files {
		switch { // 页面上说封面的那一句还看这两样
		case f.Kind != "cover":
		case f.State == fileSaved:
			out["saved"] = f.Name
		case f.State == fileEdited:
			out["skipped"] = fileExists
		case f.State == fileDenied:
			out["skipped"] = fileReadOnly
		default:
			out["skipped"] = f.State
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// epKey 是第几季第几集。
type epKey struct{ S, E int }

// episodesIn 认出文件夹里的各个部分是第几季第几集，键是部分的编号。双集、特别篇、认不出的不在里面，它们不配标题。
// Bangumi 一季一个条目，所以只认和条目同一季的：条目名里没写季的是第一季。
func episodesIn(t target, it store.Info, list []part) map[string]epKey {
	if t.kind != "video" || it.Source != "bangumi" && !strings.HasPrefix(it.SourceID, "tv:") {
		return nil
	}
	own := 1
	if it.Source == "bangumi" {
		own = entrySeason(it)
	}
	work, flat := t.e.Name, own // flat 是没写第几季的那些算第几季
	if !t.e.IsDir {
		work = it.Title
	} else if _, _, n := names.ReadFolder(work); n != nil {
		flat = *n
	}
	out := map[string]epKey{}
	for _, p := range list {
		dir, file := splitPart(strings.TrimPrefix(p.ID, seriesMark))
		if file == "" {
			file = t.e.Name
		}
		season := flat
		if n, ok := names.ReadSeasonFolder(dir); ok {
			season = n
		}
		e, _, ok := episodeIn(work, season, file)
		if !ok || e.Season <= 0 || e.Ep <= 0 || e.End > e.Ep || it.Source == "bangumi" && e.Season != own {
			continue
		}
		out[p.ID] = epKey{e.Season, e.Ep}
	}
	return out
}

// entrySeason 是 Bangumi 的条目名里写的季，没写的是第一季。
func entrySeason(it store.Info) int {
	for _, s := range []string{it.Title, it.Original} {
		if _, n := names.SplitSeason(s); n != nil {
			return *n
		}
	}
	return 1
}

// findEpisode 找一集的资料：先按这一季里的第几集对，对不上再按跨季连着数的对。
func findEpisode(list []store.Episode, k epKey) (store.Episode, bool) {
	total := -1
	for i, e := range list {
		if e.S != k.S {
			continue
		}
		if e.E == k.E {
			return e, true
		}
		if e.N == k.E && total < 0 {
			total = i
		}
	}
	if total >= 0 {
		return list[total], true
	}
	return store.Episode{}, false
}

func seasonsOf(want map[string]epKey) (out []int) {
	for _, k := range want {
		if !slices.Contains(out, k.S) {
			out = append(out, k.S)
		}
	}
	slices.Sort(out)
	return out
}

// episodes 按季更新分集标题、日期和时长。没取到的季保留原记录，一季都没问时不更新时间。
func (a *lb) episodes(ctx context.Context, it store.Info, want map[string]epKey, seasons []int, lang string) (list []store.Episode, at int64) {
	list, at = slices.Clone(it.Episodes), it.EpisodesAt
	have := []int{}
	for _, k := range want {
		have = append(have, k.E)
	}
	for _, s := range seasons[:min(len(seasons), maxSeasons)] {
		var got []store.Episode
		var err error
		if it.Source == "bangumi" {
			got, err = bgmEpisodes(ctx, it.SourceID, s, have, lang)
		} else {
			got, err = tmdbSeason(ctx, a.o.Store.Get().Meta.TMDBKey, it.SourceID, s, lang)
		}
		at = time.Now().UnixMilli()
		if len(got) > 0 {
			list = append(slices.DeleteFunc(list, func(e store.Episode) bool { return e.S == s }), got...)
		}
		if err != nil && metaStatus(err) != http.StatusNotFound {
			break // 连不上、说请求太多：这一轮不再问了
		}
	}
	if len(list) > maxEpisodes { // 太长的只留文件夹里有的那些
		few := []store.Episode{}
		for _, k := range want {
			if e, ok := findEpisode(list, k); ok && len(few) < maxEpisodes {
				few = append(few, e)
			}
		}
		list = few
	}
	slices.SortStableFunc(list, func(x, y store.Episode) int { return (x.S-y.S)<<20 + x.E - y.E })
	return list, at
}

// needs 是一份资料还缺什么：whole 是要不要整份重取，seasons 是哪几季有集没标题。
func (a *lb) needs(t target, it store.Info, list []part, force bool) (whole bool, seasons []int, want map[string]epKey) {
	if it.Source == "tmdb" && a.o.Store.Get().Meta.TMDBKey == "" || !(pick{kind: it.Kind, source: it.Source, id: it.SourceID}).valid() {
		return false, nil, nil
	}
	now := time.Now()
	_, lost := a.o.Infos.Cast(it)
	whole = lost || now.Sub(time.UnixMilli(it.Filled)) > infoOld
	want = episodesIn(t, it, list)
	recent := now.Sub(time.UnixMilli(it.EpisodesAt)) < episodesOld
	if !force && recent {
		return whole, nil, want
	}
	short := map[string]epKey{}
	for id, k := range want {
		e, ok := findEpisode(it.Episodes, k)
		if ok && recent {
			continue // 资料站刚返回过的空集名，不因另一集下载完成再查整季。
		}
		if aired, err := time.Parse(time.DateOnly, e.Date); ok && (e.Title != "" || err == nil && now.Sub(aired) > airedOld) {
			continue
		}
		short[id] = k
	}
	return whole, seasonsOf(short), want
}

func infoKey(t target) string { return t.kind + "\x00" + t.dir + "\x00" + t.e.Name }

// fill 在后台补全一部作品的资料，返回补完时关上的通道；不缺、或者刚试过时马上就关上。
// force 是刚下完一集：有新集号时立即查对应季。
func (a *lb) fill(t target, list []part, lang string, force bool) <-chan struct{} {
	key := infoKey(t)
	if ch := a.fills.now(key); ch != nil {
		return ch
	}
	if a.o.Infos == nil || !force && a.filled.resting(key) {
		return fetched
	}
	it, ok := a.o.Infos.Get(t.kind, t.dir, t.e.Name)
	if !ok || it.Connection != "" && it.Connection != a.o.Store.Lumibox().Connection {
		return fetched
	}
	if whole, seasons, _ := a.needs(t, it, list, force); !whole && len(seasons) == 0 {
		return fetched
	}
	return a.fills.do(key, func() {
		a.filled.until(key, infoRetry)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		a.fillInfo(ctx, t, it, list, lang, force)
	})
}

// fillInfo 补 it 缺的那些。演职人员整份换成带编号的，以前存的照片接着用；没取到的留着原来的。
// 存之前再看一眼：来源或编号已经换了，说明所有者刚选了另一条，这次取的就不要了。
func (a *lb) fillInfo(ctx context.Context, t target, it store.Info, list []part, lang string, force bool) {
	defer a.o.Infos.Fetching()()
	whole, seasons, want := a.needs(t, it, list, force)
	var d store.Info
	var people []store.Person
	if whole {
		got, err := a.fetchInfo(ctx, it.Source, it.SourceID, lang)
		if err != nil {
			return
		}
		d, people = got.info(pick{source: it.Source, id: it.SourceID})
	}
	was := it.EpisodesAt
	eps, at := a.episodes(ctx, it, want, seasons, lang)
	saved, err := a.o.Infos.Change(it.Kind, it.Dir, it.Name, func(now *store.Info, had bool) ([]store.Person, bool) {
		if !had || now.Connection != it.Connection || now.Source != it.Source || now.SourceID != it.SourceID {
			return nil, false
		}
		if at != was {
			now.Episodes, now.EpisodesAt = eps, at
		}
		if !whole {
			return nil, true
		}
		if d.Filled != 0 && len(d.People) > 0 {
			now.People = a.o.Infos.Carry(now.People, d.People, people)
		} else {
			people = nil
		}
		if d.Filled != 0 {
			now.Filled = d.Filled
		}
		if d.BackdropAt > now.BackdropAt && (d.Backdrop != "" || now.Backdrop == "") {
			now.Backdrop, now.BackdropAt = d.Backdrop, d.BackdropAt
		}
		if now.Overview == "" {
			now.Overview, now.Lang = d.Overview, d.Lang
		} else if now.Overview == d.Overview {
			now.Lang = d.Lang
		}
		if d.Rating > 0 {
			now.Rating = d.Rating
		}
		if d.Minutes > 0 {
			now.Minutes = d.Minutes
		}
		if len(d.Countries) > 0 {
			now.Countries = d.Countries
		}
		if len(now.Genres) == 0 {
			now.Genres = d.Genres
		}
		if now.Tagline == "" {
			now.Tagline = d.Tagline
		}
		if now.Author == "" {
			now.Author = d.Author
		}
		// 资料语言和当初选的不一样时，来源的“原名”可能就是所有者选的标题
		if now.Original == "" && d.Original != now.Title {
			now.Original = d.Original
		}
		return people, true
	})
	if saved && err == nil {
		if now, ok := a.o.Infos.Get(it.Kind, it.Dir, it.Name); ok {
			a.pics.prefetch(now)
		}
	}
}

// metaFill 让服务器在后台补全一部作品的资料，马上返回；补好的下次打开时才看得到。
func (a *lb) metaFill(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind string `json:"kind"`
		Dir  string `json:"dir"`
		Name string `json:"name"`
		Lang string `json:"lang"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	t, err := a.lookup(r.Context(), in.Kind, in.Dir, in.Name)
	if err != nil {
		a.notFoundOrFail(w, err)
		return
	}
	list, err := a.parts(r.Context(), t)
	if err != nil {
		fail(w, err)
		return
	}
	a.fill(t, list, in.Lang, false)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// infoView 是详情页用的资料：简介、简介的来源，和别的那些；没选过资料时 info 是 nil。
func (a *lb) infoView(t target, list []part) (desc, from string, info map[string]any) {
	if a.o.Infos == nil {
		return "", "", nil
	}
	in, ok := a.o.Infos.Get(t.kind, t.dir, t.e.Name)
	if !ok || in.Connection != "" && in.Connection != a.o.Store.Lumibox().Connection {
		return "", "", nil
	}
	cast, _ := a.o.Infos.Cast(in)
	people := make([]map[string]any, 0, len(cast))
	for _, p := range cast {
		people = append(people, map[string]any{"ref": p.Ref, "name": p.Name, "role": p.Role, "job": p.Job, "photo": imageURL(p.File), "about": p.About, "works": a.worksOf(in, p.Ref)})
	}
	whole, seasons, want := a.needs(t, in, list, false)
	episodes := map[string]any{}
	for id, k := range want {
		if e, ok := findEpisode(in.Episodes, k); ok && (e.Title != "" || e.Date != "" || e.Minutes > 0) {
			episodes[id] = map[string]any{"title": e.Title, "date": e.Date, "minutes": e.Minutes}
		}
	}
	return in.Overview, in.Source, map[string]any{"source": in.Source, "source_id": in.SourceID, "title": in.Title, "original": in.Original, "author": in.Author,
		"year": in.Year, "genres": filledList(in.Genres), "rating": in.Rating, "tagline": in.Tagline, "minutes": in.Minutes, "countries": filledList(in.Countries),
		"overview_lang": in.Lang, "people": people, "episodes": episodes,
		"fill": (whole || len(seasons) > 0) && !a.filled.resting(infoKey(t))}
}

// filledList 让空的列表在 JSON 里写成 []，不是 null。
func filledList(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// metaClear 不用联网查来的资料了，回到 Lumibox 里的封面和简介。Aleph 以前放进网盘的文件不删，left 说还有没有。
func (a *lb) metaClear(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, name := q.Get("kind"), q.Get("name")
	dir := libDir(a.o.Store.Lumibox().Libraries, kind, q.Get("dir"))
	if dir == "" || !validName(name) || a.o.Infos == nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "没有这一项。")
		return
	}
	it, _ := a.o.Infos.Get(kind, dir, name)
	if err := a.o.Infos.Delete(kind, dir, name); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "left": len(it.Wrote) > 0})
}
