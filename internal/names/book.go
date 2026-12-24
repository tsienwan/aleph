package names

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// maxAuthor 是文件夹名里作者最多占的字节数；再长的（多半是认错了）就不写。
const maxAuthor = 40

// Work 是一种读法：谁是书名，谁是作者。Author 空着是没写。
type Work struct{ Title, Author string }

// Works 是一本书的各种读法，第一个就是 Titles[0] 和 Author。
//
// “[星港漫游][林某]”“Jane Doe - The Long Night”单看名字分不清哪个是书名，都给出来：
// 拿去查资料库、和已有的文件夹比，书名和作者都对上的那一种才是真的。影视的没有。
func (g Guess) Works() []Work {
	if len(g.Titles) == 0 || !g.Kind.Book() && len(g.works) == 0 {
		return nil
	}
	out := []Work{{g.Titles[0], g.Author}}
	for _, w := range g.works {
		if w.Title != "" && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// Book 报告是不是书：漫画或小说。它们的“季”是卷，“集”是话。
func (k Kind) Book() bool { return k == Comic || k == Novel }

// 作者没写，或者写了等于没写的。
var noAuthor = map[string]bool{"佚名": true, "未知": true, "合著": true, "多人": true, "群像": true, "不详": true, "不詳": true, "unknown": true, "various": true, "variousauthors": true, "anonymous": true, "na": true}

// Author 把一处作者整理成写进文件夹名的样子：几位作者只留第一位，去掉“著”“绘”；佚名、未知、太长的返回空。
// 从资料库拿到的作者也用它整理，这样两边写法一样。
func Author(s string) string {
	for range 4 { // 去掉一层以后可能又露出一层
		t := author(s)
		if t == s {
			break
		}
		s = t
	}
	return s
}

func author(s string) string {
	s = strings.TrimSpace(s)
	for { // [日]某某、（美）某某
		i := strings.IndexAny(s, ")）]】")
		if i <= 0 || !strings.ContainsRune("(（[【", first(s)) {
			break
		}
		_, w := utf8.DecodeRuneInString(s[i:])
		if rest := strings.TrimSpace(s[i+w:]); rest != "" {
			s = rest
			continue
		}
		break
	}
	for _, p := range [...]string{"原作", "作画", "作畫", "作者", "漫画", "漫畫", "著者", "文"} {
		if t := strings.TrimSpace(strings.TrimPrefix(s, p)); t != s && (strings.HasPrefix(t, ":") || strings.HasPrefix(t, "：")) {
			s = strings.TrimLeft(t, ":： ")
		}
	}
	if i := strings.IndexAny(s, "×&＆、,，/／+＋;；|"); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	for _, p := range [...]string{" 编著", " 等", " 著", "著", " 绘", " 繪", " 编", "老师", "老師"} {
		if t := strings.TrimSpace(strings.TrimSuffix(s, p)); t != s && utf8.RuneCountInString(t) >= 2 {
			s = t
			break
		}
	}
	s = Clean(trimTitle(s))
	if k := Key(s); k == "" || noAuthor[k] || len(s) > maxAuthor || strings.Trim(k, "0123456789") == "" {
		return ""
	}
	return s
}

func first(s string) rune { r, _ := utf8.DecodeRuneInString(s); return r }

// SameAuthor 报告两处写的是不是同一位作者：去掉空格和标点后相等；或者都是汉字、三个字以上、字数相同，
// 同一位置至少一半的字相同（简体和繁体、日文的写法不同）。两个字的必须一样。
func SameAuthor(a, b string) bool {
	x, y := []rune(Key(a)), []rune(Key(b))
	if len(x) == 0 || len(y) == 0 {
		return false
	}
	if string(x) == string(y) {
		return true
	}
	if len(x) != len(y) || len(x) < 3 {
		return false
	}
	same := 0
	for i := range x {
		if !isCJK(x[i]) || !isCJK(y[i]) {
			return false
		}
		if x[i] == y[i] {
			same++
		}
	}
	return same*2 >= len(x)
}

// WorkFolder 是漫画、小说的标准文件夹名：“书名 (作者)”，没有作者就只有书名。书名清理完是空的时返回空字符串。
func WorkFolder(title, author string) string {
	t, a := Clean(title), Author(author)
	if t == "" || a == "" {
		return t
	}
	return t + " (" + a + ")"
}

// SplitAuthor 把文件夹名末尾括号里的作者分出来：“长夜行 (某某)”是 长夜行 和 某某。
// 括号里是年份、“完结”“漫画”这类说明的去掉它，当作没写作者；是上、下、完全版、第几部、外传的是书名的一部分，不拆。
func SplitAuthor(folder string) (title, author string) {
	s := strings.TrimSpace(folder)
	end := strings.TrimSuffix(strings.TrimSuffix(s, ")"), "）")
	i := strings.LastIndexAny(end, "(（")
	if end == s || i <= 0 {
		return folder, ""
	}
	in := end[i:]
	_, w := utf8.DecodeRuneInString(in)
	in, title = strings.TrimSpace(in[w:]), strings.TrimSpace(end[:i])
	if title == "" || partOf(in) {
		return folder, ""
	}
	l := newLine(in, thisYear()+1)
	if ms := l.bookMarks(0, len(l.f), true, true); len(ms) > 0 && !textBeside(l, ms) || strings.Trim(in, "0123456789-–~ ") == "" {
		return title, ""
	}
	return title, Author(in)
}

func textBeside(l *line, ms []bookMark) bool {
	i := 0
	for _, m := range ms {
		if m.off {
			continue
		}
		for ; i < m.at; i++ {
			if isText(l.f[i]) {
				return true
			}
		}
		i = max(i, m.end)
	}
	for ; i < len(l.f); i++ {
		if isText(l.f[i]) {
			return true
		}
	}
	return false
}

var (
	partWords = map[string]bool{"上": true, "中": true, "下": true, "上册": true, "中册": true, "下册": true, "上冊": true, "中冊": true, "下冊": true, "上卷": true, "中卷": true, "下卷": true,
		"上部": true, "中部": true, "下部": true, "上集": true, "下集": true, "前篇": true, "后篇": true, "後篇": true, "前编": true, "后编": true, "外传": true, "外傳": true, "续": true, "續": true, "续集": true, "正传": true, "正傳": true, "本篇": true}
	editions = map[string]bool{"完全版": true, "爱藏版": true, "愛藏版": true, "文库版": true, "文庫版": true, "新装版": true, "新裝版": true, "全彩版": true, "彩色版": true, "豪华版": true, "豪華版": true, "典藏版": true, "珍藏版": true, "修订版": true, "修訂版": true}
)

// partOf 报告一段文字说的是同一部作品的哪一部分、哪个版本：完全版、第二季、第二部、外传、上。
// 它们的卷和话从头数，另算一部，所以留在书名里。
func partOf(s string) bool {
	s = strings.TrimSpace(s)
	if partWords[s] || editions[s] {
		return true
	}
	rest, ok := strings.CutPrefix(s, "第")
	if !ok {
		return false
	}
	l := newLine(rest, 0)
	n := scanner{line: l, b: len(l.f)}
	_, e, ok := n.bookNum(n.skip(0))
	e = n.skip(e)
	r := n.at(e)
	return ok && e == len(l.f)-1 && strings.ContainsRune("季部篇期卷冊册", r) && r != 0
}

// bookSeg 是书名里的一段，和 seg 一样；text 是这一段里能当书名的那一截。
type bookSeg struct {
	a, b    int
	bracket bool
	sure    bool
	marks   []bookMark
	from    int // 能当书名的那一截：[from, to)
	to      int
	late    bool // 那一截写在卷和话的后面：多半是卷名
}

// book 是按书来读一个名字的过程。
type book struct {
	release // 只用它的文字和拆名字的办法
	segs    []bookSeg
}

func newBook(name string, maxYear int) *book {
	b := &book{}
	name = cutComiket(name)
	b.line = newLine(name, maxYear)
	b.yearQ = -1
	b.wipeSites()
	b.split()
	return b
}

// wipeSites 抹掉网址。影视的 ads 连带“天堂”“之家”的整对括号都去掉，书名里有这些字，不能那样。
func (b *book) wipeSites() {
	f := b.f
	for i := 0; i < len(f); i++ {
		if !isWord(f[i]) || i > 0 && (isWord(f[i-1]) || f[i-1] == '.') {
			continue
		}
		e := -1
		if i+4 < len(f) && f[i] == 'w' && f[i+1] == 'w' && f[i+2] == 'w' && f[i+3] == '.' {
			e = domain(f, i, false)
		} else if e = domain(f, i, true); e > 0 && e < len(f) && f[e] != '@' && f[e] != ']' && f[e] != ')' {
			e = -1
		}
		if e > 0 {
			if e < len(f) && f[e] == '@' {
				e++
			}
			for k := i; k < e; k++ {
				f[k], b.o[k] = 0, 0
			}
			i = e - 1
		}
	}
}

func (b *book) split() {
	f := b.f
	add := func(s bookSeg) {
		for i := s.a; i < s.b; i++ {
			if isText(f[i]) {
				if !s.sure {
					s.marks = b.bookMarks(s.a, s.b, s.bracket, false)
				}
				s.from, s.to, s.late = s.region(b.line)
				b.segs = append(b.segs, s)
				return
			}
		}
	}
	from := 0
	for i := 0; i < len(f); i++ {
		if f[i] != '[' && f[i] != '《' {
			if f[i] == ']' || f[i] == '|' {
				add(bookSeg{a: from, b: i})
				from = i + 1
			}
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
		add(bookSeg{a: from, b: i})
		from = i + 1
		if e < len(f) && f[e] == end {
			add(bookSeg{a: i + 1, b: e, bracket: true, sure: f[i] == '《'})
			i, from = e, e+1
		}
	}
	add(bookSeg{a: from, b: len(f)})
}

// region 找出一段里能当书名的一截：第一处文字到它后面的第一处标记。
// 前面先有卷、话的，后面那截是卷名；前面先有的是“漫画”“小说”这类说明的，后面那截照样是书名。
func (s *bookSeg) region(l *line) (from, to int, late bool) {
	i, k := s.a, 0
	for ; i < s.b; i++ {
		for k < len(s.marks) && (s.marks[k].off || s.marks[k].kind == bMixed || s.marks[k].kind == bWhole || i >= s.marks[k].end) {
			k++ // “星港漫游画集”“恋爱教程”：这些词是书名的一部分
		}
		if k < len(s.marks) && i >= s.marks[k].at {
			switch m := s.marks[k]; m.kind {
			case bVol, bCh, bIssue, bCount, bBare, bExtra, bAuthor, bVersion:
				late = true
			}
			i = s.marks[k].end - 1
			continue
		}
		if isText(l.f[i]) {
			break
		}
	}
	if i >= s.b {
		return s.b, s.b, late
	}
	to = s.b
	if k < len(s.marks) {
		to = s.marks[k].at
	}
	for i > s.a && strings.ContainsRune("(（「『“\"'<", l.o[i-1]) {
		i--
	}
	return i, to, late
}

// name 是一段里能当书名的文字。
func (b *book) name(s *bookSeg) string {
	t := b.text(s.from, s.to)
	// 1-3卷（ 这样落单的括号 text 会去掉；“(The Harbor Cycle,”这种只剩一半的整个去掉
	if i := strings.LastIndexAny(t, "(（"); i > 0 && !strings.ContainsAny(t[i:], ")）") {
		t = trimTitle(t[:i])
	}
	return t
}

func (b *book) each(fn func(s *bookSeg, m *bookMark)) {
	for i := range b.segs {
		for k := range b.segs[i].marks {
			if m := &b.segs[i].marks[k]; !m.off {
				fn(&b.segs[i], m)
			}
		}
	}
}

// bookGroup 报告一段文字是汉化组、扫图组。
func bookGroup(s string) bool {
	l := newLine(s, 0)
	if find(l.f, bookGroups) >= 0 {
		return true
	}
	t := strings.TrimSpace(string(l.f))
	return strings.HasSuffix(t, "组") || strings.HasSuffix(t, "組")
}

// comicGroups 是只做漫画的组；字幕组、只写“某某组”的多半是动画，不能拿来证明是漫画。
var comicGroups = words("汉化", "漢化", "扫图", "掃圖", "自扫", "掃描", "扫描", "scans", "scanlation", "c.c")

var bookGroups = words("汉化", "漢化", "扫图", "掃圖", "自扫", "掃描", "扫描", "翻译组", "翻譯組", "字幕", "raws", "scans", "scanlation", "c.c")

// publisher 报告一段文字是出版社、文库。
func publisher(s string) bool {
	for _, w := range [...]string{"出版社", "出版", "文库", "文庫", "书局", "書局", "书店", "書店", "集英社", "讲谈社", "講談社", "小学馆", "小學館", "白泉社"} {
		if strings.HasSuffix(s, w) {
			return true
		}
	}
	return false
}

// evidence 是判断一个名字是不是书用得上的说法。
type evidence struct {
	comic, comicOK, novel, novelOK, audio, mixed, whole, soft, group, scan bool
	author, year                                                           bool
	vol, ch, chapters                                                      bool // 写了第几卷、第几话（“集”不算）；写了一共多少章
	firstNovel                                                             bool // “小说”写在“漫画”前面
}

func (b *book) evidence(ext string) (x evidence) {
	b.each(func(s *bookSeg, m *bookMark) {
		switch m.kind {
		case bComic:
			x.comic = true
		case bNovel:
			x.firstNovel = x.firstNovel || !x.comic
			x.novel = true
		case bComicOK:
			x.comicOK = true
		case bNovelOK:
			x.novelOK = true
		case bAudio:
			x.audio = true
		case bMixed:
			x.mixed = true
		case bWhole:
			x.whole = true
		case bSoft:
			x.soft = true
		case bGroup:
			x.group = true
		case bScan:
			x.scan = true
		case bAuthor:
			x.author = true
		case bYear:
			x.year = x.year || !m.weak
		case bVol, bCount:
			x.vol = x.vol || !m.text
		case bCh, bIssue:
			x.ch = x.ch || !m.text
			x.chapters = x.chapters || m.span.To > m.span.From && b.f[m.end-1] == '章'
		}
	})
	for i := range b.segs {
		s := &b.segs[i]
		if (s.bracket && !s.sure || i == 0) && find(b.f[s.a:s.b], comicGroups) >= 0 {
			x.group = true
		}
	}
	switch ext {
	case "cbz", "cbr", "cb7":
		x.comic = true
	case "epub", "mobi", "azw3", "azw", "fb2", "txt":
		x.novelOK = true
	case "mp3", "m4b", "m4a", "ape", "wav":
		x.audio = true
	}
	return x
}

// bookCats 看索引的分类：7020 电子书，7030 漫画，7010 杂志、7040 技术；只写了 7000 的说不准是哪种。
func bookCats(cats []int) (out Kind, unsure bool) {
	comic, novel, other, any := false, false, false, false
	for _, c := range cats {
		switch {
		case c < 7000 || c >= 8000:
			continue
		case c/10 == 703:
			comic = true
		case c/10 == 702:
			novel = true
		case c >= 7010 && c < 7050:
			other = true
		}
		any = true
	}
	switch {
	case comic && !novel:
		return Comic, false
	case novel && !comic:
		return Novel, false
	case other:
		return Other, false
	}
	return "", any
}

// kind 判断是不是书，从上往下先中的算。空着是“不是，照影视的规则认”；doubt 是说不准。
// lib 是保存到的目录属于哪种库，只在没有别的证据时用。影视的规则认得出的几种“其他”也回答空着以外的
// Other，只有 own 是 true 的才按书的写法取名字。
func (b *book) kind(cats []int, ext string, lib Kind) (k Kind, doubt, own bool) {
	x := b.evidence(ext)
	cat, unsure := bookCats(cats)
	titles := 0
	for _, s := range b.segs {
		if s.sure {
			titles++
		}
	}
	switch {
	case x.audio, x.whole && !x.author && !(x.vol || x.ch):
		return Other, false, false
	case titles > 1, x.mixed && !x.author && !(x.vol || x.ch) || x.mixed && !x.author && b.mixedTail():
		return Other, false, true // 作品集、画集、杂志，或者一包好几本
	case x.novel && (!x.comic || x.firstNovel):
		return Novel, false, true
	case x.comic, cat == Comic:
		return Comic, false, true
	case x.soft && !x.novelOK && !x.author:
		return Other, false, true
	case x.comicOK, x.group && (x.vol || x.ch), x.scan && x.year:
		return Comic, false, true
	case cat == Other:
		return Other, false, true
	case cat == Novel, x.novelOK, x.author, x.chapters:
		return Novel, false, true
	case lib.Book():
		return lib, false, true
	case unsure || x.vol:
		return Other, true, true
	}
	return "", false, false
}

// mixedTail 报告画集、周刊这类词是不是说的整包：写了卷数的“合集”照样是一部。
func (b *book) mixedTail() bool {
	found := false
	b.each(func(_ *bookSeg, m *bookMark) {
		if m.kind == bMixed {
			w := string(b.f[m.at:m.end])
			found = found || w != "合集" && w != "合辑" && w != "合輯"
		}
	})
	return found
}

// read 从名字里读出书名、作者、第几卷第几话，写进 g。
func (b *book) read(g *Guess, kind Kind) {
	author, trailing := b.author(), ""
	b.numbers(g, kind)

	type piece struct {
		seg  *bookSeg
		text string
	}
	var in, out, late []piece
	sure, suffix := "", ""
	typed := false
	for i := range b.segs {
		s := &b.segs[i]
		if s.sure {
			if sure == "" {
				sure = b.text(s.a, s.b)
			}
			continue
		}
		whole := b.text(s.a, s.b)
		t := b.name(s)
		switch {
		case s.bracket && bookGroup(whole):
			continue
		case t == "" || Key(t) == "":
			if s.bracket && len(in)+len(out) == 0 {
				for _, m := range s.marks {
					typed = typed || !m.off && (m.kind == bComic || m.kind == bNovel)
				}
			}
			continue
		case partOf(t) && (s.bracket || len(in)+len(out) > 0):
			if suffix == "" && !s.late {
				suffix = t
			}
			continue
		case s.bracket && (publisher(t) || strings.Trim(Key(t), "0123456789") == ""):
			continue
		}
		p := piece{s, t}
		switch {
		case s.late:
			late = append(late, p)
		case s.bracket:
			in = append(in, p)
		default:
			out = append(out, p)
		}
	}
	alt := func(title, by string) {
		if title, by = trimTitle(title), Author(by); Key(title) != "" {
			g.works = append(g.works, Work{title, by})
		}
	}
	var main *bookSeg
	title := sure
	var others []string // 说不准时，另外几种书名
	switch {
	case sure != "":
		if author == "" && len(out)+len(late) > 0 {
			trailing = append(append([]piece{}, out...), late...)[0].text
		}
	case len(out) > 0:
		p := out[0]
		main, title = p.seg, p.text
		if t, ok := dropGroup(title); ok {
			main, title = nil, t
		}
		// (C99) [某社 (林某)] 星港来信 (山中杂记)：末尾括号里是原作的名字
		lead := ""
		for _, q := range in {
			if q.seg.b < p.seg.a {
				lead = q.text
			}
		}
		if lead != "" && author == "" {
			by := lead
			if i := strings.LastIndexAny(lead, "(（"); i > 0 {
				if inner := Author(strings.Trim(lead[i:], "()（）")); inner != "" {
					by = inner
					if j := strings.LastIndexAny(title, "(（"); kind == Comic && j > 0 && strings.IndexAny(title[j:], ")）") > 0 && !partOf(strings.Trim(title[j:], "()（）")) {
						main, title = nil, trimTitle(title[:j])
					}
				}
			}
			switch {
			case hasCJK(by):
				if a := Author(by); utf8.RuneCountInString(a) > 1 { // [台/简] 说的是版本
					author = a
				}
			case !hasCJK(title) || kind == Novel:
				alt(title, by) // [GRP] Star Harbor：外文的多半是组名
			}
		}
		if len(out) > 1 && trailing == "" {
			trailing = out[1].text
		}
	case len(in) > 0:
		p := in[0]
		var rest []piece
		for _, q := range in[1:] {
			rest = append(rest, q)
		}
		if typed && len(rest) > 0 && author == "" {
			// [漫画][林某][星港漫游]
			author = Author(p.text)
			p, rest = rest[0], rest[1:]
		} else if len(rest) > 0 && author == "" {
			q := rest[0]
			if !hasCJK(p.text) && hasCJK(q.text) { // [GRP][星港漫游][林某]：前面的外文是组名
				alt(p.text, "")
				if p, rest = q, rest[1:]; len(rest) == 0 {
					rest = nil
				} else {
					q = rest[0]
				}
			}
			if len(rest) == 0 {
				main, title = p.seg, p.text
				break
			}
			if hasCJK(p.text) && !hasCJK(q.text) && len(rest) > 1 {
				q = rest[1] // [星港漫游][Star Harbor][林某]
			}
			if hasCJK(p.text) == hasCJK(q.text) {
				if personFirst(p.text, q.text) {
					p, q = q, p
				}
				author = Author(q.text)
				alt(q.text, p.text)
				others = append(others, q.text)
				g.doubt(DoubtTitle)
				if author != "" {
					g.doubt(DoubtAuthor)
				}
			}
		}
		main, title = p.seg, p.text
		for _, q := range rest {
			if hasCJK(q.text) != hasCJK(title) && len(others) == 0 {
				others = append(others, q.text) // 另一种文字的书名
				break
			}
		}
		if len(late) > 0 && trailing == "" {
			trailing = late[0].text
		}
	case len(late) > 0:
		main, title = late[0].seg, late[0].text
	}
	if len(out) > 0 && len(late) > 0 && trailing == "" {
		trailing = late[0].text
	}

	tail, by, named := byTail(title)
	switch {
	case named && author == "":
		g.add(tail) // 长夜行 (某某)：标准的文件夹名就是这样写的
		author = by
	case main != nil && title == b.text(main.from, main.to):
		if t, by, splits, ok := b.dashes(title, kind, author != ""); ok {
			title = t
			if author == "" {
				author = by
			}
			g.add(title)
			for _, w := range splits {
				alt(w.Title, w.Author)
				if kind == Novel {
					others = append(others, w.Title)
				}
			}
			if len(splits) > 0 && kind == Novel {
				g.doubt(DoubtTitle)
			}
			break
		}
		b.aliases(g, main.from, main.to, 1)
	default:
		g.add(title)
	}
	if suffix != "" && len(g.Titles) > 0 && !strings.Contains(g.Titles[0], suffix) {
		if partWords[suffix] {
			suffix = "(" + suffix + ")"
		}
		g.Titles[0] += " " + suffix
		for i := range g.works {
			g.works[i].Title += " " + suffix
		}
	}
	for _, t := range others {
		g.add(t)
	}
	g.Author = author
	if author == "" && len(g.Titles) > 0 && person(trailing) {
		alt(g.Titles[0], trailing) // 星港漫游 第01-12卷 林某：也可能是卷名，查到对得上的才算
	}
	if g.Author == "" {
		g.Doubts = slices.DeleteFunc(g.Doubts, func(s string) bool { return s == DoubtAuthor })
	}
}

// author 读“作者：某某”“某某 著”，并把它从书名里去掉。
func (b *book) author() (author string) {
	for i := range b.segs {
		s := &b.segs[i]
		for k := range s.marks {
			m := &s.marks[k]
			if m.kind != bAuthor || m.off {
				continue
			}
			e := m.end
			// 名字到空格、括号为止；外文名里有空格，到下一处标记为止
			for e < len(b.f) && (b.f[e] == '[' || b.f[e] == '(') { // 作者：[雾]某某
				c := e + 1
				for c < len(b.f) && b.f[c] != ']' && b.f[c] != ')' {
					c++
				}
				if c-e > 4 || c+1 >= len(b.f) || !isText(b.f[c+1]) {
					break
				}
				e = c + 1
			}
			start := e
			latin := e < len(b.f) && !isCJK(b.f[e])
			for e < len(b.f) && !strings.ContainsRune("[]()《》|", b.f[e]) && b.f[e] != 0 && (!isBlank(b.f[e]) || latin && e+1 < len(b.f) && !b.markAt(e+1)) {
				e++
			}
			if author == "" {
				author = Author(b.text(start, e))
			}
			m.end = max(m.end, min(e, s.b))
		}
		if author == "" && !s.sure {
			author = b.writtenBy(s)
		}
		s.from, s.to, s.late = s.region(b.line)
	}
	return author
}

// markAt 报告 i 处正好是一处标记的开头。
func (b *book) markAt(i int) bool {
	found := false
	b.each(func(_ *bookSeg, m *bookMark) { found = found || m.at == i && m.kind != bAuthor })
	return found
}

// writtenBy 认“某某著”“某某 著”，记成一处标记。“名著”“原著”不是。
func (b *book) writtenBy(s *bookSeg) string {
	for i := s.a + 1; i < s.b; i++ {
		if b.f[i] != '著' || i+1 < s.b && isText(b.f[i+1]) && !b.markAt(i+1) || strings.ContainsRune("名原专專巨论論编編译譯遗遺合", b.f[i-1]) {
			continue
		}
		e := i
		for e > s.a && isBlank(b.f[e-1]) {
			e--
		}
		a := e
		for a > s.a && isText(b.f[a-1]) && e-a < 12 {
			a--
		}
		if n := e - a; n < 2 || n > 10 {
			continue
		}
		m := bookMark{at: a, end: i + 1, kind: bAuthor}
		s.marks = append(s.marks, m)
		slices.SortStableFunc(s.marks, func(x, y bookMark) int { return x.at - y.at })
		return Author(b.text(a, e))
	}
	return ""
}

// numbers 定第几卷第几话。说不准的不填，由文件自己的名字定。
func (b *book) numbers(g *Guess, kind Kind) {
	var vol, ch Span
	bare, count, extra := false, false, false
	clash := [2]bool{}
	take := func(have *Span, n Span, bad *bool) {
		switch {
		case !have.OK:
			*have = n
		case n == *have || n.From >= have.From && n.To <= have.To:
		case n.From == have.To+10:
			have.To = n.To // 第01卷+第02卷
		default:
			*bad = true
		}
	}
	upTo := false
	b.each(func(_ *bookSeg, m *bookMark) {
		n := m.span
		if upTo && n.OK && n.From == n.To {
			n.From = min(10, n.To)
		}
		upTo = m.kind == bUpTo
		switch m.kind {
		case bVol:
			take(&vol, n, &clash[0])
		case bCh:
			take(&ch, n, &clash[1])
		case bIssue:
			if kind == Comic {
				take(&ch, m.span, &clash[1])
			}
		case bBare:
			bare = true
		case bCount:
			count = true
		case bExtra:
			extra = true
		}
	})
	if clash[0] || count && !vol.OK {
		vol = Span{}
		g.doubt(DoubtSeason)
	}
	if clash[1] || bare && !vol.OK && !ch.OK {
		ch = Span{}
		g.doubt(DoubtEpisode)
	}
	if kind == Novel && ch.OK && ch.To > ch.From && ch.From <= 10 {
		ch = Span{} // “1-1200章”说的是整本
	}
	if extra && vol.From == vol.To && ch.From == ch.To && ch.From%10 == 0 {
		vol, ch = Span{}, Span{} // 番外 第01话：不是正篇的第 1 话
	}
	g.setUnit(Unit{vol, ch})
	g.Pack = vol.To > vol.From || kind == Comic && ch.To > ch.From
}

// byTail 把书名末尾括号里的人名分出来。书名里还有第二对括号的，后面那对多半是网站名。
func byTail(s string) (title, author string, ok bool) {
	title, author = SplitAuthor(s)
	if t, a := SplitAuthor(title); a != "" && person(a) {
		title, author = t, a
	}
	return title, author, person(author) && Key(title) != ""
}

// personFirst 报告“[甲][乙]”更像是作者在前：甲是两三个字的人名，乙比它长。
func personFirst(a, b string) bool {
	n := utf8.RuneCountInString(a)
	return (n == 2 || n == 3) && utf8.RuneCountInString(b) > n && strings.ContainsRune(surnames, first(a)) && !strings.ContainsRune(surnames, first(b))
}

const surnames = "赵钱孙李周吴郑王冯陈褚卫蒋沈韩杨朱秦许何吕张孔曹严魏陶姜戚谢邹喻窦章苏潘葛范彭郎鲁韦马苗方俞任袁柳史唐费廉薛雷贺倪汤滕殷罗毕郝邬安常于傅齐康伍余顾孟黄穆萧尹姚邵汪祁毛狄米戴宋庞熊纪舒屈项祝董梁杜阮蓝闵季贾路江童颜郭梅盛林钟徐邱骆高夏蔡田樊胡凌霍虞万柯卢莫房裘丁邓洪包诸左石崔吉龚程邢裴陆荣翁荀甄曲封储靳段焦巴牧谷车侯宓蓬全班仰秋仲伊宫宁仇甘武符刘景詹龙叶幸司黎薄印白蒲邰从鄂索赖卓蔺屠蒙池乔阴郁苍闻莘党翟谭贡劳申扶冉宰郦雍桑桂牛寿通边燕冀尚农温庄晏柴瞿阎连习容向古易廖庾终步耿满弘匡国文寇广东欧沃利蔚越隆师巩聂晁勾敖融冷辛阚简饶曾关蒯相查游竺权盖益桓公" +
	"趙錢孫吳鄭馮陳衛蔣韓楊許張嚴謝鄒竇蘇魯韋馬湯羅畢鄔顧黃蕭龐紀項藍閔賈顏鍾駱盧鄧龔陸榮劉葉龍喬蒼聞譚勞酈壽邊農莊閻連習滿國廣師鞏聶冷闞簡饒關遊權蓋"

// person 报告一段文字像一个人名：两到四个汉字，或者两三个外文词。
func person(s string) bool {
	if hasCJK(s) {
		n := utf8.RuneCountInString(s)
		return n >= 2 && n <= 6 && !strings.ContainsAny(s, " 0123456789")
	}
	n := len(strings.Fields(s))
	return n >= 2 && n <= 3 && !strings.ContainsAny(s, "0123456789")
}

// dropGroup 去掉写在最前面、没有括号的汉化组：某汉化组 星港漫游。
func dropGroup(t string) (string, bool) {
	head, rest, ok := strings.Cut(t, " ")
	if ok && (strings.HasSuffix(head, "汉化组") || strings.HasSuffix(head, "漢化組")) && Key(rest) != "" {
		return strings.TrimSpace(rest), true
	}
	return t, false
}

var spinoffs = words("外传", "外傳", "extra", "extras", "omake")

func cutComiket(name string) string {
	if head, rest, ok := strings.Cut(strings.TrimLeft(name, "(（"), ")"); ok && comiket(head) {
		return rest
	}
	return name
}

// comiket 是开头的 (C99)：展会的届数。
func comiket(s string) bool {
	k := Key(s)
	return len(k) >= 3 && len(k) <= 4 && k[0] == 'c' && strings.Trim(k[1:], "0123456789") == ""
}

// dashes 看“甲 - 乙”“甲 by 乙”。只有“Doe, Jane - The Long Night”这种带逗号的说得准；
// 别的整串当书名，几种拆法放在 splits 里，查到对得上的才算。没有这种写法时 ok 是 false。
func (b *book) dashes(t string, kind Kind, known bool) (title, author string, splits []Work, ok bool) {
	if known {
		return t, "", nil, false
	}
	sep := " - "
	if strings.Contains(t, " -- ") {
		sep = " -- "
	} else if i := strings.IndexByte(t, '-'); i > 0 && !strings.Contains(t, sep) && allCJK(strings.Replace(t, "-", "", 1)) {
		sep = "-" // 长夜行-某某
	}
	if x, y, ok := strings.Cut(t, sep); ok && Key(x) != "" && Key(y) != "" {
		if last, given, ok := strings.Cut(x, ", "); ok && !hasCJK(x) && len(strings.Fields(last)) == 1 && len(strings.Fields(given)) <= 3 && hasLatin(given) {
			return y, Author(given + " " + last), nil, true
		}
		return t, "", []Work{{y, x}, {x, y}}, true
	}
	if i := strings.LastIndex(strings.ToLower(t), " by "); i > 0 {
		x, y := t[:i], strings.TrimSpace(t[i+4:])
		if Key(y) != "" && Key(x) != "" {
			return t, "", []Work{{x, y}}, true
		}
	}
	// 长夜行 某某：可能是书名带空格，也可能后一截是作者
	if x, y, ok := strings.Cut(t, " "); ok && kind == Novel && hasCJK(x) && hasCJK(y) && person(y) && !hasLatin(t) && !partOf(strings.Trim(y, "()（）")) {
		splits = []Work{{x, y}}
		if person(x) {
			splits = append(splits, Work{y, x})
		}
		return t, "", splits, true
	}
	return t, "", nil, false
}

func allCJK(s string) bool {
	for _, r := range s {
		if !isCJK(r) {
			return false
		}
	}
	return s != ""
}

// ReadUnit 从一个文件（或者图片文件夹）的名字认出第几卷第几话，titles 是书名（可以不给），name 不带扩展名。
// alone 是只写着一个数字时按什么算：'v' 是卷，'c' 是话，0 是不算。
// 番外、特典这些不是正篇，返回 false；话数带小数的（第7.5话 番外）是正篇之间的，算。
func ReadUnit(name string, alone byte, titles ...string) (Unit, bool) {
	r := release{line: newLine(cutComiket(name), thisYear()+1)}
	extra := false
	for _, t := range titles {
		if t != "" && r.mask(t) {
			extra = find(r.f, spinoffs) >= 0 // 星港漫游外传 是另一部
			break
		}
	}
	var u Unit
	var bare Span
	n, clash := 0, false
	take := func(have *Span, n Span) {
		switch {
		case !have.OK || n.From >= have.From && n.To <= have.To:
			*have = n // 第05话 全12话：说的是第 5 话
		case n.From > have.From || n.To < have.To:
			clash = true // 第1话 第3话
		}
	}
	for i := 0; i <= len(r.f); {
		// 一对括号里的另算一段
		e := i
		for e < len(r.f) && r.f[e] != '[' && r.f[e] != ']' {
			e++
		}
		in := i > 0 && r.f[i-1] == '[' && e < len(r.f)
		for _, m := range r.bookMarks(i, e, in, true) {
			switch {
			case m.off:
			case m.kind == bVol:
				take(&u.Vol, m.span)
			case m.kind == bCh || m.kind == bIssue:
				take(&u.Ch, m.span)
			case m.kind == bCount && !u.Vol.OK:
				u.Vol = m.span // 文件名上的“12卷”就是第 12 卷
			case m.kind == bExtra:
				extra = true
			}
		}
		i = e + 1
	}
	if clash || extra && !(u.Ch.OK && u.Ch.From%10 > 0) {
		return Unit{}, false
	}
	if u.Vol.OK || u.Ch.OK {
		return u, true
	}
	if alone == 0 {
		return u, false
	}
	// 去掉书名和标记以后只剩一处数字
	for i := 0; i < len(r.f); i++ {
		if !isDigit(r.f[i]) || i > 0 && (isWord(r.f[i-1]) || r.f[i-1] == '.' && i > 1 && isDigit(r.f[i-2])) {
			continue
		}
		s := scanner{line: r.line, b: len(r.f), last: -1, season: -1}
		v, e, ok := s.bookNum(i)
		w, e2 := s.joined(v, e)
		if ok {
			e = s.fixed(e2)
		}
		if !ok || isText(s.at(e)) || v >= 19000 && v <= 21000 {
			for i+1 < len(r.f) && isDigit(r.f[i+1]) {
				i++
			}
			if ok && !isText(s.at(e)) || i > 0 && isWord(s.at(i+1)) {
				continue
			}
			n += 2
			continue
		}
		bare = Span{v, w, true}
		n++
		i = e
	}
	if n != 1 {
		return Unit{}, false
	}
	if alone == 'v' {
		u.Vol = bare
	} else {
		u.Ch = bare
	}
	return u, true
}
