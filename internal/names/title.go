package names

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxTitles = 3

func hasCJK(s string) bool { return strings.ContainsFunc(s, isCJK) }

func hasLatin(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return !isCJK(r) && unicode.IsLetter(r) })
}

// add 收下一个名字：去掉重复的，最多 3 个。
func (g *Guess) add(t string) {
	t = trimTitle(t)
	k := Key(t)
	if k == "" || len(g.Titles) == maxTitles {
		return
	}
	for _, o := range g.Titles {
		if Key(o) == k {
			return
		}
	}
	g.Titles = append(g.Titles, t)
}

// 并列译名里有中文时，优先用它查资料和起文件夹名，原名、音译仍按原顺序备用。
func (g *Guess) preferHan() {
	if len(g.Titles) < 2 || g.Doubt(DoubtTitle) {
		return
	}
	for i, t := range g.Titles {
		if hasCJK(t) && !hasKanaOrHangul(t) {
			copy(g.Titles[1:i+1], g.Titles[:i])
			g.Titles[0] = t
			return
		}
	}
}

// cut 找出一段里的片名：第一处文字到它后面的第一处标记。lead 说明文字前面已经有过标记。
func (r *release) cut(s *seg, yearAt int) (a, b int, lead bool) {
	i, k := s.a, 0
	cuts := func(m mark) bool {
		return !m.keep() && !(m.kind == mYear && m.at != yearAt && !m.sure)
	}
	for ; i < s.b; i++ {
		for k < len(s.marks) && (!cuts(s.marks[k]) || i >= s.marks[k].end) {
			k++
		}
		if k < len(s.marks) && i >= s.marks[k].at {
			m := s.marks[k]
			i = m.end - 1
			if m.kind != mTag || m.tag.class < cMovie || m.tag.class > cGenre {
				lead = true // “电影”“10月新番”这种说明词后面跟着的照样是片名
			}
			continue
		}
		if isText(r.f[i]) {
			break
		}
	}
	if i >= s.b {
		return s.b, s.b, lead
	}
	end := s.b
	if k < len(s.marks) {
		end = s.marks[k].at
	}
	// 片名前面的括号、引号留着，好和后面的配对
	for i > s.a && strings.ContainsRune("(（「『“\"'<", r.o[i-1]) {
		i--
	}
	return i, end, lead
}

// 片名后常用斜杠或方括号分隔演职员信息，不能把这些文字当成中文译名。
func credit(s string) bool {
	if i := strings.IndexAny(s, " :："); i > 0 {
		switch s[:i] {
		case "主演", "导演", "導演", "演员", "演員", "配音":
			return true
		}
	}
	return strings.HasSuffix(s, "主演")
}

// titles 找片名。
func (r *release) titles(g *Guess, year, yearAt int) {
	type piece struct {
		a, b int
		lead bool
	}
	ps := make([]piece, len(r.segs))
	outside, leading, sure := -1, -1, -1
	var inside []int
	for i := range r.segs {
		s := &r.segs[i]
		p := &ps[i]
		p.a, p.b, p.lead = r.cut(s, yearAt)
		if p.a == p.b {
			continue
		}
		if i > 0 && !s.sure && (s.slash > 0 || len(inside) > 0) && credit(r.text(p.a, p.b)) {
			p.a = p.b
			continue
		}
		switch {
		case s.sure:
			if sure < 0 {
				sure = i
			}
		case s.bracket:
			inside = append(inside, i)
		case i > 0 && (r.f[s.a] == '-' || r.f[s.a] == '@') && s.a+1 < s.b && isText(r.f[s.a+1]):
			// [1080p]-GRP：压制组
		case p.lead:
			if leading < 0 {
				leading = i
			}
		case outside < 0:
			outside = i
		}
	}
	text := func(i int) string { return r.text(ps[i].a, ps[i].b) }
	// 括号外的斜杠和竖线已经分段，括号里的斜杠到 aliases 才拆。
	parallel := false
	aliases := func(i int) {
		p := ps[i]
		parallel = parallel || r.segs[i].slash > 0 || slices.Contains(r.f[p.a:p.b], '/')
		r.aliases(g, p.a, p.b, year)
	}
	// 片名后面另起的一段外文名：雾港来信[国语].Fog.Harbor.Letters.2021
	foreign := func(from int) {
		for i := from; i < len(r.segs); i++ {
			if p := ps[i]; !r.segs[i].bracket && p.b > p.a && !p.lead && r.segs[i].slash == 0 {
				if t := text(i); !hasCJK(t) && len(strings.Fields(t)) >= 2 {
					g.add(t)
				}
				return
			}
		}
	}

	if outside >= 0 && len(inside) > 0 && inside[0] < outside && r.bracketFirst(inside[0], outside) {
		outside = -1
	}
	switch {
	case sure >= 0:
		aliases(sure)
		foreign(sure + 1)
	case outside >= 0:
		if len(inside) > 0 && inside[0] == 0 && !r.groupLike(&r.segs[0]) {
			// 【群星渡口】Ferry of Stars S01E01：开头括号里是中文名。“ - 05”是字幕组的写法，括号里的是组名
			if t := text(0); hasCJK(t) && !hasCJK(text(outside)) && !r.dashed() {
				aliases(0)
			}
		}
		first, joined := outside, ""
		for i := outside; i < len(r.segs); i++ {
			s := &r.segs[i]
			if s.bracket || i > first && (s.slash == 0 || ps[i].a == ps[i].b || ps[i].lead) {
				break
			}
			aliases(i)
			if i > first && s.tight && hasCJK(text(i)) == hasCJK(text(i-1)) {
				// 命运/零点：是两个名字，还是名字里本来就有斜杠
				g.doubt(DoubtTitle)
				joined = r.text(ps[i-1].a, ps[i-1].b) + "/" + text(i)
			}
			if r.finished(s, yearAt) {
				break
			}
		}
		g.add(joined)
		r.afterSeason(g, &r.segs[outside], yearAt)
		if len(g.Titles) == 1 && hasCJK(g.Titles[0]) {
			foreign(outside + 1)
		}
	case len(inside) > 0:
		main, rival := r.pickInside(inside, text)
		aliases(main)
		if next := main + 1; slices.Contains(inside, next) {
			if t := text(next); len(g.Titles) == 1 && hasCJK(t) != hasCJK(g.Titles[0]) && (hasCJK(t) || len(strings.Fields(t)) >= 2) {
				g.add(t)
			}
		}
		if rival >= 0 {
			g.doubt(DoubtTitle)
			g.add(text(rival))
		}
	case leading >= 0:
		aliases(leading)
		if len(g.Titles) > 0 && strings.Trim(g.Titles[0], "0123456789") == "" {
			g.doubt(DoubtTitle) // 第二集.2021
		}
	}

	if parallel {
		g.preferHan()
	}
	if yearAt >= 0 && r.years == 1 && len(g.Titles) > 0 && r.f[max(yearAt-1, 0)] != '(' && r.f[max(yearAt-1, 0)] != '[' {
		for i := range ps {
			if ps[i].b == yearAt && ps[i].a < yearAt {
				g.Numbered = g.Titles[0] + " " + strconv.Itoa(year)
			}
		}
	}
	if year == 0 && r.yearQ < 0 && len(g.Titles) > 0 {
		// 雾港1999：数字紧贴着中文，多半是片名的一部分，也有人这样写年份
		t := g.Titles[0]
		if n := len(t) - 4; n > 0 {
			if c, _ := utf8.DecodeLastRuneInString(t[:n]); isCJK(c) {
				if y, err := strconv.Atoi(t[n:]); err == nil && y >= 1900 && y <= r.maxYear {
					g.doubt(DoubtYear)
					g.add(t[:n])
				}
			}
		}
	}
	if year == 0 && !r.series && len(g.Titles) > 0 {
		// 群星渡口12：第 12 集，还是片名带着数字
		r.each(func(s *seg, m *mark) {
			if m.kind == mEpMaybe {
				if a, _, _ := r.cut(s, yearAt); a < m.at {
					g.add(r.text(a, m.at))
					g.doubt(DoubtTitle)
				}
			}
		})
	}
	if r.yearQ >= 0 && year == 0 {
		g.doubt(DoubtYear)
		for i := range ps {
			if ps[i].a < r.yearQ && r.yearQ < ps[i].b {
				g.add(r.text(ps[i].a, r.yearQ))
			}
		}
	}
}

// afterSeason 认“群星渡口.第一季.Ferry.of.Stars.S01”：季后面另起的外文名，再后面又是季或者年份。
// 集数后面的外文是那一集的标题，不算。
func (r *release) afterSeason(g *Guess, s *seg, yearAt int) {
	if len(g.Titles) != 1 || !hasCJK(g.Titles[0]) {
		return
	}
	for i := 0; i+1 < len(s.marks); i++ {
		m, next := s.marks[i], s.marks[i+1]
		if m.kind != mSeason || next.kind != mSeason && next.kind != mSE && next.at != yearAt {
			continue
		}
		if t := r.text(m.end, next.at); !hasCJK(t) && len(strings.Fields(t)) >= 2 {
			g.add(t)
		}
		return
	}
}

// finished 报告这一段里片名已经说完了：后面用斜杠隔开的是清晰度、主演这些。
func (r *release) finished(s *seg, yearAt int) bool {
	for _, m := range s.marks {
		if !m.keep() && (m.kind == mTag || m.at == yearAt || m.kind == mSE || m.kind == mEp || m.kind == mPack) {
			return true
		}
	}
	return false
}

// dashed 报告集数写成“ - 05”。
func (r *release) dashed() bool {
	found := false
	r.each(func(_ *seg, m *mark) { found = found || m.kind == mEp && m.style == byDash })
	return found
}

// [发布者][1080p] 片名：发布者不一定带“字幕组”等字样。中间必须只有规格，
// 而且后面确实另有片名。隔着年份、季集时仍按 [片名][年份] 的写法处理。
func (r *release) taggedGroup(next int) bool {
	first := &r.segs[0]
	if next < 2 || len(first.marks) != 0 {
		return false
	}
	video := false
	for i := 1; i < next; i++ {
		s := &r.segs[i]
		if !s.bracket || !r.meta(s) {
			return false
		}
		for _, m := range s.marks {
			if m.kind != mTag {
				return false
			}
			video = video || m.tag.class == cVideo && !m.tag.weak && !m.tag.soft
		}
	}
	label := r.text(first.a, first.b)
	if !video || hasCJK(label) || !hasLatin(label) {
		return false
	}
	// 有并列译名时即使组名有空格也认。否则要防止把 [片名][1080p] REPACKED 认反。
	s := &r.segs[next]
	if slices.Contains(r.f[s.a:s.b], '/') || next+1 < len(r.segs) && r.segs[next+1].slash > 0 && !r.meta(&r.segs[next+1]) {
		return true
	}
	if len(strings.Fields(label)) != 1 {
		return false
	}
	// [片名][1080p][ABC-Raws][S01E03]：集号也可能跟在发布组后面。
	title := r.text(s.a, s.b)
	words := strings.Fields(title)
	if s.bracket && len(words) == 1 && strings.Contains(title, "-") && r.groupLike(s) {
		return false
	}
	return r.series || hasCJK(title) || len(words) > 1 ||
		slices.ContainsFunc(s.marks, func(m mark) bool { return m.kind == mYear || m.kind == mMovie })
}

// bracketFirst：片名在括号里、括号之间又夹着年份和集数时，后面括号外的字不是片名（[雾港来信][2021]某某主演）。
func (r *release) bracketFirst(in, out int) bool {
	if r.groupLike(&r.segs[in]) || in == 0 && r.taggedGroup(out) {
		return false
	}
	for i := in + 1; i < out; i++ {
		if s := &r.segs[i]; s.bracket && r.meta(s) {
			for _, m := range s.marks {
				if m.kind != mTag || m.tag.class == cVideo {
					return hasCJK(string(r.f[r.segs[in].a:r.segs[in].b])) == hasCJK(string(r.f[r.segs[out].a:r.segs[out].b]))
				}
			}
		}
	}
	return false
}

// pickInside 从几对方括号里挑出片名那一对。前面的常常是字幕组；看不出来时 rival 是另一个可能。
func (r *release) pickInside(in []int, text func(int) string) (main, rival int) {
	if len(in) == 1 {
		return in[0], -1
	}
	a, b := in[0], in[1]
	if a == 0 && r.taggedGroup(b) {
		return b, -1
	}
	for i := a + 1; i < b; i++ {
		for _, m := range r.segs[i].marks {
			if m.tag.class != cGenre && !r.groupLike(&r.segs[a]) {
				return a, -1 // 中间隔着别的标记：[雾港来信][2021][某某主演]
			}
		}
	}
	ta, tb := text(a), text(b)
	switch {
	case r.groupLike(&r.segs[a]) || !hasCJK(ta) && hasCJK(tb):
		return b, -1
	case hasCJK(ta) && hasCJK(tb):
		return b, a
	case !hasCJK(ta) && len(strings.Fields(ta)) == 1:
		return b, -1
	case !hasCJK(ta) && !hasCJK(tb):
		return b, a
	}
	return a, -1
}

// text 把名字的一截变成能看的文字：点和下划线换成空格，小数点、缩写的点留着。
func (r *release) text(a, b int) string {
	for a < b && !isText(r.f[b-1]) && r.f[b-1] != ')' && r.f[b-1] != '!' && r.f[b-1] != '?' && r.f[b-1] != '.' && r.f[b-1] != '+' {
		b--
	}
	spaced := slices.Contains(r.o[a:b], ' ')
	at := func(i int) rune {
		if i < a || i >= b {
			return 0
		}
		return r.f[i]
	}
	single := func(i int) bool { // 单独的一个字母
		c := at(i)
		return c >= 'a' && c <= 'z' && !isWord(at(i-1)) && !isWord(at(i+1))
	}
	var sb strings.Builder
	sb.Grow((b - a) * 3)
	for i := a; i < b; i++ {
		c := r.o[i]
		switch c {
		case 0, '_':
			c = ' '
		case '.':
			prev, next := at(i-1), at(i+1)
			switch {
			case isDigit(prev) && isDigit(next):
			case single(i-1) && (single(i+1) && (at(i-2) == '.' && single(i-3) || at(i+2) == '.' && single(i+3))):
			case spaced && next == ' ' && isWord(prev) && !isDigit(prev):
			default:
				c = ' '
			}
		}
		sb.WriteRune(c)
	}
	return trimTitle(strings.Join(strings.Fields(sb.String()), " "))
}

// trimTitle 去掉两头的分隔符和落单的括号。
func trimTitle(s string) string {
	for {
		t := strings.Trim(s, " -_.~·,，、|:：&=★☆*#@/\\;；–—")
		t = strings.TrimSuffix(t, " +")
		for _, p := range [...][2]string{{"(", ")"}, {"（", "）"}, {"[", "]"}, {"【", "】"}, {"「", "」"}, {"『", "』"}, {"《", "》"}, {"“", "”"}} {
			if o, c := strings.Count(t, p[0]), strings.Count(t, p[1]); o > c {
				t = strings.TrimSuffix(strings.TrimPrefix(t, p[0]), p[0])
			} else if c > o {
				t = strings.TrimPrefix(strings.TrimSuffix(t, p[1]), p[1])
			}
		}
		if t == s {
			return t
		}
		s = t
	}
}

// aliases 把一截文字拆成几个名字：中文名后面跟着外文名的分开，括号里另写了一个名字的也分开。
func (r *release) aliases(g *Guess, a, b, year int) {
	t := r.text(a, b)
	if t == "" {
		return
	}
	// 括号里用斜杠隔开的两个名字
	for i := a + 1; i < b-1; i++ {
		if r.f[i] == '/' && !(isDigit(r.f[i-1]) && isDigit(r.f[i+1])) {
			r.aliases(g, a, i, year)
			if !g.Kind.Book() && credit(r.text(i+1, b)) {
				return
			}
			r.aliases(g, i+1, b, year)
			if hasCJK(r.text(a, i)) == hasCJK(r.text(i+1, b)) && isText(r.f[i-1]) && isText(r.f[i+1]) {
				g.add(t)
				g.doubt(DoubtTitle)
			}
			return
		}
	}
	dotted := !slices.Contains(r.o[a:b], ' ')
	// 雾港来信 又名：雾港书简
	if a, b, ok := strings.Cut(t, "又名"); ok && Key(a) != "" && Key(b) != "" {
		g.add(a)
		g.add(b)
		return
	}
	// 雾港来信（Fog Harbor Letters）
	if i := strings.IndexAny(t, "(（"); i > 0 && (strings.HasSuffix(t, ")") || strings.HasSuffix(t, "）")) {
		_, w := utf8.DecodeRuneInString(t[i:])
		_, e := utf8.DecodeLastRuneInString(t)
		out, in := t[:i], t[i+w:len(t)-e]
		if hasCJK(out) != hasCJK(in) && (hasCJK(in) || hasLatin(in)) {
			g.add(out)
			g.add(in)
			return
		}
	}
	words := strings.Fields(t)
	for i := 1; i < len(words)-1; i++ {
		w := strings.ToLower(strings.Trim(words[i], ":：()（）"))
		if w == "aka" {
			g.add(strings.Join(words[:i], " "))
			g.add(strings.Join(words[i+1:], " "))
			return
		}
	}
	if len(words) > 1 && channels[strings.ToLower(words[0])] {
		had := len(g.Titles)
		r.alias(g, words[1:], dotted)
		if len(g.Titles) == had+1 {
			g.add(t)
		}
		return
	}
	// 某字幕组 纸鸢物语 05
	if w := words[0]; len(words) > 1 && len(g.Titles) == 0 && (strings.HasSuffix(w, "字幕组") || strings.HasSuffix(w, "字幕社") || strings.HasSuffix(w, "字幕組") || strings.HasSuffix(w, "压制组")) {
		words = words[1:]
		t = strings.Join(words, " ")
	}
	// 2021 雾港来信：前面的数是年份，还是片名的一部分
	if len(words) > 1 && year == 0 && len(words[0]) == 4 && len(g.Titles) == 0 {
		if y, err := strconv.Atoi(words[0]); err == nil && y >= 1900 && y <= r.maxYear {
			g.doubt(DoubtYear)
			g.add(t)
			g.add(strings.Join(words[1:], " "))
			return
		}
	}
	// 01. 群星渡口：多半是列表里的序号
	if w := words[0]; len(words) > 1 && len(w) == 2 && w[0] == '0' && isDigit(rune(w[1])) && len(g.Titles) == 0 {
		r.alias(g, words[1:], dotted)
		g.add(t)
		g.doubt(DoubtTitle)
		return
	}
	r.alias(g, words, dotted)
}

func (r *release) alias(g *Guess, words []string, dotted bool) {
	type run struct {
		from, to int // words 的范围
		cjk      bool
		words    int
	}
	var runs []run
	for i, w := range words {
		cjk, latin := hasCJK(w), hasLatin(w)
		n := len(runs)
		if n > 0 && (!cjk && !latin || runs[n-1].cjk == cjk || runs[n-1].words == 0) {
			last := &runs[n-1]
			last.to = i + 1
			if cjk || latin {
				if last.words == 0 {
					last.cjk = cjk
				}
				last.words++
			}
			continue
		}
		nr := run{from: i, to: i + 1, cjk: cjk}
		if cjk || latin {
			nr.words = 1
		}
		runs = append(runs, nr)
	}
	join := func(x run) string { return strings.Join(words[x.from:x.to], " ") }
	whole := strings.Join(words, " ")
	switch {
	case len(runs) == 1:
		r.kana(g, words, whole, dotted, runs[0].cjk)
	case len(runs) > 2:
		g.add(whole) // 命运 Stay Night 归途：分不清是几个名字
		g.doubt(DoubtTitle)
	case runs[0].cjk && runs[1].words >= 2 || !runs[0].cjk && runs[0].words >= 2:
		g.add(join(runs[0]))
		g.add(join(runs[1]))
	case dotted && runs[0].cjk && !tail(words[runs[1].from]):
		// 雾港.Harbor.2021：外文名只有一个词时，和“雾港来信 Zero”长得一样
		g.add(join(runs[0]))
		g.add(join(runs[1]))
		g.add(whole)
		g.doubt(DoubtTitle)
	default:
		g.add(whole)
	}
}

// tail 报告一个外文词多半是片名的后半截，不是另一个名字。
func tail(w string) bool {
	return utf8.RuneCountInString(w) <= 3 && strings.Trim(strings.ToUpper(w), "IVX") == "" || len(w) <= 2 || tailWords[strings.ToLower(w)]
}

func hasKanaOrHangul(s string) bool {
	return strings.ContainsFunc(s, func(c rune) bool { return c >= 0x3041 && c <= 0x30fe || c >= 0xac00 && c <= 0xd7a3 })
}

// kana 分开并排写的中文名和日文名、韩文名：雾港来信.霧の港。
func (r *release) kana(g *Guess, words []string, whole string, dotted, cjk bool) {
	if cjk && len(words) > 1 && !hasKanaOrHangul(words[0]) && find([]rune(words[0]), movieWords) < 0 && utf8.RuneCountInString(words[0]) >= 2 {
		for i := 1; i < len(words); i++ {
			if !hasKanaOrHangul(words[i]) {
				continue
			}
			a, b := strings.Join(words[:i], " "), strings.Join(words[i:], " ")
			if utf8.RuneCountInString(b) < 3 {
				break
			}
			if !dotted {
				g.add(whole)
				g.doubt(DoubtTitle)
			}
			g.add(a)
			g.add(b)
			return
		}
	}
	g.add(whole)
}
