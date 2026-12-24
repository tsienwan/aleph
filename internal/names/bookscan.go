package names

import (
	"strconv"
	"strings"
)

// 漫画和小说自己的一套标记：卷、话、格式、版本。和影视的（scan.go）分开找，因为同一个字在两边意思不同：
// “第05集”在剧里是一集、在书里是一卷，“繁体中文、高清、webrip”在剧里说明是影视、在漫画里只是说明。

// Num 是卷号或话号，按十分之一存：第 7.5 话是 75。
type Num int

// Span 是第几卷到第几卷、第几话到第几话；OK 是 false 时没有写。
type Span struct {
	From, To Num
	OK       bool
}

// One 是单独的一卷或一话。
func One(n int) Span { return Span{Num(n * 10), Num(n * 10), true} }

// write 是写法唯一的一处：Vol.01、Vol.01-03、Ch.007.5。卷至少两位，话至少三位。
// 要换成“第01卷”“第001话”只改这里和 testdata/volumes.txt；Lumibox 的 internal/transfer/volume.go 里还有一处，要一起改。
func (u Unit) write() string {
	one := func(n Num, width int) string {
		s := strconv.Itoa(int(n) / 10)
		s = strings.Repeat("0", max(width-len(s), 0)) + s
		if d := n % 10; d > 0 {
			s += "." + strconv.Itoa(int(d))
		}
		return s
	}
	span := func(head string, s Span, width int) string {
		if !s.OK {
			return ""
		}
		out := " " + head + one(s.From, width)
		if s.To > s.From {
			out += "-" + one(s.To, width)
		}
		return out
	}
	return span("Vol.", u.Vol, 2) + span("Ch.", u.Ch, 3)
}

// Unit 是一个文件（或者一个装着图的文件夹）说自己是第几卷、第几话。
type Unit struct{ Vol, Ch Span }

// UnitName 是一卷、一话的标准名字，不带扩展名：“星港漫游 Vol.02 Ch.007.5”。
func UnitName(title string, u Unit) string { return Clean(title) + u.write() }

type bookKind uint8

const (
	bNoise   bookKind = iota // 语言、清晰度、出版社、完结：只切断书名
	bVol                     // 第几卷，a 到 b
	bCh                      // 第几话，a 到 b
	bIssue                   // “012 (2021)”“#12”：英文漫画的话
	bCount                   // “12卷”：是第 12 卷还是一共 12 卷，说不准
	bBare                    // 01-12、[05]：不知道是卷还是话
	bVersion                 // v1.02
	bYear                    // (2021)、(2019-2022)
	bExtra                   // 番外、特典
	bComic                   // “漫画”这类词，写明了是漫画
	bComicOK                 // 单行本、扫图、cbz：没有别的说法时是漫画
	bNovel                   // “小说”这类词
	bNovelOK                 // epub、txt、全本：没有别的说法时是小说
	bFile                    // pdf、jpg、zip：两种都可能
	bScan                    // (Digital)、(webrip)：和年份一起时是英文漫画
	bGroup                   // 汉化
	bAudio                   // 有声书
	bWhole                   // 贴在后面的“全集”
	bMixed                   // 画集、杂志、教材、合集
	bSoft                    // PC、安卓
	bAuthor                  // “作者：”，end 是名字开始的地方
	bUpTo                    // “更新至”：后面的数是一共有多少
)

type bookMark struct {
	at, end int
	kind    bookKind
	span    Span
	text    bool // 集数写成“集”：不能拿来证明是书
	weak    bool // 书名里也常见的词：自己待在括号里，或者后面全是标记才算
	off     bool
}

type bookWord struct {
	w    []rune
	kind bookKind
	tail bool // 贴在书名后面也算：长夜行精校版、星港漫游画集
}

var bookCJK = map[rune][]bookWord{}

func init() {
	add := func(k bookKind, tail bool, words ...string) {
		for _, w := range words {
			r := []rune(w)
			list := bookCJK[r[0]]
			i := 0
			for i < len(list) && len(list[i].w) >= len(r) {
				i++ // 长的排前面，先认长的
			}
			list = append(list, bookWord{})
			copy(list[i+1:], list[i:])
			list[i] = bookWord{r, k, tail}
			bookCJK[r[0]] = list
		}
	}
	add(bComic, false, "漫画", "漫畫", "漫画版", "漫畫版", "コミック", "一般コミック", "条漫", "條漫", "韩漫", "韓漫", "同人志", "同人誌", "连环画")
	add(bComicOK, false, "扫图", "掃圖", "扫图版", "图源", "圖源")
	add(bComicOK, true, "单行本", "單行本")
	add(bNovel, false, "小说", "小說", "轻小说", "輕小說", "长篇小说", "网络小说", "言情小说", "玄幻小说", "小说版", "ライトノベル")
	add(bNovelOK, true, "全本", "精校", "精校版", "精校本", "精校全本", "精校完本", "精排版", "完本")
	add(bAudio, true, "有声书", "有聲書", "有声小说", "有聲小說", "有声读物", "有声剧", "有声漫画", "广播剧", "廣播劇", "评书", "評書")
	add(bMixed, true, "画集", "畫集", "原画集", "写真", "写真集", "寫真集", "设定集", "設定集", "公式书", "公式書", "周刊", "週刊", "期刊", "杂志", "雜誌", "教材", "习题", "习题集",
		"教程", "作品集", "作品全集", "合集", "合輯", "合辑", "套图")
	add(bSoft, false, "安卓", "安卓版", "手游", "游戏", "遊戲", "单机游戏", "安装包", "绿色版", "破解版", "硬盘版", "电脑版")
	add(bGroup, false, "汉化", "漢化", "汉化版", "漢化版", "个人汉化", "個人漢化")
	add(bExtra, true, "番外", "番外篇", "番外编", "番外集", "番外小册子", "特典", "小册子", "小冊子", "附录", "附錄", "特别篇", "特別篇")
	add(bUpTo, false, "更新至", "更新到", "更至", "连载至", "連載至", "已更新至")
	add(bNoise, true, "全集", "完结", "完結", "已完结", "已完結", "未删减", "未删节", "无删减")
	add(bNoise, false, "全", "完", "终", "終", "连载", "連載", "连载中", "全套", "套装", "全文", "全卷",
		"简体", "簡體", "繁体", "繁體", "简中", "繁中", "中文", "中字", "日文", "英文", "日语", "双语", "中英", "中日", "对照", "中文版", "日文版", "英文版", "简体版", "繁体版", "繁體版", "简体中文", "繁体中文", "簡體中文", "繁體中文",
		"台版", "港版", "日版", "大陆版", "高清", "高清版", "超清", "清晰", "清晰版", "扫描", "掃描", "扫描版", "掃描版", "电子版", "電子版", "电子书", "電子書", "数位版", "數位版", "实体书", "自购", "自扫", "自掃", "黑白", "全彩", "彩色", "无水印", "無水印", "无修正", "無修正",
		"中国翻訳", "中国翻译", "校对", "校对版", "整理", "打包", "下载", "下載", "更新", "更新中", "官方", "插图", "插圖", "带插图", "附插图", "格式", "三格式", "多格式", "附", "含", "带", "和",
		"东立", "東立", "尖端", "青文", "长鸿", "長鴻", "角川", "台湾角川", "台灣角川", "天闻角川", "天聞角川", "玉皇朝", "文化传信", "出版", "出版社")
}

// bookLatin 是单独成词的外文标记（全小写）。
var bookLatin = map[string]bookWord{}

func init() {
	add := func(k bookKind, weak bool, words ...string) {
		for _, w := range words {
			bookLatin[w] = bookWord{kind: k, tail: weak}
		}
	}
	add(bComicOK, false, "cbz", "cbr", "cb7")
	add(bNovelOK, false, "epub", "mobi", "azw3", "azw", "fb2", "txt", "epub3")
	add(bFile, false, "pdf", "jpg", "jpeg", "png", "webp", "zip", "rar", "7z", "kindle", "djvu")
	add(bComic, false, "manhua", "manhwa", "webtoon")
	add(bComic, true, "manga", "comic", "comics")
	add(bNovel, true, "novel", "novels", "ln")
	add(bScan, true, "digital", "webrip", "c2c")
	add(bNoise, true, "hq", "hd", "retail", "raw", "raws", "scan", "scans", "eng", "english", "jp", "jpn", "chs", "cht", "gb", "big5", "cn", "tw", "complete", "ebook", "ebooks", "end", "fin", "ongoing", "official", "f")
	add(bSoft, true, "pc", "steam", "android", "ios", "apk", "switch", "nsw")
	add(bAudio, true, "mp3", "m4b", "m4a", "audiobook")
}

func unitKind(r rune) (bookKind, bool) {
	switch r {
	case '卷', '巻', '册', '冊', '集':
		return bVol, true
	case '话', '話', '回', '章':
		return bCh, true
	}
	return 0, false
}

// bookMarks 找出 [a, b) 里的标记，按位置从前往后。file 说明这是一个文件的名字，不是资源名。
func (l *line) bookMarks(a, b int, bracket, file bool) []bookMark {
	s := scanner{line: l, a: a, b: b, bracket: bracket, last: -1, season: -1}
	var out []bookMark
	put := func(i int, m bookMark) int {
		m.at = i
		out = append(out, m)
		s.last = m.end
		return m.end
	}
	for i := a; i < b; {
		if l.f[i] == 0 {
			i++
			continue
		}
		if ms, end := s.bookRun(i); end > i {
			for _, m := range ms {
				put(m.at, m)
			}
			i = end
			continue
		}
		if m, ok := s.bookMatch(i, file); ok && m.end > i {
			i = put(i, m)
			continue
		}
		if isWord(l.f[i]) {
			for i < b && isWord(l.f[i]) {
				i++
			}
			continue
		}
		i++
	}
	s.bookSettle(out)
	return out
}

// bookSettle 去掉没有旁证的弱标记：书名里也有 Digital、PC 这些词。
func (s *scanner) bookSettle(ms []bookMark) {
	blank := func(i, j int) bool {
		for ; i < j; i++ {
			if isText(s.f[i]) {
				return false
			}
		}
		return true
	}
	next := s.b
	for i := len(ms) - 1; i >= 0; i-- {
		m := &ms[i]
		tail := blank(m.end, next)
		if m.weak {
			open := m.at - 1
			for isBlank(s.at(open)) {
				open--
			}
			inside := s.at(open) == '(' && strings.ContainsRune(")-,+ ", s.at(m.end)) || s.bracket && blank(s.a, m.at) && tail
			m.off = !inside && !(tail && s.textBefore(m.at))
		}
		if !m.off {
			next = m.at
		}
	}
	// Pulp Novel 2019：后面只有年份的，novel、comic 是片名里的字
	firm := false
	for _, m := range ms {
		switch m.kind {
		case bVol, bCh, bIssue, bCount, bBare, bComicOK, bNovelOK, bFile, bAuthor:
			firm = firm || !m.off
		}
	}
	for i := range ms {
		m := &ms[i]
		if firm || !m.weak || m.kind != bNovel && m.kind != bComic || s.at(m.at-1) == '(' || s.bracket {
			continue
		}
		switch string(s.f[m.at:m.end]) {
		case "novel", "novels", "comic", "comics":
			m.off = true
		}
	}
}

// bookNum 读一个卷号或话号：阿拉伯数字最多四位，可以带一位小数；或者中文数字。
func (s *scanner) bookNum(i int) (n Num, end int, ok bool) {
	if v, e, c := s.number(i); c > 0 {
		if s.at(e) == '.' && isDigit(s.at(e+1)) && !isDigit(s.at(e+2)) {
			return Num(v*10) + Num(s.f[e+1]-'0'), e + 2, c <= 4
		}
		return Num(v * 10), e, c <= 4
	}
	// 中文数字，比影视的多认“千”：第一千二百章
	total, cur, start := 0, -1, i
	for ; i < s.b && i-start < 8; i++ {
		r := s.f[i]
		if d, is := numerals[r]; is {
			if cur > 0 {
				d += cur * 10 // 一二 是 12
			}
			cur = d
			continue
		}
		mul := map[rune]int{'十': 10, '百': 100, '千': 1000}[r]
		if mul == 0 {
			break
		}
		total += max(cur, 1) * mul
		cur = -1
	}
	if total += max(cur, 0); i == start || total > 9999 {
		return 0, start, false
	}
	return Num(total * 10), i, true
}

func bookRange(r rune) bool { return rangeSign(r) }

// joined 读数字后面的范围：“-12”“、02”“&02”“-第12”。没有就返回 a 自己。
func (s *scanner) joined(a Num, j int) (Num, int) {
	k := s.skip(j)
	r := s.at(k)
	if !bookRange(r) && r != '、' && r != '&' && r != '+' && r != '和' {
		return a, j
	}
	k = s.skip(k + 1)
	if s.at(k) == '第' {
		k = s.skip(k + 1)
	}
	b, e, ok := s.bookNum(k)
	if !ok || b <= a || !bookRange(r) && b != a+10 {
		return a, j
	}
	return b, e
}

// bookMatch 看 i 处是不是一处带数字的标记，或者单独成词的外文标记。
func (s *scanner) bookMatch(i int, file bool) (bookMark, bool) {
	c, prev := s.f[i], s.at(i-1)
	switch {
	case c == '第':
		return s.bookOrdinal(i, file)
	case (c == '全' || c == '共') && !(isCJK(s.at(i+1)) && numerals[s.at(i+1)] == 0 && s.at(i+1) != '十' && s.at(i+1) != '百'):
		if n, e, ok := s.bookNum(s.skip(i + 1)); ok && n >= 10 {
			if k, ok := unitKind(s.at(s.skip(e))); ok && !s.unitWord(s.skip(e)) {
				return bookMark{end: s.skip(e) + 1, kind: k, span: Span{10, n, true}, text: s.at(s.skip(e)) == '集'}, true
			}
		}
	case (c == '卷' || c == '话' || c == '話') && isDigit(s.at(i+1)) && !isCJK(prev):
		// 卷01-12、话001-010
		if n, e, ok := s.bookNum(i + 1); ok {
			n2, e := s.joined(n, e)
			if k, _ := unitKind(c); !isText(s.at(e)) || s.knownAt(e) {
				return bookMark{end: e, kind: k, span: Span{n, n2, true}}, true
			}
		}
	case c == '卷':
		// 卷三；“试卷三”“问卷一”不是
		if n, e, ok := s.bookNum(s.skip(i + 1)); ok && !strings.ContainsRune("试試考问問答画畫席开開案", prev) && (!isCJK(s.at(e)) || s.knownAt(e)) && !isWord(s.at(e)) {
			return bookMark{end: e, kind: bVol, span: Span{n, n, true}}, true
		}
	case c == '#':
		if n, e, ok := s.bookNum(i + 1); ok && isDigit(s.at(i+1)) && !isText(s.at(e)) && s.textBefore(i) {
			return bookMark{end: e, kind: bIssue, span: Span{n, n, true}}, true
		}
	case c == '作' || c == '著' || c == '原':
		if m, ok := s.bookAuthor(i); ok {
			return m, true
		}
	case isDigit(c) && (s.last == i || !isWord(prev)):
		return s.bookDigits(i)
	case c >= 'a' && c <= 'z' && (s.last == i || !isWord(prev)):
		return s.bookWord(i)
	case numerals[c] > 0 || c == '十' || c == '百':
		// 三卷全、一至五卷；“三回”这种单独的不认
		if n, e, ok := s.bookNum(i); ok && !isCJK(prev) || ok && numerals[prev] == 0 && s.joins(e) {
			b, e := s.joined(n, e)
			u := s.skip(e)
			if k, ok := unitKind(s.at(u)); ok && !s.unitWord(u) && (b > n || k == bVol && s.wholeAt(u+1)) {
				if b == n {
					n = 10
				}
				return bookMark{end: u + 1, kind: k, span: Span{n, b, true}, text: s.at(u) == '集'}, true
			}
		}
	}
	return bookMark{}, false
}

func (s *scanner) joins(e int) bool { return bookRange(s.at(s.skip(e))) }

// wholeAt 报告 i 处写着“全”“完”“完结”：12卷全 说的是一共。
func (s *scanner) wholeAt(i int) bool {
	i = s.skip(i)
	r := s.at(i)
	return (r == '全' || r == '完' || r == '终' || r == '終') && (!isCJK(s.at(i+1)) || s.at(i+1) == '结' || s.at(i+1) == '結' || s.at(i+1) == '本' || s.at(i+1) == '套')
}

// knownAt 报告 i 处的中文是书的标记，不是书名、卷名的一部分。
func (s *scanner) knownAt(i int) bool {
	_, end := s.bookRun(i)
	return end > i
}

// bookOrdinal 认“第……卷、话”，以及它们的范围。“第几季、第几部”留在书名里：它们的卷和话从头数，另算一部。
func (s *scanner) bookOrdinal(i int, file bool) (bookMark, bool) {
	a, e, ok := s.bookNum(s.skip(i + 1))
	if !ok {
		return bookMark{}, false
	}
	b, e := s.joined(a, e)
	u := s.skip(e)
	kind, ok := unitKind(s.at(u))
	if !ok || s.unitWord(u) || s.at(u) == '卷' && s.at(u+1) == '宗' || s.at(u) == '回' && s.at(u+1) == '廊' {
		return bookMark{}, false
	}
	end := u + 1
	if b == a {
		// 第1卷-第12卷
		if w, k := s.joined(a, end); w > a {
			if again, ok := unitKind(s.at(s.skip(k))); ok && again == kind {
				b, end = w, s.skip(k)+1
			}
		}
	}
	if !file && !s.textBefore(i) && isCJK(s.at(end)) && !s.wholeAt(end) && !s.knownAt(end) {
		return bookMark{}, false // 第一卷雾港：在最前面又连着别的字，是书名
	}
	return bookMark{end: s.fixed(end), kind: kind, span: Span{a, b, true}, text: s.at(u) == '集'}, true
}

// fixed 跳过话数后面的 v2：它是修正版，不是第 2 卷。
func (s *scanner) fixed(j int) int {
	k := s.skip(j)
	if s.at(k) == 'v' && isDigit(s.at(k+1)) && !isWord(s.at(k+2)) && s.at(k+2) != '.' && s.at(k+2) != '-' {
		return k + 2
	}
	return j
}

// bookDigits 认数字开头的：1-5卷、101话、012 (2021)、(2021)、01-12。
func (s *scanner) bookDigits(i int) (bookMark, bool) {
	v, j, n := s.number(i)
	if n > 4 {
		return bookMark{}, false
	}
	paren := s.at(i-1) == '('
	if s.yearLike(v, n) {
		e := j
		if r := s.at(j); r == '-' || r == '~' {
			if w, k, m := s.number(j + 1); s.yearLike(w, m) {
				e = k
			}
		}
		if s.at(e) == '年' {
			return bookMark{}, false
		}
		if paren && (s.at(e) == ')' || s.at(e) == ',') || s.bracket && s.skip(s.a) == i && s.skip(e) == s.b {
			return bookMark{end: e, kind: bYear}, true
		}
		if _, e2, ok := s.bookNum(i); ok && !isCJK(s.at(i-1)) && s.textBefore(i) {
			if _, unit := unitKind(s.at(s.skip(e2))); !unit && !bookRange(s.at(e2)) && !isText(s.at(e2)) {
				return bookMark{end: e, kind: bYear, weak: true}, true
			}
		}
	}
	a, e, ok := s.bookNum(i)
	if !ok {
		return bookMark{}, false
	}
	b, e := s.joined(a, e)
	u := s.skip(e)
	if kind, ok := unitKind(s.at(u)); ok && !s.unitWord(u) {
		m := bookMark{end: s.fixed(u + 1), kind: kind, span: Span{a, b, true}, text: s.at(u) == '集'}
		switch {
		case b > a:
		case s.wholeAt(u + 1):
			m.span.From = 10
		case kind == bCh || s.f[i] == '0' || s.at(u) == '巻':
		case s.at(u) == '集':
			return bookMark{}, false
		default:
			m.kind = bCount
		}
		if m.span.OK = m.span.From <= m.span.To; m.span.OK && (b > a || !isCJK(s.at(u+1)) || s.wholeAt(u+1) || s.knownAt(u+1)) {
			return m, true
		}
		return bookMark{}, false
	}
	e = s.fixed(e)
	if isText(s.at(e)) && !s.knownAt(e) || s.at(i-1) == '.' && isDigit(s.at(i-2)) {
		return bookMark{}, false
	}
	if n == 3 && v < 1000 { // 英文漫画的裸数字：后面紧跟着括号里的年份
		k := s.skip(e)
		if y, end, c := s.number(k + 1); s.at(k) == '(' && s.yearLike(y, c) && (s.at(end) == ')' || s.at(end) == '-') {
			return bookMark{end: e, kind: bIssue, span: Span{a, b, true}}, true
		}
	}
	// 在一对括号里单独的数字，或者书名后面补了零的数字、范围
	alone := s.bracket && !s.textBefore(i)
	if alone && !s.textLeft(e, s.b, nil) || (s.textBefore(i) || s.last >= 0) && (s.f[i] == '0' && n >= 2 || b > a && (n >= 2 || a == 10)) {
		return bookMark{end: e, kind: bBare, span: Span{a, b, true}}, true
	}
	return bookMark{}, false
}

var bookUnits = map[string]bookKind{"vol": bVol, "vols": bVol, "volume": bVol, "volumes": bVol, "v": bVol, "book": bVol, "tome": bVol,
	"ch": bCh, "chs": bCh, "chap": bCh, "chapter": bCh, "chapters": bCh, "c": bCh, "ep": bCh, "episode": bCh}

// bookWord 认外文词开头的标记：Vol.01、v01-v12、Ch.7.5、EPUB。
func (s *scanner) bookWord(i int) (bookMark, bool) {
	e := i
	for c := s.at(e); c >= 'a' && c <= 'z'; c = s.at(e) {
		e++
	}
	head := string(s.f[i:e])
	if kind, ok := bookUnits[head]; ok {
		if m, ok := s.bookUnit(i, e, head, kind); ok {
			return m, true
		}
	}
	e = s.wordEnd(i)
	word := string(s.f[i:e])
	if word == "a" { // The Long Night: A Novel
		if k, ok := s.has(s.gap(e), "novel"); ok && !isText(s.at(k)) && s.textBefore(i) {
			return bookMark{end: k, kind: bNovel, weak: true}, true
		}
	}
	if s.at(e) == '版' && !isCJK(s.at(e+1)) { // DL版、epub版
		if w, ok := bookLatin[word]; ok || word == "dl" || word == "web" {
			return bookMark{end: e + 1, kind: w.kind}, true
		}
	}
	if word == "light" || word == "web" || word == "graphic" {
		for _, w := range [...]string{"novels", "novel"} {
			if k, ok := s.has(s.gap(e), w); ok && !isText(s.at(k)) {
				kind := bNovel
				if word == "graphic" {
					kind = bComic
				}
				return bookMark{end: k, kind: kind, weak: true}, true
			}
		}
	}
	if w, ok := bookLatin[word]; ok && (!isCJK(s.at(e)) || s.knownAt(e)) {
		return bookMark{end: e, kind: w.kind, weak: w.tail}, true
	}
	return bookMark{}, false
}

func (s *scanner) yearAt(i int) bool {
	v, _, n := s.number(i)
	return s.yearLike(v, n)
}

func (s *scanner) bookUnit(i, e int, head string, kind bookKind) (bookMark, bool) {
	j := e
	switch head {
	case "v", "c":
	default:
		for r := s.at(j); r == '.' || isBlank(r) || r == '-'; r = s.at(j) {
			j++
		}
	}
	if !isDigit(s.at(j)) {
		return bookMark{}, false
	}
	a, k, ok := s.bookNum(j)
	if !ok {
		return bookMark{}, false
	}
	if head == "v" {
		// v1.02、v2.1、v1.0.3 是版本号
		if _, d, n := s.number(j); n <= 3 && s.at(d) == '.' && isDigit(s.at(d+1)) && !s.yearAt(d+1) {
			for isDigit(s.at(d)) || s.at(d) == '.' && isDigit(s.at(d+1)) {
				d++
			}
			return bookMark{end: d, kind: bVersion}, !isWord(s.at(d))
		} else if n > 3 {
			return bookMark{}, false
		}
	}
	if head == "c" && !isDigit(s.at(e+1)) || head == "book" && !s.textBefore(i) {
		return bookMark{}, false
	}
	b := a
	if t := s.skip(k); bookRange(s.at(t)) {
		t = s.skip(t + 1)
		x := t
		for c := s.at(x); c >= 'a' && c <= 'z' && x-t < 8; c = s.at(x) {
			x++
		}
		if x > t && bookUnits[string(s.f[t:x])] == kind {
			for r := s.at(x); r == '.' || isBlank(r); r = s.at(x) {
				x++
			}
			t = x
		}
		if w, end, ok := s.bookNum(t); ok && isDigit(s.at(t)) && w > a && !isWord(s.at(end)) && !s.yearLike(int(w/10), end-t) {
			b, k = w, end
		}
	}
	k = s.fixed(k)
	if isWord(s.at(k)) || isCJK(s.at(k)) && !s.knownAt(k) && kind != bCh {
		return bookMark{}, false
	}
	return bookMark{end: k, kind: kind, span: Span{a, b, true}}, true
}

// bookAuthor 认“作者：”“作者 某某”。span.From 不用；end 是名字开始的地方。
func (s *scanner) bookAuthor(i int) (bookMark, bool) {
	for _, w := range [...]string{"作者", "著者", "原作者"} {
		j, ok := s.has(i, w)
		if !ok {
			continue
		}
		p := s.at(i - 1)
		k := s.skip(j)
		if s.at(k) == ':' {
			return bookMark{end: s.skip(k + 1), kind: bAuthor}, true
		}
		// 没有冒号时前后都要断开：“无名作者 归来”是书名
		if k > j && !isText(p) && isText(s.at(k)) && s.textBefore(i) {
			return bookMark{end: k, kind: bAuthor}, true
		}
	}
	return bookMark{}, false
}

// bookRun 看从 i 起的一串中文是不是全由词表里的词拼成；贴在书名后面的只认几个。
// 返回这一串里的标记和结尾；不是时结尾是 i。
func (s *scanner) bookRun(i int) ([]bookMark, int) {
	if !isCJK(s.at(i)) {
		return nil, i
	}
	start := !isCJK(s.at(i-1)) || s.last == i
	var out []bookMark
	glued := start
	j := i
	for isCJK(s.at(j)) {
		if r := s.f[j]; j > i && (r == '第' || r == '全' || r == '共' || r == '卷' || r == '作') {
			if _, ok := s.bookMatch(j, false); ok {
				break // 后面是卷和话，由它自己去认
			}
		}
		var hit *bookWord
		list := bookCJK[s.f[j]]
		for k := range list {
			if j+len(list[k].w) <= s.b && string(s.f[j:j+len(list[k].w)]) == string(list[k].w) {
				hit = &list[k]
				break
			}
		}
		if hit == nil {
			return nil, i
		}
		if j == i && (s.f[j] == '全' || s.f[j] == '共') {
			if m, ok := s.bookMatch(j, false); ok && m.kind != bNoise {
				return nil, i
			}
		}
		glued = glued || hit.tail
		m := bookMark{at: j, end: j + len(hit.w), kind: hit.kind}
		if !start && j == i && string(hit.w) == "全集" {
			m.kind = bWhole // 某某全集：多半是一位作者的作品集
		}
		out = append(out, m)
		j += len(hit.w)
	}
	if !glued || !start && j-i < 2 {
		return nil, i
	}
	for k := len(out) - 2; k >= 0; k-- { // 官方设定集：是一个词
		if out[k].kind == bNoise && out[k+1].kind == bMixed {
			out[k].kind = bMixed
		}
	}
	return out, j
}
