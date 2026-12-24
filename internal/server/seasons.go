package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/lumibox"
)

// 一部剧的文件夹里再按季分文件夹：“群星渡口 (2023)/Season 01/群星渡口 S01E02.mkv”。
// 季文件夹里的一集，编号是“Season 01/群星渡口 S01E02.mkv”：只有视频、只有一层、前半截必须是季文件夹的名字，别的带 / 的都不认。
// 没有季文件夹的作品照旧：编号、标题、顺序都和以前一样。
//
// 从文件名里认第几季第几集的 episodeOf 只管排序、标题和“是不是同一集”，认不出来就按名字排，不影响能不能放。
// internal/names 里有更全的一套时可以换成那边的。

const seasonLists = 4 // 一部作品的季文件夹最多同时列几个

const numeral = `[0-9０-９零〇一二两三四五六七八九十百千]+`

var (
	seasonRe   = regexp.MustCompile(`^(?i:season[\s._-]*(\d{1,4})|s(\d{1,4})|第\s*(` + numeral + `)\s*季)$`)
	seasonInRe = regexp.MustCompile(`(?i:season[\s._-]*(\d{1,3})|\bs(\d{1,2})\b|第\s*(` + numeral + `)\s*季)`)

	epSxE    = regexp.MustCompile(`(?i)s(\d{1,3})[\s._-]*ep?(\d{1,4})`)
	epEnd    = regexp.MustCompile(`(?i)^(?:-?ep?(\d{1,4})|-(\d{1,3}))`) // 双集：S01E01-E02、S01E01E02、S01E01-02
	epX      = regexp.MustCompile(`(?i)(\d{1,2})x(\d{2,3})`)
	epCN     = regexp.MustCompile(`第\s*(` + numeral + `)\s*[集话話回]`)
	epE      = regexp.MustCompile(`(?i)ep?(\d{1,4})`)
	epDash   = regexp.MustCompile(` - (\d{1,4})(?:v\d)?`)
	epSquare = regexp.MustCompile(`(?i)\[(\d{1,4})(?:v\d)?(?:\s*end)?\]`)
	epBare   = regexp.MustCompile(`^\d{1,4}$`)

	// versionRe 是同一部片、同一集的另一个版本在名字后面加的清晰度：“雾港来信 (2021) - 2160p”，再撞名时后面还有编号。
	versionRe = regexp.MustCompile(`(?i) - (?:\d{3,4}[pi]|[48]k|uhd)(?: \(\d+\))?$`)
	// releaseRe 认出集数后面跟着的是清晰度、片源、编码这些，不是这一集的名字。
	releaseRe = regexp.MustCompile(`(?i)\d{3,4}[pi]\b|\b[48]k\b|web|blu-?ray|bdrip|hdtv|remux|[xh]\.?26[45]|hevc|aac|10bit`)
)

// number 读阿拉伯、全角和中文数字；读不懂时 ok 是 false。
func number(s string) (n int, ok bool) {
	if s == "" {
		return 0, false
	}
	digit := func(r rune) int {
		switch {
		case r >= '0' && r <= '9':
			return int(r - '0')
		case r >= '０' && r <= '９':
			return int(r - '０')
		case r == '〇' || r == '零':
			return 0
		case r == '两':
			return 2
		}
		if i := slices.Index([]rune("一二三四五六七八九"), r); i >= 0 {
			return i + 1
		}
		return -1
	}
	total, cur, units := 0, 0, false
	for _, r := range s {
		if unit := map[rune]int{'十': 10, '百': 100, '千': 1000}[r]; unit > 0 {
			total, cur, units = total+max(cur, 1)*unit, 0, true
			continue
		}
		d := digit(r)
		if d < 0 {
			return 0, false
		}
		if units {
			cur = d
		} else {
			cur = cur*10 + d
		}
		if cur > 9999 {
			return 0, false
		}
	}
	return total + cur, true
}

// filled 是几个里第一个不空的（正则的几种写法只会中一种）。
func filled(m []string) string {
	for _, s := range m {
		if s != "" {
			return s
		}
	}
	return ""
}

// seasonDir 认出季文件夹：Season 1、Season 01、S01、第一季、Specials（第 0 季）。整个名字都得是，“第二季 花絮”不算。
func seasonDir(name string) (n int, ok bool) {
	if strings.EqualFold(name, "Specials") {
		return 0, true
	}
	m := seasonRe.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	return number(filled(m[1:]))
}

// splitPart 把编号拆成季文件夹和文件名；不在季文件夹里的 dir 是空的。
func splitPart(id string) (dir, file string) {
	if d, f, ok := strings.Cut(id, "/"); ok {
		return d, f
	}
	return "", id
}

// validPart 检查页面交来的一集的编号：是一个名字；视频还可以是“季文件夹/文件名”，只能有这一层。
func validPart(kind, id string) bool {
	dir, file := splitPart(id)
	if dir == "" {
		return id == "" || validName(id)
	}
	_, season := seasonDir(dir)
	return kind == "video" && season && validName(file)
}

// epNo 是第几季第几集。End 是双集文件的后一集，平常和 Ep 一样；Season 是 -1 时名字里没写第几季。
type epNo struct{ Season, Ep, End int }

// episodeOf 从去掉扩展名的文件名里认出第几集，to 是这个标记在名字里到哪里结束。
func episodeOf(stem string) (e epNo, to int, ok bool) {
	stem = versionRe.ReplaceAllString(stem, "")
	letter := func(r rune) bool { return r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) }
	// clear 看标记两边是不是断开的：左边不能贴着字母数字（1920x1080、Movie2），右边也不能（720p），也不能是小数（07.5）
	clear := func(from, to int) bool {
		before, _ := utf8.DecodeLastRuneInString(stem[:from])
		after, n := utf8.DecodeRuneInString(stem[to:])
		if from > 0 && letter(before) || to < len(stem) && letter(after) {
			return false
		}
		rest := stem[min(to+n, len(stem)):]
		return after != '.' || digits(rest) != 1
	}
	// only 只认找得到一处的：好几处时说不准是哪一处
	last := -1
	only := func(re *regexp.Regexp) []int {
		var hit []int
		for _, m := range re.FindAllStringSubmatchIndex(stem, -1) {
			if end := epEnd.FindStringSubmatch(stem[m[1]:]); re == epSxE && end != nil && clear(m[0], m[1]+len(end[0])) {
				last, _ = number(filled(end[1:]))
				m[1] += len(end[0])
			} else if !clear(m[0], m[1]) {
				continue
			}
			if hit != nil {
				return nil
			}
			hit = m
		}
		return hit
	}
	num := func(m []int, i int) int {
		n, _ := number(stem[m[2*i]:m[2*i+1]])
		return n
	}
	year := func(n int) bool { return n >= 1900 && n <= 2100 }

	if m := only(epSxE); m != nil {
		return epNo{num(m, 1), num(m, 2), max(num(m, 2), last)}, m[1], true
	}
	if m := only(epX); m != nil {
		return epNo{num(m, 1), num(m, 2), num(m, 2)}, m[1], true
	}
	season := -1
	if m := seasonInRe.FindStringSubmatch(stem); m != nil {
		season, _ = number(filled(m[1:]))
	}
	for _, re := range []*regexp.Regexp{epCN, epE, epDash, epSquare, epBare} {
		m := only(re)
		if m == nil {
			continue
		}
		at := m[1]
		if re == epBare {
			at, m = len(stem), []int{0, len(stem), 0, len(stem)}
		} else if (re == epDash || re == epSquare) && year(num(m, 1)) {
			continue
		}
		return epNo{season, num(m, 1), num(m, 1)}, at, true
	}
	return epNo{}, 0, false
}

// episodeIn 认出季文件夹里的一集：名字里没写第几季时按文件夹的。
func episodeIn(season int, stem string) (e epNo, to int, ok bool) {
	e, to, ok = episodeOf(stem)
	if ok && e.Season < 0 {
		e.Season = season
	}
	return e, to, ok
}

// episodeTitle 是季文件夹里的一集显示的标题：只留“S01E07”，后面有版本或者这一集的名字时写成“S01E07 · 2160p”。
// 认不出第几集的用文件名。
func episodeTitle(id string) string {
	dir, file := splitPart(id)
	stem, _ := splitExt(file)
	n, _ := seasonDir(dir)
	e, to, ok := episodeIn(n, stem)
	if !ok {
		return stem
	}
	s := fmt.Sprintf("S%02dE%02d", e.Season, e.Ep)
	if e.End > e.Ep {
		s += fmt.Sprintf("-E%02d", e.End)
	}
	tail, named := strings.CutPrefix(stem[to:], " - ")
	if tail = strings.TrimSpace(strings.TrimLeft(tail, " ._-·:：")); tail == "" || !named && (releaseRe.MatchString(tail) || strings.ContainsAny(tail, "[].")) {
		return s
	}
	return s + " · " + tail
}

// seasonParts 列出一部剧的各个季文件夹里的集。有一个读不到就整个报错：少了几集的列表会让追更以为后来又“更新”了。
func (a *lb) seasonParts(ctx context.Context, t target, inside []lumibox.Entry) ([]part, error) {
	var dirs []string
	for _, e := range inside {
		if _, ok := seasonDir(e.Name); ok && e.IsDir {
			dirs = append(dirs, e.Name)
		}
	}
	type result struct {
		list []part
		err  error
	}
	res := make([]result, len(dirs))
	slots, done := make(chan struct{}, seasonLists), make(chan struct{}, len(dirs))
	for i, d := range dirs {
		go func() {
			slots <- struct{}{}
			defer func() { <-slots; done <- struct{}{} }()
			entries, err := a.list(ctx, t.c, path.Join(t.full, d))
			res[i].err = err
			for _, e := range entries {
				if playable(e) {
					id := d + "/" + e.Name
					res[i].list = append(res[i].list, part{ID: id, Title: episodeTitle(id)})
				}
			}
		}()
	}
	for range dirs {
		<-done
	}
	var out []part
	for _, r := range res {
		if r.err != nil {
			return nil, r.err
		}
		out = append(out, r.list...)
	}
	return out, nil
}

// playable 报告目录里的一项是不是视频的一集。
func playable(e lumibox.Entry) bool {
	_, ext := splitExt(e.Name)
	return !e.IsDir && videoExt[ext] && !strings.HasPrefix(e.Name, ".") && !strings.HasPrefix(e.Name, seriesMark)
}

// sortEpisodes 给有季文件夹的剧排顺序：认得出的按第几季第几集，第 0 季（特别篇）在后面；认不出的跟在最后，还是原来的顺序。
// 没放进季文件夹的旧文件，名字里没写第几季时按作品名字里的那一季，都没写就当第 1 季。
func sortEpisodes(name string, list []part) {
	flat := 1
	if m := seasonInRe.FindStringSubmatch(name); m != nil {
		flat, _ = number(filled(m[1:]))
	}
	type key struct {
		epNo
		known   bool
		version bool
		stem    string
	}
	keys := make(map[string]key, len(list))
	for _, p := range list {
		dir, file := splitPart(strings.TrimPrefix(p.ID, seriesMark))
		k := key{}
		k.stem, _ = splitExt(file)
		n, in := seasonDir(dir)
		if !in {
			n = flat
		}
		k.epNo, _, k.known = episodeIn(n, k.stem)
		k.version = versionRe.MatchString(k.stem)
		if k.Season == 0 {
			k.Season = 1 << 20
		}
		keys[p.ID] = k
	}
	truth := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(list, func(x, y part) int {
		a, b := keys[x.ID], keys[y.ID]
		if !a.known || !b.known {
			return truth(b.known) - truth(a.known)
		}
		if c := cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.Ep, b.Ep), cmp.Compare(a.End, b.End), truth(a.version)-truth(b.version)); c != 0 || a.stem == b.stem {
			return c
		}
		if naturalLess(a.stem, b.stem) {
			return -1
		}
		return 1
	})
	for i := 1; i < len(list); i++ {
		a, b := keys[list[i-1].ID], keys[list[i].ID]
		list[i].Same = a.known && b.known && a.epNo == b.epNo
	}
}

// markVersions 标出同一部片、同一集的另一个版本：“雾港来信 (2021) - 2160p.mp4”和前面的“雾港来信 (2021).mkv”。
// 去掉清晰度以后名字一样、而且至少有一个写了清晰度的才算。
func markVersions(list []part) {
	base := func(p part) (string, bool) {
		_, file := splitPart(p.ID)
		stem, _ := splitExt(file)
		cut := versionRe.ReplaceAllString(stem, "")
		return cut, cut != stem
	}
	for i := 1; i < len(list); i++ {
		a, va := base(list[i-1])
		b, vb := base(list[i])
		if list[i].Same = list[i].Same || a == b && (va || vb); list[i].Same && list[i].Title == list[i-1].Title {
			_, file := splitPart(list[i].ID) // 标题分不出是哪个版本时写文件名
			list[i].Title, _ = splitExt(file)
		}
	}
}

// resolveVideo 找出视频的一集在 Lumibox 里的路径。放的时候每取一段都要来一次，所以只列这一集所在的那个目录，不把每一季都列一遍；
// 仍然只认刚列出来的文件。
func (a *lb) resolveVideo(ctx context.Context, t target, id string) (string, error) {
	if id == "" || !t.e.IsDir || !validPart("video", id) {
		return "", errNotFound
	}
	dir, file := splitPart(id)
	at := path.Join(t.full, dir)
	entries, err := a.list(ctx, t.c, at)
	var le *lumibox.Error
	if dir != "" && errors.As(err, &le) && le.Status == http.StatusNotFound {
		return "", errNotFound // 没有这个季文件夹
	}
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.Name == file && playable(e) {
			return path.Join(at, file), nil
		}
	}
	return "", errNotFound
}

// firstEpisodes 在最外层没有视频时，给出第一个有视频的季文件夹和里面的东西（特别篇排最后），截封面用。
func (a *lb) firstEpisodes(ctx context.Context, c *lumibox.Client, full string, inside []lumibox.Entry) (string, []lumibox.Entry, error) {
	type season struct {
		n    int
		name string
	}
	var list []season
	for _, e := range inside {
		if n, ok := seasonDir(e.Name); ok && e.IsDir {
			if n == 0 {
				n = 1 << 20
			}
			list = append(list, season{n, e.Name})
		}
	}
	slices.SortStableFunc(list, func(x, y season) int { return cmp.Compare(x.n, y.n) })
	for _, s := range list {
		entries, err := a.list(ctx, c, path.Join(full, s.name))
		if err != nil {
			return "", nil, err
		}
		if slices.ContainsFunc(entries, playable) {
			return s.name, entries, nil
		}
	}
	return "", nil, nil
}
