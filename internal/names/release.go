// Package names 从资源名认出是哪部片、哪本书，并拼出标准的文件夹名和文件名。
//
// 只看名字本身，不联网，也不问模型：一次搜索的上百条结果都要当场算完。认不准的写进 Doubts，
// 由调用方去查资料库或者让人看一眼，这里不猜。规则由 testdata 里的几张表定，改规则先改表：
// 影视的是 releases.txt 和 episodes.txt，漫画、小说的是 books.txt 和 volumes.txt。
package names

import (
	"slices"
	"strconv"
	"strings"
)

// Kind 是资源的类型。
type Kind string

const (
	Movie  Kind = "movie"
	Series Kind = "series"
	Comic  Kind = "comic"
	Novel  Kind = "novel"
	Other  Kind = "other" // 软件、音乐、画集、杂志、合集：原样存
)

// 说不准的是哪一项（Guess.Doubts）。
const (
	DoubtKind    = "kind"
	DoubtTitle   = "title"
	DoubtAuthor  = "author"
	DoubtYear    = "year"
	DoubtSeason  = "season"
	DoubtEpisode = "episode"
	DoubtQuality = "quality"
)

// Guess 是从一个资源名认出来的东西。季和集没写时是 nil，和第 0 季分得开。
//
// 漫画、小说的“季”是卷，“集”是话（章）；第几季、第几部、完全版留在书名里。年份不填：每一卷的都不同。
type Guess struct {
	Kind      Kind     `json:"kind"`
	Titles    []string `json:"titles"`             // 最多 3 个；第一个用来起文件夹名，别的只拿去查资料。认不出一个字时是空的
	Year      int      `json:"year,omitempty"`     // 第二季及以后，写的多半是那一季的年份
	Author    string   `json:"author,omitempty"`   // 漫画、小说的作者，几位只留第一位；Clean 过，可以直接写进文件夹名
	Numbered  string   `json:"numbered,omitempty"` // 片名连着那个年份：“雾港 1999”也可能整个是片名，前面几个都没查到时再拿它查
	Season    *int     `json:"season,omitempty"`
	SeasonTo  *int     `json:"season_to,omitempty"` // 多季包的最后一季
	Episode   *int     `json:"episode,omitempty"`
	EpisodeTo *int     `json:"episode_to,omitempty"` // 双集、整包的最后一集
	Point     int      `json:"point,omitempty"`      // 话数的小数：第 7.5 话是 Episode 7、Point 5
	Pack      bool     `json:"pack,omitempty"`       // 整包：每个文件是第几集，要看文件自己的名字
	Loose     bool     `json:"loose,omitempty"`      // 按日期的、第几期、OVA：只归到一个文件夹，文件保持原名
	Quality   string   `json:"quality,omitempty"`    // 1080p、2160p
	Ext       string   `json:"ext,omitempty"`        // 资源名自己带着的扩展名：视频的，或者书的
	Doubts    []string `json:"doubts,omitempty"`

	works []Work // 书的另外几种读法，见 Works
}

// Doubt 报告某一项是不是说不准。
func (g Guess) Doubt(what string) bool { return slices.Contains(g.Doubts, what) }

func (g *Guess) doubt(what string) {
	if !g.Doubt(what) {
		g.Doubts = append(g.Doubts, what)
	}
}

// Parse 认一个资源名。cats 是索引给的分类编号（Newznab 的编法），没有就传 nil。
func Parse(name string, cats []int) Guess { return parse(name, cats, thisYear()+1) }

// ParseIn 和 Parse 一样，再告诉它要存到哪种库（漫画库或小说库；同一个目录两种都是时传空的）。
// 只在名字和分类都说不出是什么的时候用得上：“[星港漫游][01-12]”平常是剧集，存到漫画库就是漫画。
func ParseIn(name string, cats []int, lib Kind) Guess {
	return parseWith(name, cats, thisYear()+1, lib, "")
}

// ParseAs 按定好的类型去认，用在自己选了类型的时候。kind 是空的时和 Parse 一样。
func ParseAs(name string, cats []int, kind Kind) Guess {
	return parseWith(name, cats, thisYear()+1, "", kind)
}

// category 把分类编号归成三类；认不出、互相矛盾或者没给时返回空。
// 只信明确的几类：不少站点把影视放在 8000 或者自己编的分类里。3020 是音乐视频，演唱会常在这里，也不算数。
func category(cats []int) Kind {
	var out Kind
	for _, c := range cats {
		var k Kind
		switch {
		case c == 3020 || c < 1000 || c >= 8000:
			continue
		case c/1000 == 2:
			k = Movie
		case c/1000 == 5:
			k = Series
		default:
			k = Other
		}
		if out != "" && out != k {
			return ""
		}
		out = k
	}
	return out
}

// filed 报告索引是不是把它归在书以外的一类里：影视、音乐、软件。
func filed(cats []int) bool {
	return category(slices.DeleteFunc(slices.Clone(cats), func(c int) bool { return c/1000 == 7 })) != ""
}

// shelved 报告索引是不是把它归在书里。
func shelved(cats []int) bool {
	return slices.ContainsFunc(cats, func(c int) bool { return c/1000 == 7 })
}

// other 报告不看分类时，影视的规则是不是也说它是“其他”，而且不含糊。
func (r release) other() bool {
	g := Guess{Titles: []string{}}
	r.kind(&g, "", "")
	return g.Kind == Other && !g.Doubt(DoubtKind)
}

// seg 是名字里的一段：一对方括号里的，或者括号外面、斜杠隔开的一截。
type seg struct {
	a, b    int
	bracket bool
	sure    bool // 书名号里的，一定是片名
	slash   int  // 同一截里的第几段（用 / 隔开的）
	tight   bool // 和前一段之间的斜杠两边没有空格
	marks   []mark
}

// release 是认一个名字的过程。
type release struct {
	*line
	segs []seg
	ext  string // 视频的扩展名
	file string // 去掉的扩展名，不管是什么
	vid  bool
	book bool
	facts

	years int // 名字里有几个像年份的数
	yearQ int // “Lost in 1999”里数字的位置：是不是年份说不准；没有是 -1

	reissue bool // “1998 Remastered 2021”：两个年份，一个是上映，一个是修复
}

// facts 是从标记里定下来的季和集。
type facts struct {
	season, seasonTo   int // -1 是没有
	episode, episodeTo int
	pack, loose        bool
	series             bool // 有剧集的写法
	seasonQ, episodeQ  bool // 说不准
	doneOnly           bool // 只写了“完结”
	after              int  // 认文件名时：集数到哪里结束
}

func parse(name string, cats []int, maxYear int) Guess { return parseWith(name, cats, maxYear, "", "") }

// parseWith 认一个名字。lib 是要存到哪种库，force 是定好的类型，都可以空着。
func parseWith(name string, cats []int, maxYear int, lib, force Kind) Guess {
	r := release{}
	name = r.cutExt(strings.TrimSpace(name))
	r.line = newLine(name, maxYear)
	r.split(r.ads())
	r.numberTitle()
	r.resolve()

	cat := category(cats)
	if force == "" && !r.filmed() && !filed(cats) || force.Book() {
		b := newBook(name, maxYear)
		k, unsure, own := force, false, true
		if force == "" {
			if !r.open() || !lib.Book() {
				lib = ""
			}
			k, unsure, own = b.kind(cats, r.file, lib)
		}
		switch {
		case k == Other && !unsure && !shelved(cats) && r.other():
			force = Other // 影视的规则本来就认得出的，名字照它的取
		case k != "" && own:
			return b.guess(name, k, unsure, r.file)
		case k == Other:
			force = Other
		}
	}

	g := Guess{Titles: []string{}, Pack: r.pack, Loose: r.loose, Ext: r.ext}
	year, yearAt := r.year()
	if r.reissue {
		g.doubt(DoubtYear)
	}
	r.titles(&g, year, yearAt)
	if len(g.Titles) == 0 && yearAt >= 0 && (!r.series || r.f[max(yearAt-1, 0)] == '[') {
		// 除了年份什么都没有：那个数字就是片名（[某字幕组][2046][1080p]）
		year, yearAt = 0, -1
		r.titles(&g, year, yearAt)
	}
	g.Year = year
	if len(g.Titles) == 0 {
		if t := Clean(name); Key(t) != "" {
			g.Titles = append(g.Titles, t)
			g.doubt(DoubtTitle)
		}
	}
	r.quality(&g)
	r.kind(&g, cat, force)

	if r.season >= 0 {
		g.Season = &r.season
		if r.seasonTo > r.season {
			g.SeasonTo = &r.seasonTo
		}
	}
	if r.episode >= 0 {
		g.Episode = &r.episode
		if r.episodeTo > r.episode {
			g.EpisodeTo = &r.episodeTo
		}
	}
	if r.seasonQ {
		g.doubt(DoubtSeason)
	}
	if r.episodeQ {
		g.doubt(DoubtEpisode)
	}
	return g
}

// cutExt 去掉扩展名，记下是不是视频。
func (r *release) cutExt(s string) string {
	for range 2 { // 雾港来信.mkv.torrent
		i := strings.LastIndexByte(s, '.')
		if i <= 0 || len(s)-i > 8 {
			break
		}
		ext := strings.ToLower(s[i+1:])
		switch {
		case videoExt[ext]:
			r.ext, r.vid = ext, true
		case bookExt[ext]:
			r.book = true
		case !otherExt[ext]:
			return s
		}
		s = strings.TrimSpace(s[:i])
		if ext != "torrent" {
			r.file = ext
			break
		}
	}
	return s
}

func find(f []rune, list [][]rune) int {
	for i := range f {
		for _, w := range list {
			if f[i] == w[0] && len(f)-i >= len(w) && slices.Equal(f[i:i+len(w)], w) {
				return i
			}
		}
	}
	return -1
}

// domain 从 i 起读一个网址，返回结尾；不是网址返回 -1。whole 要求整串就是网址。
func domain(f []rune, i int, whole bool) int {
	var ends []int
	var labels []string
	j := i
	for {
		k := j
		for k < len(f) && (f[k] >= 'a' && f[k] <= 'z' || isDigit(f[k]) || f[k] == '-') {
			k++
		}
		if k == j || k-j > 40 {
			break
		}
		labels, ends = append(labels, string(f[j:k])), append(ends, k)
		if k >= len(f) || f[k] != '.' || len(labels) == 5 {
			break
		}
		j = k + 1
	}
	if len(labels) < 2 {
		return -1
	}
	if labels[0] == "www" {
		if len(labels) < 3 {
			return -1
		}
		n := 2
		if !tlds[labels[2]] && !tldsShort[labels[2]] && len(labels) > 3 && (tlds[labels[3]] || tldsShort[labels[3]]) {
			n = 3
		} else if len(labels) > 3 && labels[3] == "cn" {
			n = 3
		}
		return ends[n]
	}
	n := len(labels)
	last := labels[n-1]
	if !whole || n > 3 || !tlds[last] && !(tldsShort[last] && n == 2) {
		return -1
	}
	return ends[n-1]
}

// ads 找出网址和发布站的广告，把它们从名字里抹掉。返回正文从哪里开始。
func (r *release) ads() int {
	f := r.f
	wipe := func(a, b int) {
		for i := a; i < b; i++ {
			f[i], r.o[i] = 0, 0
		}
	}
	start := 0
	for i := 0; i < len(f); i++ {
		if i > 0 && (isWord(f[i-1]) || f[i-1] == '.') {
			continue
		}
		if f[i] == 'w' && i+4 < len(f) && f[i+1] == 'w' && f[i+2] == 'w' && f[i+3] == '.' {
			if e := domain(f, i, false); e > 0 {
				a := i
				if site := r.siteName(i, e); site >= 0 {
					a = site
				}
				wipe(a, e)
				i = e - 1
				continue
			}
		}
		if i == 0 && isWord(f[0]) {
			if e := domain(f, 0, true); e > 0 && e < len(f) && f[e] == '@' {
				wipe(0, e+1)
				i = e
			}
		}
	}
	for i := 0; i < len(f); i++ {
		if f[i] != '[' {
			continue
		}
		e := i + 1
		for e < len(f) && f[e] != ']' && f[e] != '[' {
			e++
		}
		if e == len(f) || f[e] == '[' {
			continue
		}
		in := f[i+1 : e]
		ad := find(in, adWords) >= 0 || slices.Contains(in, 0)
		for k := 0; k < len(in) && !ad; k++ {
			if isWord(in[k]) && (k == 0 || !isWord(in[k-1]) && in[k-1] != '.' && in[k-1] != '-') {
				ad = domain(in, k, true) > 0
			}
		}
		if ad {
			wipe(i, e+1)
		}
		i = e
	}
	for start < len(f) && f[start] == 0 {
		start++
	}
	return start
}

// siteName 看网址前面的一串中文是不是站名（“阳光影视www.example.com.雾港来信”），是就返回它的开头。
func (r *release) siteName(at, end int) int {
	a := at
	for a > 0 && isCJK(r.f[a-1]) {
		a--
	}
	if a == at || at-a > 12 || a > 0 && isText(r.f[a-1]) {
		return -1
	}
	if find(r.f[a:at], adWords) >= 0 {
		return a
	}
	// 网址后面还有别的字，不全是标记：前面的才是站名
	for _, m := range r.scan(end, len(r.f), false) {
		for i := end; i < m.at; i++ {
			if isText(r.f[i]) {
				return a
			}
		}
		return -1
	}
	for _, c := range r.f[end:] {
		if isText(c) {
			return a
		}
	}
	return -1
}

// split 按方括号、书名号和斜杠分段，每段各找各的标记。
func (r *release) split(start int) {
	f := r.f
	r.group = start < len(f) && f[start] == '['
	add := func(s seg) {
		for s.a < s.b && f[s.a] == 0 {
			s.a++
		}
		for i := s.a; i < s.b; i++ {
			if isText(f[i]) {
				s.marks = r.scan(s.a, s.b, s.bracket)
				r.segs = append(r.segs, s)
				return
			}
		}
	}
	outside := func(a, b int) {
		n, from, tight := 0, a, false
		for i := a; i <= b; i++ {
			if i < b && f[i] != 0 && f[i] != '|' {
				if f[i] != '/' || i > a && i+1 < b && isDigit(f[i-1]) && isDigit(f[i+1]) {
					continue
				}
			}
			if i < b || from < b {
				add(seg{a: from, b: i, slash: n, tight: tight})
			}
			tight = i > a && i+1 < b && f[i] == '/' && isText(f[i-1]) && isText(f[i+1])
			n++
			from = i + 1
		}
	}
	from := start
	for i := start; i < len(f); i++ {
		if f[i] != '[' && f[i] != '《' {
			continue
		}
		end := ']'
		if f[i] == '《' {
			end = '》'
		}
		e := i + 1
		for e < len(f) && f[e] != end && f[e] != f[i] {
			e++
		}
		if e == len(f) || f[e] != end {
			if f[i] == '[' {
				outside(from, i)
				from = i + 1
			}
			continue
		}
		if f[i] == '《' && !r.onlyMarks(from, i) {
			i = e
			continue // “归途之《雾港来信》”：书名号是片名的一部分
		}
		outside(from, i)
		add(seg{a: i + 1, b: e, bracket: true, sure: f[i] == '《'})
		i, from = e, e+1
	}
	outside(from, len(f))
}

// onlyMarks 报告 [a, b) 里除了标记没有别的字。
func (r *release) onlyMarks(a, b int) bool {
	ms := r.scan(a, b, false)
	return !r.textLeft(a, b, ms)
}

func (l *line) textLeft(a, b int, ms []mark) bool {
	k := 0
	for i := a; i < b; i++ {
		for k < len(ms) && (ms[k].keep() || i >= ms[k].end) {
			k++
		}
		if k < len(ms) && i >= ms[k].at {
			i = ms[k].end - 1
			continue
		}
		if isText(l.f[i]) {
			return true
		}
	}
	return false
}

// meta 报告一段里只有标记，没有片名。
func (r *release) meta(s *seg) bool { return !r.textLeft(s.a, s.b, s.marks) }

func (r *release) groupLike(s *seg) bool { return find(r.f[s.a:s.b], groupWords) >= 0 }

// numberTitle：片名本身是个数字，又放在方括号里（[某字幕组][86][05]）时，第一个数字是片名，不是集数。
func (r *release) numberTitle() {
	first, count := -1, 0
	for i := range r.segs {
		s := &r.segs[i]
		if s.bracket && len(s.marks) == 1 && s.marks[0].kind == mEp && s.marks[0].style == byBracket {
			if first < 0 {
				first = i
			}
			count++
			continue
		}
		if !r.meta(s) && !(i == 0 && s.bracket) {
			return
		}
	}
	if count >= 2 && first <= 1 {
		r.segs[first].marks = nil
	}
}

// each 按顺序走一遍算数的标记。
func (r *release) each(fn func(s *seg, m *mark)) {
	for i := range r.segs {
		for k := range r.segs[i].marks {
			if m := &r.segs[i].marks[k]; !m.off {
				fn(&r.segs[i], m)
			}
		}
	}
}

// resolve 从所有标记里定出季和集。写法互相矛盾的就是说不准。
func (r *release) resolve() {
	x := facts{season: -1, seasonTo: -1, episode: -1, episodeTo: -1}
	var (
		eps                         [byBare + 1][]mark
		se, seasons, issues         []mark
		span, total                 *mark
		special, half, date, volume bool
		done, whole, maybe, count   bool
		tv                          bool // TV + SP：正片也在里面
		extra                       bool // 特别篇写在范围前面：OVA 01-04 说的是第几个 OVA
	)
	dup := func(list []mark, m mark) bool {
		return slices.ContainsFunc(list, func(o mark) bool { return o.a == m.a && o.b == m.b && o.s == m.s })
	}
	r.each(func(_ *seg, m *mark) {
		switch m.kind {
		case mTag:
			tv = tv || m.end-m.at == 2 && r.f[m.at] == 't' && r.f[m.at+1] == 'v'
		case mSE:
			if !dup(se, *m) {
				se = append(se, *m)
			}
		case mSeason:
			if !dup(seasons, *m) {
				seasons = append(seasons, *m)
			}
		case mEp:
			if !dup(eps[m.style], *m) {
				eps[m.style] = append(eps[m.style], *m)
			}
		case mPack:
			if m.ranged && span == nil {
				span = m
			} else if !m.ranged && (total == nil || total.b == 0 || m.b > 0 && m.b < total.b) {
				total = m // “共40集 更新至20集”取小的
			}
		case mIssue:
			if !dup(issues, *m) {
				issues = append(issues, *m)
			}
		case mCount:
			count = true
		case mHalf:
			half = true
		case mDate:
			date = true
		case mVolume:
			volume = true
		case mDone:
			done = true
		case mComplete:
			whole = true
		case mSpecial:
			special = true
			extra = extra || span == nil
		case mSeasonMaybe:
			maybe = true
		}
	})
	defer func() { r.facts = x }()

	// 季
	setSeason := func(a, b int) {
		if x.seasonQ || x.season == a && x.seasonTo == b {
			return
		}
		if x.season >= 0 {
			x.season, x.seasonTo, x.seasonQ = -1, -1, true
			return
		}
		x.season, x.seasonTo = a, b
	}
	for _, m := range se {
		setSeason(m.s, m.s)
	}
	for _, m := range seasons {
		if len(se) > 0 && m.a != m.b {
			continue
		}
		setSeason(m.a, m.b)
	}
	multi := x.season >= 0 && x.seasonTo > x.season

	// 集：先看写得最明白的那种
	ep, epQ := (*mark)(nil), false
	if len(se) > 0 {
		ep = &se[0]
		if len(se) == 2 && se[0].s == se[1].s && se[0].a == se[0].b && se[1].a == se[0].b+1 && se[1].b == se[1].a {
			ep = &mark{a: se[0].a, b: se[1].a}
		} else if len(se) > 1 {
			ep, epQ = nil, true
		}
		if ep != nil && ep.b-ep.a >= 2 {
			ep, span = nil, ep
		}
	} else {
		for st := byWord; st <= byBare && ep == nil && !epQ; st++ {
			switch len(eps[st]) {
			case 0:
			case 1:
				ep = &eps[st][0]
			default:
				epQ = true
			}
		}
		if w, e := eps[byWord], eps[byEP]; len(w) == 1 && len(e) == 1 && w[0].a != e[0].a {
			ep, epQ = nil, true
		}
	}

	// 第几期：同时另写了第几集时，它说的是季（日文的“2期”）；和写明的季一样就不用管
	issue := false
	for _, m := range issues {
		switch {
		case x.season == m.a && !multi:
		case (ep != nil || span != nil) && x.season < 0:
			x.seasonQ = true
		default:
			issue = true
		}
	}

	x.series = len(se) > 0 || x.season >= 0 || x.seasonQ || ep != nil || epQ || span != nil || total != nil ||
		len(issues) > 0 || count || half || date || volume || done || whole || special
	switch {
	case len(se) == 1 && ep != nil:
		x.episode, x.episodeTo = ep.a, ep.b
	case multi:
		x.pack = true
	case span != nil && !(extra && x.season < 0):
		x.pack, x.episode, x.episodeTo = true, span.a, span.b
	case special && !((total != nil || tv) && ep == nil), half, issue && ep == nil:
		x.loose, x.episodeQ = true, true
	case epQ:
		x.episodeQ = true
	case ep != nil:
		x.episode, x.episodeTo = ep.a, ep.b
	case total != nil:
		x.pack = true
		if total.b > 0 {
			x.episode, x.episodeTo = total.a, total.b
		}
	case count:
		x.episodeQ = true
	case date:
		x.loose = true
	case done || volume || whole || special:
		x.pack = true
		x.doneOnly = !volume && !whole
		x.seasonQ = x.seasonQ || (volume || whole) && x.season < 0
	case x.season >= 0 || x.seasonQ:
		x.pack = true
	}
	if maybe && x.series && x.season < 0 && !x.loose {
		x.seasonQ = true // “最终季”“第二部”：不知道是第几季
	}
}

// year 定年份。返回年份和它在名字里的位置；没有时位置是 -1。
func (r *release) year() (int, int) {
	type cand struct {
		v, at int
		alone bool // 自己待在一对方括号里
	}
	var before, after, first []cand
	text, quality, dated := false, false, false
	years, yearsV := -1, 0
	cutAt := 0 // 第几个年份后面写着“修复版”一类的
	r.yearQ = -1
	for i := range r.segs {
		s := &r.segs[i]
		pos := s.a
		scanText := func(to int) {
			for ; pos < to; pos++ {
				if isText(r.f[pos]) {
					text = true
				}
			}
		}
		for _, m := range s.marks {
			if m.off {
				continue
			}
			scanText(m.at)
			switch m.kind {
			case mYears:
				if years < 0 && text {
					years, yearsV = m.at, m.a
				}
			case mDate:
				dated = true
			case mYear:
				c := cand{m.a, m.at, s.bracket && r.meta(s)}
				switch w := r.wordBefore(s.a, m.at); {
				case m.sure:
				case w == "of" || w == "the" || w == "and" || w == "vs":
					text = true
					continue // Class of 1999：数字是片名的一部分
				case w == "in" || w == "to" || w == "from" || w == "before" || w == "after" || w == "since" || w == "until":
					text = true
					r.yearQ = m.at
					continue
				}
				r.years++
				switch {
				case !text && !m.sure:
					first = append(first, c)
				case quality:
					after = append(after, c)
				default:
					before = append(before, c)
				}
				text = true
			case mTag:
				quality = quality || m.tag.class == cVideo && !m.tag.weak
				if m.tag.class == cEdition && cutAt == 0 {
					cutAt = len(before)
				}
				pos = m.end
			default:
				pos = m.end
			}
		}
		scanText(s.b)
	}
	switch {
	case years >= 0:
		return yearsV, years
	case dated:
		return 0, -1
	case len(before) > 0:
		c := before[len(before)-1]
		if cutAt > 0 && cutAt < len(before) {
			c, r.reissue = before[cutAt-1], true
		}
		return c.v, c.at
	case len(after) > 0:
		c := after[len(after)-1]
		return c.v, c.at
	}
	// [2021][雾港来信]：前面没有字，但它自己占一对括号，后面还有片名
	if len(first) > 0 && first[0].alone && text {
		for i := range r.segs {
			if s := &r.segs[i]; !r.meta(s) {
				return first[0].v, first[0].at
			}
		}
	}
	return 0, -1
}

// wordBefore 返回 i 前面那个外文词。
func (r *release) wordBefore(a, i int) string {
	for i > a && (r.f[i-1] == '.' || isBlank(r.f[i-1])) {
		i--
	}
	e := i
	for i > a && r.f[i-1] >= 'a' && r.f[i-1] <= 'z' {
		i--
	}
	if e-i > 6 {
		return ""
	}
	return string(r.f[i:e])
}

func (r *release) quality(g *Guess) {
	res, word := map[int]bool{}, 0
	last := 0
	r.each(func(_ *seg, m *mark) {
		if m.tag.res == 0 {
			return
		}
		if isDigit(r.f[m.end-1]) || r.f[m.end-1] == 'p' || r.f[m.end-1] == 'i' {
			res[m.tag.res] = true
			last = m.tag.res
			if r.f[m.end-1] == 'i' {
				last = -m.tag.res
			}
		} else {
			word = max(word, m.tag.res)
		}
	})
	switch {
	case len(res) > 1:
		g.doubt(DoubtQuality) // 720p 和 1080p 都写着
	case last < 0:
		g.Quality = strconv.Itoa(-last) + "i"
	case last > 0:
		g.Quality = strconv.Itoa(last) + "p"
	case word > 0:
		g.Quality = strconv.Itoa(word) + "p"
	}
}

// filmed 报告名字里有没有影视的硬证据：清晰度、编码、片源、视频扩展名、S01E02。
// 语言、“高清”、webrip 不算，漫画和小说的资源名里也常写。
func (r *release) filmed() bool {
	found := r.vid
	r.each(func(_ *seg, m *mark) {
		found = found || m.kind == mSE || m.kind == mTag && m.tag.class == cVideo && !m.tag.weak && !m.tag.soft
	})
	return found
}

// open 报告能不能照“保存到哪种库”来定类型：名字里没有说它是影视、音乐或者软件。
func (r *release) open() bool {
	ok := find(r.f, movieWords) < 0 && find(r.f, musicWords) < 0 && find(r.f, classWords) < 0
	r.each(func(_ *seg, m *mark) {
		if m.kind != mTag {
			return
		}
		switch m.tag.class {
		case cMovie, cSeries, cAudio, cSoft:
			ok = false
		case cGenre: // “动漫”“国漫”也用在漫画上
			w := string(r.f[m.at:m.end])
			ok = ok && (w == "动漫" || w == "動漫" || w == "国漫" || w == "國漫" || w == "日漫" || w == "国产" || w == "國產")
		}
	})
	return ok
}

// kind 定类型，从上往下先中的算。force 是已经定好的类型。
func (r *release) kind(g *Guess, cat, force Kind) {
	var video, audio, soft, coll, collSure, movie, maybe bool
	book := r.book
	var hint Kind
	r.each(func(_ *seg, m *mark) {
		switch m.kind {
		case mCollection:
			coll, collSure = true, collSure || m.sure
		case mMovie:
			movie = true
		case mEpMaybe:
			maybe = true
		case mVolume, mTag:
			switch m.tag.class {
			case cVideo:
				video = true
			case cAudio:
				audio = true
			case cSoft:
				soft = true
			case cBook:
				book = true
			case cMovie:
				hint = Movie
			case cSeries:
				hint = Series
			}
		}
	})
	movie = movie || find(r.f, movieWords) >= 0
	book = book || find(r.f, bookWords) >= 0
	soft = soft || find(r.f, musicWords) >= 0
	if find(r.f, setWords) >= 0 {
		coll, collSure = true, true
	}
	video = video || r.vid
	evidence := video || cat == Movie || cat == Series
	marks := r.series && !(movie && r.loose && !r.half()) // “剧场版 特典”不因为有特典就算剧集

	switch {
	case find(r.f, classWords) >= 0 || cat == Other && !video || book && !evidence:
		g.Kind = Other
	case marks && !(coll && r.doneOnly):
		g.Kind = Series
	case coll:
		g.Kind = Other
		if !collSure {
			g.doubt(DoubtKind)
		}
	case movie:
		g.Kind = Movie
	case cat != "":
		g.Kind = cat
	case hint != "":
		g.Kind = hint
	case (audio || soft) && !video:
		g.Kind = Other
	case video:
		g.Kind = Movie

	default:
		g.Kind = Other
		g.doubt(DoubtKind)
	}
	if t := g.Titles; g.Kind != Series && g.Year == 0 && len(t) > 0 && len(t[0]) <= 3 && strings.Trim(t[0], "0123456789") == "" {
		g.doubt(DoubtTitle) // 05.mp4：是片名还是第几集
		g.doubt(DoubtKind)
	}
	if maybe && g.Year == 0 && !r.series && g.Kind != Other {
		r.episodeQ = true
		if cat == "" {
			g.doubt(DoubtKind)
		}
	}
	if force != "" {
		g.Kind = force
		g.Doubts = slices.DeleteFunc(g.Doubts, func(s string) bool { return s == DoubtKind })
	}
	switch {
	case g.Kind == Movie:
		// 上面算作电影的，季和集都不作数
		q := r.episodeQ && !r.series
		r.facts = facts{season: -1, seasonTo: -1, episode: -1, episodeTo: -1, episodeQ: q}
		g.Pack, g.Loose = false, false
	case g.Kind == Series && !r.series:
		// 只知道是剧集：当作整包，季和集都看里面的文件
		g.Pack = true
		r.pack, r.seasonQ = true, true
	}
}

func (r *release) half() bool {
	found := false
	r.each(func(_ *seg, m *mark) { found = found || m.kind == mHalf || m.kind == mIssue || m.kind == mDate })
	return found
}

// guess 按书读一个名字。k 是漫画、小说；是“其他”时卷和话不填，unsure 是多半是书、类型留给人选。
func (b *book) guess(name string, k Kind, unsure bool, ext string) Guess {
	g := Guess{Kind: k, Titles: []string{}}
	if bookExt[ext] || otherExt[ext] {
		g.Ext = ext
	}
	b.read(&g, k)
	if k == Other {
		g.setUnit(Unit{})
		g.Pack, g.Doubts = false, slices.DeleteFunc(g.Doubts, func(s string) bool { return s == DoubtSeason || s == DoubtEpisode })
	}
	if unsure {
		g.doubt(DoubtKind)
	}
	if len(g.Titles) == 0 {
		if t := Clean(name); Key(t) != "" {
			g.Titles = append(g.Titles, t)
			g.doubt(DoubtTitle)
		}
	}
	return g
}

// setUnit 把第几卷第几话写进季和集。带小数的卷号（少见）不写，由文件自己的名字定。
func (g *Guess) setUnit(u Unit) {
	g.Season, g.SeasonTo, g.Episode, g.EpisodeTo, g.Point = nil, nil, nil, nil, 0
	put := func(s Span, from, to **int) {
		*from = new(int(s.From) / 10)
		if s.To > s.From {
			*to = new(int(s.To) / 10)
		}
	}
	if u.Vol.OK && u.Vol.From%10 == 0 && u.Vol.To%10 == 0 {
		put(u.Vol, &g.Season, &g.SeasonTo)
	}
	switch {
	case !u.Ch.OK:
	case u.Ch.From%10 == 0 && u.Ch.To%10 == 0:
		put(u.Ch, &g.Episode, &g.EpisodeTo)
	case u.Ch.From == u.Ch.To:
		g.Episode, g.Point = new(int(u.Ch.From)/10), int(u.Ch.From)%10
	}
}
