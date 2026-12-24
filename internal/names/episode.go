package names

import "strings"

// extras 是花絮、预告这类：里面的数字不是第几集。
var extras = words("ncop", "nced", "creditless", "pv", "cm", "menu", "menus", "trailer", "teaser", "sample", "preview", "logo", "bonus", "making",
	"花絮", "预告", "預告", "特辑", "特輯", "彩蛋", "片头", "片尾", "主题曲", "插曲", "幕后", "采访", "访谈", "先导")

// Episode 从一个文件自己的名字认出是第几季第几集，titles 是已经知道的片名（可以不给）。
//
// 比认资源名宽松：已经知道它是一部剧里的一个文件，“05.mkv”“群星渡口12.mp4”就是第几集。
// 认不出、说不准、花絮、按日期的都返回 false。season 是 nil 说明名字里没写；双集时 to 大于 from。
func Episode(file string, titles ...string) (season *int, from, to int, ok bool) {
	return episode(file, titles, thisYear()+1)
}

// EpisodeTail 和 Episode 一样，再给出集数后面还写着什么（不带扩展名）：“S01E07 - 2160p.mkv”是“ - 2160p”。
func EpisodeTail(file string, titles ...string) (season *int, from, to int, tail string, ok bool) {
	r := release{}
	season, from, to, ok = r.episodeIn(file, titles, thisYear()+1)
	if ok {
		tail = strings.ReplaceAll(string(r.o[r.after:]), "\x00", "")
	}
	return season, from, to, tail, ok
}

func episode(file string, titles []string, maxYear int) (season *int, from, to int, ok bool) {
	return new(release{}).episodeIn(file, titles, maxYear)
}

func (r *release) episodeIn(file string, titles []string, maxYear int) (season *int, from, to int, ok bool) {
	r.line = newLine(r.cutExt(strings.TrimSpace(file)), maxYear)
	for _, t := range titles {
		if r.mask(t) {
			break
		}
	}
	r.split(r.ads())
	r.resolve()
	if r.pack && r.season < 0 || r.loose || r.seasonQ || r.seasonTo > r.season || r.extra() {
		return nil, 0, 0, false
	}
	if r.season >= 0 {
		season = &r.season
	}
	if r.episode >= 0 && !r.pack {
		r.each(func(_ *seg, m *mark) {
			if r.after == 0 && (m.kind == mSE || m.kind == mEp) && m.b == r.episodeTo {
				r.after = m.end
			}
		})
		return season, r.episode, r.episodeTo, true
	}
	if r.episode >= 0 || r.episodeQ && !r.counted() {
		return nil, 0, 0, false
	}
	if n, one := r.lone(); one {
		return season, n, n, true
	}
	return nil, 0, 0, false
}

// mask 把已知的片名换成一个占位的字，免得片名里的数字当成集数。片名之间的分隔符不同也算。
func (r *release) mask(title string) bool {
	var want []rune
	for _, c := range title {
		if c = fold(c); isText(c) {
			want = append(want, c)
		}
	}
	if len(want) == 0 {
		return false
	}
	f := r.f
next:
	for i := range f {
		if f[i] != want[0] || i > 0 && isWord(f[i]) && isWord(f[i-1]) {
			continue
		}
		j := i
		for _, w := range want {
			for j < len(f) && !isText(f[j]) && j > i {
				j++
			}
			if j >= len(f) || f[j] != w {
				continue next
			}
			j++
		}
		if j < len(f) && isWord(f[j]) && isWord(f[j-1]) {
			continue
		}
		rest := false
		for k, c := range f {
			rest = rest || (k < i || k >= j) && isText(c)
		}
		if !rest {
			return false // 整个名字就是片名：“86”这部剧里的 86.mkv 是第 86 集
		}
		for k := i; k < j; k++ {
			f[k] = '名'
		}
		return true
	}
	return false
}

// extra 报告名字里有花絮、预告这类词。
func (r *release) extra() bool {
	for i := range r.f {
		for _, w := range extras {
			if r.f[i] != w[0] || len(r.f)-i < len(w) || string(r.f[i:i+len(w)]) != string(w) {
				continue
			}
			if isCJK(w[0]) {
				return true
			}
			end := i + len(w)
			for end < len(r.f) && isDigit(r.f[end]) {
				end++ // PV01
			}
			if (i == 0 || !isWord(r.f[i-1])) && (end == len(r.f) || !isWord(r.f[end])) {
				return true
			}
		}
	}
	return false
}

// counted 报告说不准是因为写成了“12集”：在文件名上它就是第 12 集。
func (r *release) counted() bool {
	n := 0
	r.each(func(_ *seg, m *mark) {
		if m.kind == mCount || m.kind == mEpMaybe {
			n++
		}
	})
	return n == 1
}

// lone 找去掉标记以后剩下的唯一一处一到三位的数字。
func (r *release) lone() (n int, ok bool) {
	count := 0
	take := func(v, end int) { n, r.after = v, end; count++ }
	for i := range r.segs {
		s := &r.segs[i]
		k := 0
		for p := s.a; p < s.b; {
			for k < len(s.marks) && (s.marks[k].end <= p || s.marks[k].off || s.marks[k].stay) {
				k++
			}
			if k < len(s.marks) && p >= s.marks[k].at {
				if m := s.marks[k]; m.kind == mCount || m.kind == mEpMaybe {
					take(m.a, m.end)
				}
				p = s.marks[k].end
				continue
			}
			if !isDigit(r.f[p]) {
				p++
				continue
			}
			e, v := p, 0
			for e < s.b && isDigit(r.f[e]) {
				if e-p < 4 {
					v = v*10 + int(r.f[e]-'0')
				}
				e++
			}
			end := e
			if e+1 < s.b && r.f[e] == 'v' && isDigit(r.f[e+1]) {
				end = e + 2 // 05v2
			}
			word := p > s.a && isWord(r.f[p-1]) || end < s.b && isWord(r.f[end])
			point := e+1 < s.b && r.f[e] == '.' && isDigit(r.f[e+1]) && e+2 == s.b || p > s.a+1 && r.f[p-1] == '.' && isDigit(r.f[p-2]) && !r.marked(s, p-2)
			switch {
			case word: // 外文词里的数字
			case e-p > 3 || point:
				return 0, false
			default:
				take(v, end)
			}
			p = max(end, e)
		}
	}
	return n, count == 1
}

func (r *release) marked(s *seg, i int) bool {
	for _, m := range s.marks {
		if !m.off && i >= m.at && i < m.end {
			return true
		}
	}
	return false
}
