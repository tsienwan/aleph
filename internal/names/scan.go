package names

import (
	"slices"
	"unicode"
	"unicode/utf8"
)

// markKind 是在名字里认出来的一处标记。
type markKind uint8

const (
	mTag         markKind = iota // 清晰度、编码、语言这类
	mYear                        // 年份的候选，定下来的那个才切断片名
	mYears                       // 2019-2023
	mDate                        // 2024.03.08
	mSeason                      // 第几季，a 到 b
	mSE                          // S01E02：s 季，a 到 b 集
	mEp                          // 第几集，a 到 b
	mPack                        // 整包；知道范围时是 a 到 b
	mCount                       // “12集”：是第 12 集还是一共 12 集，说不准
	mHalf                        // 07.5 这样的
	mIssue                       // 第几期：有时指季，有时指集
	mVolume                      // Vol.01：一卷里有好几集
	mDone                        // 完结
	mComplete                    // The Complete Series
	mSpecial                     // OVA、番外
	mCollection                  // 合集、三部曲
	mMovie                       // 剧场版、The Movie；留在片名里
	mSeasonMaybe                 // 最终季、第二部；留在片名里
	mEpMaybe                     // 群星渡口12：留在片名里
)

// style 是集数的写法，越靠前越可信；同一种写法找到两处不同的就说不准。
type style uint8

const (
	byWord    style = iota + 1 // 第05集
	byEP                       // EP05、#05、1of6
	byDash                     // “ - 05”
	byBracket                  // [05]
	byBare                     // 05
)

type mark struct {
	at, end int
	kind    markKind
	a, b, s int
	tag     tag
	style   style
	ranged  bool // mPack：写的是范围（01-12），不是总数
	sure    bool // mYear：写成“2021年”；mCollection：写明了是合集
	stay    bool // 留在片名里，只说明类型：Fog Harbor Trilogy
	off     bool // 弱标记没有得到旁边的证实，不算
}

// keep 报告这处标记留在片名里，不切断它。
func (m mark) keep() bool {
	return m.off || m.stay || m.kind == mMovie || m.kind == mSeasonMaybe || m.kind == mEpMaybe
}

const (
	maxRunes  = 400 // 资源名再长，后面的也不看
	maxSeason = 99  // Lumibox 收的季最大是 99
)

// line 是一个名字的两份：o 是原样，f 全角换半角、大写换小写，两份一个字对一个字。
type line struct {
	o, f    []rune
	group   bool // 以方括号开头，像字幕组的写法
	maxYear int
}

func newLine(s string, maxYear int) *line {
	n := min(utf8.RuneCountInString(s), maxRunes)
	l := &line{o: make([]rune, 0, n), f: make([]rune, 0, n), maxYear: maxYear}
	for i, r := range s {
		if len(l.o) == maxRunes {
			break
		}
		if r == utf8.RuneError {
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				continue
			}
		}
		if r >= 0x7f || r < ' ' {
			switch {
			case unicode.IsSpace(r) || invisible(r):
				r = ' '
			case !unicode.IsGraphic(r):
				continue
			}
		}
		l.o, l.f = append(l.o, r), append(l.f, fold(r))
	}
	return l
}

// invisible 是算字母、符号却看不见的几个字。
func invisible(r rune) bool {
	return r == 0x115f || r == 0x1160 || r == 0x3164 || r == 0xffa0 || r == 0x2800
}

// fold 统一全半角和大小写，几种横线、波浪线换成一种。
func fold(r rune) rune {
	switch {
	case r < 0x80:
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	case r >= 0xff01 && r <= 0xff5e:
		return fold(r - 0xfee0)
	case r >= 0x2010 && r <= 0x2015 || r == 0x2212:
		return '-'
	case r == '〜' || r == '∼':
		return '~'
	case r == '’' || r == '‘':
		return '\''
	case r == '【' || r == '〖' || r == '〔':
		return '['
	case r == '】' || r == '〗' || r == '〕':
		return ']'
	case r == '｜' || r == '│' || r == '丨':
		return '|'
	}
	return unicode.ToLower(r)
}

// isCJK 是中文、日文、韩文的字。这些字之间没有空格，旁边算不算“词的边界”要另外判断。
func isCJK(r rune) bool {
	return r >= 0x3400 && r <= 0x9fff || r >= 0x3041 && r <= 0x30ff && r != '・' && r != '゠' || r >= 0xac00 && r <= 0xd7a3 ||
		r == '々' || r == '〇' || r >= 0xf900 && r <= 0xfaff || r >= 0x20000 && r <= 0x3ffff || r >= 0xff66 && r <= 0xff9f
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

// isWord 是连成一个外文词的字：字母、数字、附加符号。
func isWord(r rune) bool {
	if r < 0x80 {
		return r >= 'a' && r <= 'z' || isDigit(r) || r >= 'A' && r <= 'Z'
	}
	return !isCJK(r) && (unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r))
}

func isText(r rune) bool { return isWord(r) || isCJK(r) }

func isBlank(r rune) bool { return r == ' ' || r == '_' }

// scanner 在一段文字 [a, b) 里找标记。段的两头就是边界。
type scanner struct {
	*line
	a, b    int
	bracket bool
	last    int // 上一处标记的结尾
	season  int // 上一处季标记的结尾；没有是 -1
	depth   int
}

func (l *line) scan(a, b int, bracket bool) []mark {
	s := scanner{line: l, a: a, b: b, bracket: bracket, last: -1, season: -1}
	var out []mark
	if bracket && b-a <= 5 {
		if c, ok := aloneTags[string(l.f[a:b])]; ok {
			return []mark{{at: a, end: b, tag: tag{class: c}}}
		}
	}
	for i := a; i < b; {
		if m, ok := s.match(i); ok && m.end > i {
			if m.kind == mSeason && m.b > maxSeason {
				m.kind = mIssue // “第2024季”：拿年份当季，编号对不准
			}
			m.at = i
			out = append(out, m)
			s.last = m.end
			if m.kind == mSeason {
				s.season = m.end
			}
			i = m.end
			continue
		}
		if isDigit(l.f[i]) && isCJK(s.at(i-1)) {
			// 雾港来信2021HD中字：数字贴着中文，后面的字母另起一个词
			for i < b && isDigit(l.f[i]) {
				i++
			}
			s.last = i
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
	s.settle(out)
	return out
}

func (s *scanner) at(i int) rune {
	if i < s.a || i >= s.b {
		return 0
	}
	return s.f[i]
}

func (s *scanner) skip(i int) int {
	for isBlank(s.at(i)) {
		i++
	}
	return i
}

// gap 跳过词之间的分隔：空格、点、下划线、短横。
func (s *scanner) gap(i int) int {
	for r := s.at(i); isBlank(r) || r == '.' || r == '-'; r = s.at(i) {
		i++
	}
	return i
}

func (s *scanner) has(i int, w string) (int, bool) {
	for _, r := range w {
		if s.at(i) != r {
			return i, false
		}
		i++
	}
	return i, true
}

func (s *scanner) wordEnd(i int) int {
	for isWord(s.at(i)) {
		i++
	}
	return i
}

// number 读一串阿拉伯数字。n 是位数，没有是 0。
func (s *scanner) number(i int) (v, end, n int) {
	for isDigit(s.at(i)) {
		if n < 9 {
			v = v*10 + int(s.f[i]-'0')
		}
		i++
		n++
	}
	return v, i, n
}

var numerals = map[rune]int{'零': 0, '〇': 0, '一': 1, '二': 2, '两': 2, '兩': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}

// count 读一个数：阿拉伯数字最多四位，或者中文数字（十二、二十三、一百零五、一二）。
func (s *scanner) count(i int) (v, end int, ok bool) {
	if v, end, n := s.number(i); n > 0 {
		return v, end, n <= 4
	}
	cur, start, unit := -1, i, false
	for ; i < s.b; i++ {
		r := s.f[i]
		if d, is := numerals[r]; is {
			if cur > 0 && !unit {
				cur = cur*10 + d // 一二 是 12
			} else {
				cur = d
			}
			unit = false
			continue
		}
		mul := 0
		switch r {
		case '十':
			mul = 10
		case '百':
			mul = 100
		}
		if mul == 0 {
			break
		}
		if cur < 0 || cur == 0 && mul == 10 {
			cur = 1
		}
		v += cur * mul
		cur, unit = 0, true
	}
	if i == start || i-start > 6 {
		return 0, i, false
	}
	return v + max(cur, 0), i, true
}

// match 看 i 处是不是一处标记的开头。
func (s *scanner) match(i int) (mark, bool) {
	c, prev := s.f[i], s.at(i-1)
	switch {
	case c == '-':
		return s.dash(i)
	case c == '#':
		if v, j, n := s.number(i + 1); n > 0 && n <= 4 && !isText(s.at(j)) && !isText(prev) {
			return mark{end: j, kind: mEp, a: v, b: v, style: byEP}, true
		}
	case c == '第':
		return s.ordinal(i)
	case isCJK(c):
		return s.cjk(i)
	case isDigit(c):
		if s.last == i || !isWord(prev) {
			return s.digits(i)
		}
	case c >= 'a' && c <= 'z':
		if s.last == i || !isWord(prev) {
			return s.latin(i)
		}
	}
	return mark{}, false
}

// textBefore 报告这一段里 i 之前有没有字。
func (s *scanner) textBefore(i int) bool {
	for j := s.a; j < i; j++ {
		if isText(s.f[j]) {
			return true
		}
	}
	return false
}

// clear 报告 j 处可以是一个标记的右边界：不是外文词的一半，也不紧跟着别的中文（紧跟着中文标记可以）。
func (s *scanner) clear(j int) bool {
	r := s.at(j)
	if isWord(r) {
		return false
	}
	return !isCJK(r) || s.marked(j)
}

// marked 报告 j 处的中文字开始另一处标记。
func (s *scanner) marked(j int) bool {
	if s.depth > 2 {
		return false
	}
	s.depth++
	old := s.last
	s.last = j
	_, ok := s.match(j)
	s.last = old
	s.depth--
	return ok
}

// endWord 跳过集数后面的 END、完、v2。
func (s *scanner) endWord(j int) int {
	if s.at(j) == 'v' && isDigit(s.at(j+1)) && !isText(s.at(j+2)) {
		j += 2
	}
	k := s.skip(j)
	for _, w := range [...]string{"end", "fin", "final", "完", "终", "全"} {
		if e, ok := s.has(k, w); ok && !isText(s.at(e)) {
			return e
		}
	}
	return j
}

func (s *scanner) yearLike(v, n int) bool { return n == 4 && v >= 1900 && v <= s.maxYear }

// dash 认动漫的写法：“ - 05”。横线前面要有空白，或者紧跟在方括号后面。
func (s *scanner) dash(i int) (mark, bool) {
	if p := s.at(i - 1); p != 0 && !isBlank(p) {
		return mark{}, false
	}
	j := s.skip(i + 1)
	if j == i+1 && s.at(i-1) == 0 {
		return mark{}, false // “-GRP”
	}
	v, k, n := s.number(j)
	if n == 0 || n > 4 || s.yearLike(v, n) {
		return mark{}, false
	}
	if s.at(k) == '.' && isDigit(s.at(k+1)) && !isWord(s.at(k+2)) {
		return mark{end: k + 2, kind: mHalf}, true
	}
	if r := s.at(k); r == '-' || r == '~' {
		if w, e, m := s.number(k + 1); m > 0 && m <= 4 && w > v && !isWord(s.at(e)) {
			return s.episodes(s.endWord(e), v, w, byDash), true
		}
	}
	e := s.endWord(k)
	r := s.at(s.skip(e))
	ok := !isText(s.at(e)) && (r == 0 || r == '(' || r == '-' || r == '[' || s.marked(s.skip(e)))
	if !ok {
		return mark{}, false
	}
	if n == 1 && !s.group {
		return mark{end: e, kind: mEpMaybe, a: v}, true // “雾港来信 - 2”可能是续集
	}
	return mark{end: e, kind: mEp, a: v, b: v, style: byDash}, true
}

func rangeSign(r rune) bool { return r == '-' || r == '~' || r == '至' || r == '到' }

func epUnit(r rune) bool { return r == '集' || r == '话' || r == '話' || r == '回' }

// unitWord 报告单位后面跟的字和它连成了别的词：集团、季度、回合、话题。
func (s *scanner) unitWord(j int) bool {
	switch s.at(j) {
	case '季':
		return s.at(j+1) == '度' || s.at(j+1) == '节'
	case '集':
		return s.at(j+1) == '团' || s.at(j+1) == '團' || s.at(j+1) == '市'
	case '回':
		return s.at(j+1) == '合' || s.at(j+1) == '忆'
	case '话', '話':
		return s.at(j+1) == '题' || s.at(j+1) == '題' || s.at(j+1) == '剧'
	case '期':
		return s.at(j+1) == '间' || s.at(j+1) == '待'
	case '部':
		return s.at(j+1) == '分' || s.at(j+1) == '队'
	}
	return false
}

// ordinal 认“第……季、集、话、回、期、部、卷”，以及它们的范围。
func (s *scanner) ordinal(i int) (mark, bool) {
	a, j, ok := s.count(s.skip(i + 1))
	if !ok {
		return mark{}, false
	}
	b := a
	j = s.skip(j)
	if rangeSign(s.at(j)) || s.at(j) == '、' || s.at(j) == '&' || s.at(j) == '+' {
		k := s.skip(j + 1)
		if s.at(k) == '第' {
			k = s.skip(k + 1)
		}
		w, e, ok := s.count(k)
		if !ok || w <= a {
			return mark{}, false
		}
		b, j = w, s.skip(e)
	}
	unit := s.at(j)
	if s.unitWord(j) {
		return mark{}, false
	}
	if unit == '季' && b == a && a > 10 {
		// 第一二季、第二三季
		if first, last, ok := consecutive(s.f[s.skip(i+1):j]); ok {
			a, b = first, last
		}
	}
	end := j + 1
	// 第一季至第三季、第05集-第06集
	if b == a {
		k := s.skip(end)
		if rangeSign(s.at(k)) || s.at(k) == '&' || s.at(k) == '+' {
			k = s.skip(k + 1)
			if s.at(k) == '第' {
				if w, e, ok := s.count(s.skip(k + 1)); ok && w > a && s.at(s.skip(e)) == unit {
					b, end = w, s.skip(e)+1
				}
			}
		}
	}
	if isCJK(s.at(end)) && !s.textBefore(i) && !s.marked(end) {
		return mark{}, false // “第三季风”“第一回渡口”：在最前面又连着别的字，是片名
	}
	switch {
	case unit == '季':
		return mark{end: end, kind: mSeason, a: a, b: b}, true
	case epUnit(unit):
		return s.episodes(s.endWord(end), a, b, byWord), true
	case unit == '期':
		return mark{end: end, kind: mIssue, a: a, b: b}, true
	case unit == '部' && b == a:
		return mark{end: end, kind: mSeasonMaybe, a: a}, true
	case unit == '部':
		return mark{end: end, kind: mCollection, sure: true}, true
	case unit == '卷' || unit == '巻' || unit == '册' || unit == '冊':
		return mark{end: end, kind: mVolume, a: a, b: b, tag: tag{class: cBook}}, true
	}
	return mark{}, false
}

// consecutive 认连着写的几个中文数字：一二、二三四。
func consecutive(rs []rune) (first, last int, ok bool) {
	for i, r := range rs {
		d, is := numerals[r]
		if !is || i > 0 && d != last+1 {
			return 0, 0, false
		}
		if last = d; i == 0 {
			first = d
		}
	}
	return first, last, len(rs) > 1
}

// episodes 按跨度分清双集和整包：一个文件里常见两集连着，三集以上就是一包。
func (s *scanner) episodes(end, a, b int, st style) mark {
	if b-a >= 2 {
		return mark{end: end, kind: mPack, a: a, b: b, ranged: true}
	}
	return mark{end: end, kind: mEp, a: a, b: b, style: st}
}

// total 认“40集全”“1-80集”“四十集”这种：数后面跟着集，前面没有“第”。
func (s *scanner) total(i, a, b, j int, padded bool) (mark, bool) {
	k := s.skip(j)
	if s.at(k) == '季' && b > a && !s.unitWord(k) {
		return mark{end: k + 1, kind: mSeason, a: a, b: b}, true
	}
	if s.at(k) == '季' && s.at(k+1) == '全' && !isCJK(s.at(k+2)) && b > 0 {
		return mark{end: k + 2, kind: mSeason, a: 1, b: b}, true // 三季全
	}
	if s.at(k) == '部' && isCJK(s.at(k+1)) && s.marked(k+1) {
		return mark{end: k + 1, kind: mCollection, sure: true}, true // 8部合集
	}
	if !epUnit(s.at(k)) || s.unitWord(k) {
		return mark{}, false
	}
	k++
	if s.at(k) == '全' && !isCJK(s.at(k+1)) {
		return mark{end: k + 1, kind: mPack, a: min(a, 1), b: b, ranged: a != b}, true
	}
	if b > a {
		return s.episodes(k, a, b, byWord), true
	}
	if padded {
		return mark{end: k, kind: mEp, a: a, b: a, style: byWord}, true // 05集
	}
	if (s.at(i-1) == '(' && s.at(k) == ')') || isCJK(s.at(k)) && s.marked(k) {
		return mark{end: k, kind: mPack, a: 1, b: a}, true // （80集）、20集连续剧
	}
	if isCJK(s.at(k)) {
		return mark{}, false
	}
	return mark{end: k, kind: mCount, a: a}, true
}

// cjk 认中文标记。
func (s *scanner) cjk(i int) (mark, bool) {
	start := !isCJK(s.at(i-1)) || s.last == i
	switch s.f[i] {
	case '全', '共':
		if v, j, ok := s.count(s.skip(i + 1)); ok && v > 0 {
			j = s.skip(j)
			if u := s.at(j); !s.unitWord(j) {
				switch {
				case epUnit(u) || u == '期':
					return mark{end: j + 1, kind: mPack, a: 1, b: v}, true
				case u == '季' && s.f[i] == '全':
					return mark{end: j + 1, kind: mSeason, a: 1, b: v}, true
				case u == '册' || u == '冊' || u == '卷':
					return mark{end: j + 1, tag: tag{class: cBook}}, true
				case u == '部':
					return mark{end: j + 1, kind: mCollection, sure: true}, true
				}
			}
		}
		if u := s.at(i + 1); s.f[i] == '全' && (epUnit(u) && u != '回' || u == '季') && !s.unitWord(i+1) && s.clear(i+2) {
			return mark{end: i + 2, kind: mPack}, true
		}
	case '更', '连', '連', '已':
		if m, ok := s.updating(i); ok {
			return m, true
		}
	}
	if !start {
		// 贴在片名后面的一串：雾港来信未删减版
		if n, m := s.tagRun(i); n >= 3 || n == 2 && m.kind == mDone {
			return m, true
		}
		return mark{}, false
	}
	if v, j, ok := s.count(i); ok && v > 0 {
		if m, ok := s.anniversary(i, j); ok {
			return m, true
		}
		if s.at(j) == '月' {
			if m, ok := s.monthly(j); ok {
				return m, true
			}
		}
		return s.total(i, v, v, j, false)
	}
	if n, m := s.tagRun(i); n > 0 {
		return m, true
	}
	return mark{}, false
}

// anniversary 认“三十周年纪念版”。
func (s *scanner) anniversary(i, j int) (mark, bool) {
	k, ok := s.has(j, "周年")
	if !ok || !s.textBefore(i) || !isCJK(s.at(k)) {
		return mark{}, false
	}
	n, m := s.tagRun(k)
	if n == 0 || m.tag.class != cEdition {
		return mark{}, false
	}
	return mark{end: m.end, tag: tag{class: cEdition}}, true
}

// monthly 认“10月新番”。j 指着“月”。
func (s *scanner) monthly(j int) (mark, bool) {
	k := j + 1
	if s.at(k) == '新' {
		k++
	}
	if s.at(k) != '番' {
		return mark{}, false
	}
	return mark{end: k + 1, kind: mTag, tag: tag{class: cGenre}}, true
}

// tagRun 看从 i 到这串中文结尾是不是全由标记拼成。返回整串的长度和第一个标记。
func (s *scanner) tagRun(i int) (int, mark) {
	var first mark
	j := i
	for isCJK(s.at(j)) {
		if s.f[j] == '第' || s.f[j] == '全' && j > i {
			break // 后面是集数，由它自己去认
		}
		var hit *cjkTag
		list := cjkTags[s.f[j]]
	next:
		for k := range list {
			for n, r := range list[k].w {
				if s.at(j+n) != r {
					continue next
				}
			}
			hit = &list[k]
			break
		}
		if hit == nil {
			return 0, mark{}
		}
		if j == i {
			first = mark{end: i + len(hit.w), kind: hit.kind, tag: hit.tag, sure: !hit.weak}
		}
		j += len(hit.w)
	}
	return j - i, first
}

// updating 认“更新至12集”“更至第5集”“连载至12”“更新12集”。
func (s *scanner) updating(i int) (mark, bool) {
	j := i
	if s.at(j) == '已' {
		j++
	}
	found := false
	for _, w := range [...]string{"更新", "更", "连载", "連載"} {
		if e, ok := s.has(j, w); ok {
			j, found = e, true
			break
		}
	}
	if !found {
		return mark{}, false
	}
	to := s.at(j) == '至' || s.at(j) == '到'
	if to {
		j++
	}
	j = s.skip(j)
	if s.at(j) == '第' {
		j = s.skip(j + 1)
	}
	if e, ok := s.has(j, "ep"); ok {
		j = e
	} else if s.at(j) == 'e' {
		j++
	}
	v, e, ok := s.count(j)
	if !ok {
		return mark{}, false
	}
	k := s.skip(e)
	switch {
	case s.at(k) == '期':
		return mark{end: k + 1, kind: mIssue, a: v, b: v}, true
	case epUnit(s.at(k)):
		return mark{end: k + 1, kind: mPack, a: 1, b: v}, true
	case to && !isText(s.at(e)):
		return mark{end: e, kind: mPack, a: 1, b: v}, true
	}
	return mark{}, false
}

func (s *scanner) sepBefore(i int) bool { p := s.at(i - 1); return !isText(p) || s.last == i }

// date 认 2024.03.08、20240308、240308、2024年3月8日。
func (s *scanner) date(i, v, j, n int) (int, bool) {
	valid := func(y, m, d int) bool {
		return y >= 1950 && y <= s.maxYear && m >= 1 && m <= 12 && d >= 1 && d <= 31
	}
	switch n {
	case 8:
		return j, valid(v/10000, v/100%100, v%100) && !isWord(s.at(j))
	case 6:
		return j, valid(2000+v/10000, v/100%100, v%100) && v/10000 >= 5 && !isText(s.at(j))
	case 4:
		if s.at(j) == '年' {
			m, k, a := s.number(j + 1)
			if a == 0 || a > 2 || s.at(k) != '月' {
				return 0, false
			}
			if d, e, a := s.number(k + 1); a > 0 && a <= 2 && s.at(e) == '日' {
				return e + 1, valid(v, m, d)
			}
			return 0, false
		}
		sep := s.at(j)
		if sep != '.' && sep != '-' && sep != '/' && !isBlank(sep) {
			return 0, false
		}
		m, k, a := s.number(j + 1)
		if a != 2 || s.at(k) != sep {
			return 0, false
		}
		d, e, a := s.number(k + 1)
		return e, a == 2 && valid(v, m, d) && !isWord(s.at(e))
	}
	return 0, false
}

func height(w, h int) int {
	switch {
	case w >= 3800:
		return 2160
	case w >= 2500:
		return 1440
	case w >= 1900:
		return 1080
	case w >= 1200:
		return 720
	}
	return h
}

// digits 认数字开头的标记。
func (s *scanner) digits(i int) (mark, bool) {
	v, j, n := s.number(i)
	sep := s.sepBefore(i)
	if sep {
		if e, ok := s.date(i, v, j, n); ok {
			return mark{end: e, kind: mDate}, true
		}
		if s.yearLike(v, n) {
			if m, ok := s.year(i, v, j); ok {
				return m, true
			}
		}
	}
	next := s.at(j)
	// 1920x1080
	if (next == 'x' || next == '×' || next == '*') && n >= 3 && n <= 4 {
		if h, e, m := s.number(j + 1); m >= 3 && m <= 4 && (!isWord(s.at(e)) || s.at(e) == 'p') {
			if s.at(e) == 'p' {
				e++
			}
			return mark{end: e, tag: tag{class: cVideo, res: height(v, h)}}, true
		}
	}
	if m, ok := s.unit(i, v, j, n); ok {
		return m, true
	}
	if sep && n <= 2 && s.textBefore(i) {
		// 1x02
		if next == 'x' {
			if e, k, m := s.number(j + 1); (m == 2 || m == 3) && !isWord(s.at(k)) {
				return mark{end: k, kind: mSE, s: v, a: e, b: e}, true
			}
		}
		// 1of6
		if e, ok := s.has(s.gap(j), "of"); ok {
			if t, k, m := s.number(s.gap(e)); m > 0 && m <= 2 && t >= v && !isWord(s.at(k)) {
				return mark{end: k, kind: mEp, a: v, b: v, style: byEP}, true
			}
		}
	}
	if m, ok := s.anniversary(i, j); ok {
		return m, true
	}
	// 2nd Season、25th Anniversary Edition
	if e := j + 2; n <= 2 && isWord(next) && !isWord(s.at(e)) && s.wordEnd(j) == e {
		if k, ok := s.has(s.gap(e), "season"); ok && !isWord(s.at(k)) {
			return mark{end: k, kind: mSeason, a: v, b: v}, true
		}
		if k, ok := s.has(s.gap(e), "anniversary"); ok && s.textBefore(i) {
			if k, ok = s.has(s.gap(k), "edition"); ok && !isWord(s.at(k)) {
				return mark{end: k, tag: tag{class: cEdition}}, true
			}
		}
	}
	if m, ok := s.span(i, v, j, n); ok {
		return m, true
	}
	if n <= 4 {
		k := s.skip(j)
		if s.at(k) == '月' {
			if m, ok := s.monthly(k); ok {
				return m, true
			}
		}
		if s.at(k) == '期' && !s.unitWord(k) && !isCJK(s.at(k+1)) && s.textBefore(i) {
			return mark{end: k + 1, kind: mIssue, a: v, b: v}, true
		}
		if m, ok := s.total(i, v, v, j, n > 1 && s.f[i] == '0'); ok && s.textBefore(i) {
			return m, true
		}
	}
	if n <= 8 && s.bracket && s.wordEnd(i)-i == 8 && s.checksum(i) {
		return mark{end: i + 8}, true
	}
	return s.bare(i, v, j, n)
}

func (s *scanner) checksum(i int) bool {
	letters, nums := 0, 0
	for k := i; k < i+8; k++ {
		switch r := s.at(k); {
		case isDigit(r):
			nums++
		case r >= 'a' && r <= 'f':
			letters++
		default:
			return false
		}
	}
	return letters > 0 && nums > 0
}

func (s *scanner) year(i, v, j int) (mark, bool) {
	r := s.at(j)
	k := s.skip(j)
	if c := s.at(k); c == '-' || c == '~' {
		if w, e, m := s.number(s.skip(k + 1)); s.yearLike(w, m) && w > v && !isText(s.at(e)) {
			return mark{end: e, kind: mYears, a: v, b: w}, true
		}
	}
	if s.at(i-1) == '(' && r == ')' {
		return mark{end: j, kind: mYear, a: v, sure: true}, true // (2021) 雾港来信
	}
	if r == '年' || r == '版' {
		// 2021年4月番
		if _, m, n := s.number(j + 1); n > 0 && n <= 2 && s.at(m) == '月' {
			if t, ok := s.monthly(m); ok {
				m = t.end - 1
			}
			return mark{end: m + 1, kind: mYear, a: v, sure: true}, true
		}
		if s.clear(j + 1) {
			return mark{end: j + 1, kind: mYear, a: v, sure: true}, true
		}
		return mark{}, false
	}
	return mark{end: j, kind: mYear, a: v}, s.clear(j)
}

// unit 认数字加单位：1080p、4k、60fps、10bit、5.1、1.4GB。
func (s *scanner) unit(i, v, j, n int) (mark, bool) {
	e := s.wordEnd(j)
	video := func(end, res int, weak bool) (mark, bool) {
		return mark{end: end, tag: tag{class: cVideo, res: res, weak: weak}}, true
	}
	switch s.at(j) {
	case 'p', 'i':
		if n >= 3 && n <= 4 && v >= 360 && (e == j+1 || isDigit(s.at(j+1))) {
			return video(e, v, false) // 1080p60 也算
		}
	case '帧':
		return video(j+1, 0, false)
	case '-', ' ':
		if k, ok := s.has(j+1, "bit"); ok && (v == 8 || v == 10 || v == 12 || v == 24) && !isWord(s.at(k)) {
			return video(k, 0, false)
		}
	case '.':
		if d, k, m := s.number(j + 1); m == 1 && n == 1 && (d == 0 && v <= 2 || d == 1 && v >= 2 && v <= 7) && !isWord(s.at(k)) {
			return mark{end: k, tag: tag{class: cAudio, weak: true}}, true // 5.1 声道
		}
		_, k, m := s.number(j + 1)
		if u := s.at(s.skip(k)); m > 0 && (u == 'g' || u == 'm') && (s.at(s.skip(k)+1) == 'b' && !isWord(s.at(s.skip(k)+2))) {
			return mark{end: s.skip(k) + 2}, true
		}
	}
	if e > j && e-j <= 4 {
		switch string(s.f[j:e]) {
		case "fps", "hz", "bit", "bits":
			return video(e, 0, false)
		case "k":
			if (v == 2 || v == 4 || v == 8) && s.clear(e) {
				return video(e, map[int]int{2: 1440, 4: 2160, 8: 4320}[v], false)
			}
			if v == 4 {
				return video(e, 2160, false)
			}
		case "d":
			if v == 3 {
				return mark{end: e, tag: tag{class: cEdition, weak: true}}, true
			}
		case "gb", "mb", "g":
			if n <= 4 {
				return mark{end: e, tag: tag{weak: true}}, true
			}
		}
	}
	if e == j && (v == 1080 || v == 2160 || v == 720) && s.sepBefore(i) && s.textBefore(i) && s.clear(j) && s.at(j) != '-' {
		return video(e, v, true)
	}
	return mark{}, false
}

// span 认范围：01-12、1-80集、1-3季、[1-12]。
func (s *scanner) span(i, v, j, n int) (mark, bool) {
	k := s.skip(j)
	if !rangeSign(s.at(k)) || n > 4 {
		return mark{}, false
	}
	loose := k > j
	k2 := s.skip(k + 1)
	loose = loose || k2 > k+1
	w, e, m := s.number(k2)
	if t, ok := s.has(e, "tv"); ok && s.bracket && !isWord(s.at(t)) && m > 0 && m <= 4 && w > v {
		return mark{end: t, kind: mPack, a: v, b: w, ranged: true}, true // [01-24TV全集]
	}
	if m == 0 || m > 4 || w <= v || isWord(s.at(e)) {
		return mark{}, false
	}
	if t, ok := s.total(i, v, w, e, false); ok {
		return t, true
	}
	if u := s.at(s.skip(e)); u == '部' {
		return mark{end: s.skip(e) + 1, kind: mCollection, sure: true}, true
	}
	if s.at(k) == '至' || s.at(k) == '到' || s.at(e) == '-' && isDigit(s.at(e+1)) || !s.clear(e) {
		return mark{}, false
	}
	pack := s.episodes(s.endWord(e), v, w, byBracket)
	alone := s.bracket && !s.textBefore(i)
	switch {
	case alone && m >= 2:
		return pack, true
	case !s.sepBefore(i) && w < 10 && !loose:
		return mark{end: e, kind: mCollection}, true // 雾港来信1-3
	case !s.textBefore(i) || loose && (n < 2 || m < 2):
		return mark{}, false
	case n >= 2 && m >= 2 || v <= 1 && w >= 10:
		return pack, true
	case v == 1:
		return mark{end: e, kind: mCollection}, true
	}
	return mark{}, false
}

// bare 认单独的一个数：[05]、季后面的 05、群星渡口05。
func (s *scanner) bare(i, v, j, n int) (mark, bool) {
	half := s.at(j) == '.' && isDigit(s.at(j+1)) && !isWord(s.at(j+2))
	e := s.endWord(j)
	if n > 4 || s.yearLike(v, n) {
		return mark{}, false
	}
	alone := !s.textBefore(i)
	if s.bracket && alone || !s.bracket && alone && s.group && i > 0 {
		k := j
		if half {
			k = j + 2
		}
		k = s.endWord(k)
		if s.at(k) == '(' { // [05(17)]：括号里是总集数
			if _, c, m := s.number(k + 1); m > 0 && s.at(c) == ')' {
				k = c + 1
			}
		}
		if s.skip(k) == s.b || s.tailNoise(k) {
			if half {
				return mark{end: k, kind: mHalf}, true
			}
			return mark{end: k, kind: mEp, a: v, b: v, style: byBracket}, true
		}
	}
	if half || !s.clear(e) || alone && s.last < 0 {
		return mark{}, false
	}
	r := s.at(i - 1)
	if r == '.' && isDigit(s.at(i-2)) && s.last != i-1 || r == '\'' || r == '$' {
		return mark{}, false // v5.02
	}
	if s.season >= 0 && n >= 2 && n <= 3 && s.gap(s.season) == i {
		return mark{end: e, kind: mEp, a: v, b: v, style: byBare}, true
	}
	if n == 2 && s.f[i] == '0' {
		return mark{end: e, kind: mEp, a: v, b: v, style: byBare}, true
	}
	if g := s.gap(e); n >= 2 && n <= 3 && (s.skip(e) == s.b && (isCJK(r) || s.group) || g < s.b && g > e && s.marked(g)) {
		return mark{end: e, kind: mEpMaybe, a: v}, true
	}
	return mark{}, false
}

// tailNoise 报告 k 之后到段尾都不是字。
func (s *scanner) tailNoise(k int) bool {
	for ; k < s.b; k++ {
		if isText(s.f[k]) {
			return false
		}
	}
	return true
}

// latin 认外文词开头的标记。
func (s *scanner) latin(i int) (mark, bool) {
	c := s.f[i]
	if c == 's' && isDigit(s.at(i+1)) {
		if m, ok := s.seasonEp(i); ok {
			return m, true
		}
	}
	if c == 't' && isDigit(s.at(i+1)) { // T01E05：西班牙语
		if m, ok := s.seasonEp(i); ok && m.kind == mSE {
			return m, true
		}
	}
	if c == 'e' {
		if m, ok := s.ep(i); ok {
			return m, true
		}
	}
	e := s.wordEnd(i)
	// 剪掉词尾的数字，另外看：HD1080p、vol3、ova2
	d := i
	for d < e && !isDigit(s.f[d]) {
		d++
	}
	if s.at(e) == '\'' && s.at(e+1) == 's' && !isWord(s.at(e+2)) {
		if string(s.f[i:e]) == "director" {
			if k, ok := s.has(s.gap(e+2), "cut"); ok && !isWord(s.at(k)) {
				return mark{end: k, tag: tag{class: cEdition}}, true
			}
		}
		return mark{}, false
	}
	if e-i > 16 {
		return mark{}, false
	}
	head := string(s.f[i:d])
	if d < e {
		switch head {
		case "hd", "bd", "web", "tv", "uhd", "tc", "ts", "hq", "fhd":
			if v, k, n := s.number(d); n >= 3 && n <= 4 {
				if r := s.at(k); (r == 'p' || r == 'i') && !isWord(s.at(k+1)) {
					return mark{end: k + 1, tag: tag{class: cVideo, res: v}}, true
				}
				if k == e {
					return mark{end: k, tag: tag{class: cVideo}}, true // HD1280：说的是宽，换不成清晰度
				}
			}
		case "ddp", "dd", "aac", "ac", "dts", "flac", "eac", "pcm", "lpcm", "truehd", "ma", "opus":
			if _, k, n := s.number(d); n <= 2 && (k == e || s.at(k) == 'x') {
				k = e
				if s.at(k) == '.' && isDigit(s.at(k+1)) && !isWord(s.at(k+2)) {
					k += 2
				}
				return mark{end: k, tag: tag{class: cAudio}}, true
			}
		case "ova", "oad", "sp", "ncop", "nced":
			if _, k, _ := s.number(d); k == e && s.textBefore(i) {
				return mark{end: e, kind: mSpecial}, true
			}
		case "season":
			if v, k, n := s.number(d); k == e && n <= 2 {
				return mark{end: k, kind: mSeason, a: v, b: v}, true
			}
		case "vol":
			if v, k, n := s.number(d); k == e && n <= 3 {
				return s.volume(v, k), true
			}
		}
	}
	word := string(s.f[i:e])
	switch {
	case word == "tv" && s.at(e) == '版':
		return mark{end: e + 1, tag: tag{class: cGenre}}, true
	case (word == "fin" || word == "end" || word == "batch") && (s.bracket && s.skip(s.a) == i && s.skip(e) == s.b || s.at(i-1) == '(' && s.at(e) == ')'):
		return mark{end: e, kind: mDone}, true
	case seasonWords[word]:
		if m, ok := s.seasonWord(word, e); ok {
			return m, true
		}
	case word == "vol" || word == "volume":
		if v, k, n := s.number(s.gap(e)); n > 0 && n <= 3 && !isWord(s.at(k)) {
			return s.volume(v, k), true
		}
	case word == "episode" || word == "episodes" || word == "folge" || word == "episodio":
		if v, k, n := s.number(s.gap(e)); n > 0 && n <= 4 && !isWord(s.at(k)) {
			return s.epTail(v, k), true
		}
	case (word == "ova" || word == "oad" || word == "sp") && s.textBefore(i):
		return mark{end: e, kind: mSpecial}, true
	case (word == "ova" || word == "oad") && s.bracket:
		return mark{end: e, kind: mSpecial}, true
	}
next:
	for _, p := range phrases[word] {
		k := e
		for _, w := range p.words {
			n, ok := s.has(s.gap(k), w)
			if !ok || isWord(s.at(n)) {
				continue next
			}
			k = n
		}
		if p.kind == mTag {
			if p.tag.class == cEdition && !s.textBefore(i) {
				break
			}
			return mark{end: k, tag: p.tag}, true
		}
		if !s.textBefore(i) && p.kind != mComplete {
			break // “Movie Harbor 2021”“Second Season of Fog”：在最前面是片名
		}
		m := mark{end: k, kind: p.kind, a: p.n, b: p.n, sure: true, stay: p.kind == mCollection}
		if p.kind == mSeason && s.last >= 0 {
			break
		}
		return m, true
	}
	if t, ok := latinTags[word]; ok {
		if s.at(e) == '+' && (word == "hdr10" || word == "hdr" || word == "dd") {
			e++
		}
		if !isCJK(s.at(e)) || s.marked(e) { // HD国语中字：后面跟着的是中文标记
			return mark{end: e, tag: t}, true
		}
		return mark{}, false
	}
	if s.bracket && e-i == 8 && s.checksum(i) {
		return mark{end: e}, true
	}
	return mark{}, false
}

func (s *scanner) volume(v, k int) mark {
	m := mark{end: k, kind: mVolume, a: v, b: v}
	if r := s.at(k); r == '-' || r == '~' {
		if w, e, n := s.number(k + 1); n > 0 && n <= 3 && w > v && !isWord(s.at(e)) {
			m.b, m.end = w, e
		}
	}
	return m
}

var spelled = []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}

func (s *scanner) seasonWord(word string, e int) (mark, bool) {
	v, k, n := s.number(s.gap(e))
	if n == 0 && word == "season" {
		k = s.wordEnd(s.gap(e))
		if i := slices.Index(spelled, string(s.f[s.gap(e):k])); i >= 0 {
			v, n = i+1, 1
		}
	}
	if n == 0 || n > 2 || isWord(s.at(k)) {
		return mark{}, false
	}
	m := mark{end: k, kind: mSeason, a: v, b: v}
	j := s.skip(k)
	if r := s.at(j); r == '-' || r == '~' || r == '&' || r == '+' {
		// “Season 2 - 05”是第 5 集；“Season 1-3”“Season 1 & 3”是几季
		if w, e, c := s.number(s.skip(j + 1)); c > 0 && c <= 2 && w > v && !isWord(s.at(e)) && (r == '&' || r == '+' || j == k && c == n) {
			m.b, m.end = w, e
			return m, true
		}
	}
	if t, ok := s.has(j, "to"); ok && j > k && isBlank(s.at(t)) {
		if w, e, c := s.number(s.skip(t)); c > 0 && c <= 2 && w > v {
			m.b, m.end = w, e
			return m, true
		}
	}
	// Season 1 Episode 2
	j = s.gap(k)
	for _, w := range [...]string{"episode", "ep", "e"} {
		if t, ok := s.has(j, w); ok {
			if ep, e, c := s.number(s.gap(t)); c > 0 && c <= 4 && !isWord(s.at(e)) {
				return mark{end: e, kind: mSE, s: v, a: ep, b: ep}, true
			}
		}
	}
	return m, true
}

// seasonEp 认 S01E02 一类，以及单独的 S01、S01-S04。
func (s *scanner) seasonEp(i int) (mark, bool) {
	v, j, n := s.number(i + 1)
	if n > 2 {
		if e := s.wordEnd(j); s.yearLike(v, n) && s.at(j) == 'e' && s.textBefore(i) {
			if _, k, c := s.number(j + 1); c > 0 && k == e {
				return mark{end: e, kind: mIssue, a: v, b: v}, true // S2021E05：拿年份当季，编号对不准
			}
		}
		return mark{}, false
	}
	// S01E02、S01.E02、S01EP02
	k := j
	if r := s.at(k); isBlank(r) || r == '.' || r == '-' {
		k++
	}
	if s.at(k) == 'e' {
		t := k + 1
		if s.at(t) == 'p' {
			t++
		}
		if t > k+1 && (s.at(t) == '.' || isBlank(s.at(t))) {
			t++
		}
		if ep, e, c := s.number(t); c > 0 && c <= 4 {
			if m, ok := s.epRange(v, ep, e); ok {
				return m, true
			}
		}
	}
	if s.at(j) == 'd' && s.textBefore(i) {
		if _, e, c := s.number(j + 1); c > 0 && !isWord(s.at(e)) {
			return mark{end: e, kind: mSeason, a: v, b: v}, true // S1D1：第一季的第一张盘
		}
	}
	if e, ok := s.has(j, "extras"); ok && !isWord(s.at(e)) {
		return mark{end: e, kind: mSpecial}, true
	}
	if isWord(s.at(j)) {
		return mark{}, false
	}
	if isCJK(s.at(j)) && !s.marked(j) {
		return mark{}, false // S2特工
	}
	if !s.textBefore(i) && !s.bracket && !s.group {
		return mark{}, false
	}
	m := mark{end: j, kind: mSeason, a: v, b: v}
	for {
		k := m.end
		tight := s.at(k)
		for r := s.at(k); isBlank(r) || r == '.' || r == '-' || r == '~' || r == '+' || r == '&' || r == ','; r = s.at(k) {
			k++
		}
		if s.at(k) == 's' {
			w, e, c := s.number(k + 1)
			if c == 0 || c > 2 || w <= m.b || isWord(s.at(e)) {
				break
			}
			m.b, m.end = w, e
			continue
		}
		// S01-04：两边位数一样才是几季；“S2-05”是第 5 集
		if (tight == '-' || tight == '~') && k == m.end+1 {
			if w, e, c := s.number(k); c == n && w > m.b && !isWord(s.at(e)) {
				m.b, m.end = w, e
			}
		}
		break
	}
	return m, true
}

// epRange 读完 S01E02 后面可能跟着的 -E03、E03、-03、-S01E03。
func (s *scanner) epRange(season, ep, e int) (mark, bool) {
	from, to, end := ep, ep, e
	for {
		k := end
		if s.at(k) == 'v' && isDigit(s.at(k+1)) {
			k += 2
			end = k
		}
		tight := s.at(k)
		for r := s.at(k); isBlank(r) || r == '-' || r == '~' || r == '+' || r == '&' || r == '.'; r = s.at(k) {
			k++
		}
		p := k
		if s.at(p) == 's' {
			w, t, c := s.number(p + 1)
			if c == 0 || w != season {
				break
			}
			p = t
		}
		if s.at(p) == 'e' {
			p++
			if s.at(p) == 'p' {
				p++
			}
			w, t, c := s.number(p)
			if c == 0 || c > 4 || w <= to || isWord(s.at(t)) && s.at(t) != 'e' && s.at(t) != 'v' {
				break
			}
			if (tight == '.' || isBlank(tight)) && w != to+1 {
				break // S01E05.S01E07 不是一个范围
			}
			to, end = w, t
			continue
		}
		if p == k && (tight == '-' || tight == '~') && k == end+1 {
			if w, t, c := s.number(k); c > 0 && c <= 3 && w > to && !isWord(s.at(t)) && s.at(t) != '.' || c == 2 && w > to && !isWord(s.at(t)) {
				to, end = w, t
			}
		}
		break
	}
	if r := s.at(end); isWord(r) {
		if r >= 'a' && r <= 'c' && !isWord(s.at(end+1)) {
			return mark{end: end + 1, kind: mHalf}, true // S02E05a：一集分成了几个文件
		}
		return mark{}, false
	}
	return mark{end: end, kind: mSE, s: season, a: from, b: to}, true
}

// ep 认 EP05、E05、EP01-EP12。
func (s *scanner) ep(i int) (mark, bool) {
	j := i + 1
	long := s.at(j) == 'p'
	if long {
		j++
		if s.at(j) == '.' || isBlank(s.at(j)) {
			j++
		}
	}
	v, k, n := s.number(j)
	if n == 0 || n > 4 || !long && n < 2 {
		return mark{}, false
	}
	if isWord(s.at(k)) && !(s.at(k) == 'v' && isDigit(s.at(k+1)) && !isWord(s.at(k+2))) {
		return mark{}, false
	}
	return s.epTail(v, k), true
}

func (s *scanner) epTail(v, k int) mark {
	j := s.skip(k)
	if r := s.at(j); r == '-' || r == '~' || r == '&' || r == '+' {
		t := s.skip(j + 1)
		named := false
		if e, ok := s.has(t, "ep"); ok {
			t, named = e, true
		} else if s.at(t) == 'e' {
			t, named = t+1, true
		}
		if w, e, c := s.number(t); c > 0 && c <= 4 && w > v && !isWord(s.at(e)) && (named || r == '&' || j == k && t == j+1 && c >= 2) {
			return s.episodes(e, v, w, byEP)
		}
	}
	return s.episodes(s.endWord(k), v, v, byEP)
}

// settle 给弱标记找旁证：挨着别的标记，或者自己单独待在一对括号里，才算数。
func (s *scanner) settle(ms []mark) {
	near := func(i, j int) bool {
		for ; i < j; i++ {
			if isText(s.f[i]) {
				return false
			}
		}
		return true
	}
	all := s.bracket && len(ms) > 0 && near(s.a, ms[0].at) && near(ms[len(ms)-1].end, s.b)
	for i := 1; all && i < len(ms); i++ {
		all = near(ms[i-1].end, ms[i].at)
	}
	if all {
		return
	}
	strong := func(m mark) bool { return !m.off && !m.keep() }
	for i := len(ms) - 1; i >= 0; i-- {
		m := &ms[i]
		if m.kind != mTag || !m.tag.weak {
			continue
		}
		m.off = true
		if s.at(m.at-1) == '(' && s.at(m.end) == ')' {
			m.off = false
			continue
		}
		p := s.at(m.at - 1)
		if isCJK(p) && m.tag.class != cVideo {
			continue
		}
		tv := m.end-m.at == 2 && s.f[m.at] == 't' && s.f[m.at+1] == 'v'
		if tv && !s.cjkBefore(m.at) && i+1 < len(ms) && ms[i+1].kind != mPack && ms[i+1].kind != mSpecial {
			continue // Harbor TV S01E05：是片名的最后一个词
		}
		if i+1 < len(ms) && near(m.end, ms[i+1].at) && strong(ms[i+1]) {
			// 挨着年份的多半是片名的最后一个词；版本常写在年份前面，“纸鸢物语 TV 2021”也不是片名
			if ms[i+1].kind != mYear || m.tag.class == cEdition || tv && s.cjkBefore(m.at) {
				m.off = false
			}
		}
	}
	for i := 1; i < len(ms); i++ {
		if m := &ms[i]; m.off && strong(ms[i-1]) && near(ms[i-1].end, m.at) {
			m.off = false
		}
	}
	// 只有一处弱标记，前面是中文、后面什么也没有：雾港来信HD
	if n := len(ms); n > 0 {
		if m := &ms[n-1]; m.off && m.tag.class == cVideo && s.cjkBefore(m.at) && near(m.end, s.b) {
			m.off = false
		}
	}
}

func (s *scanner) cjkBefore(i int) bool {
	for i--; i >= s.a; i-- {
		if isText(s.f[i]) {
			return isCJK(s.f[i])
		}
	}
	return false
}
