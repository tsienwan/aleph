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

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
)

// 一部剧的文件夹里再按季分文件夹：“群星渡口 (2023)/Season 01/群星渡口 S01E02.mkv”。
// 季文件夹里的一集，编号是“Season 01/群星渡口 S01E02.mkv”：只有视频、只有一层、前半截必须是季文件夹的名字，别的带 / 的都不认。
// 没有季文件夹的作品照旧：编号、标题、顺序都和以前一样。
//
// 从文件名里认第几季第几集用的是 internal/names 的规则（和下载时起名字的一样），这里只管排序、标题和“是不是同一集”；
// 认不出来就按名字排，不影响能不能放。

const seasonLists = 4 // 一部作品的季文件夹最多同时列几个

var (
	// versionRe 是同一部片、同一集的另一个版本在名字后面加的清晰度：“雾港来信 (2021) - 2160p”，再撞名时后面还有编号。
	versionRe = regexp.MustCompile(`(?i) - (?:\d{3,4}[pi]|[48]k|uhd)(?: \(\d+\))?$`)
	// releaseRe 认出集数后面跟着的是清晰度、片源、编码这些，不是这一集的名字。
	releaseRe = regexp.MustCompile(`(?i)\d{3,4}[pi]\b|\b[48]k\b|web|blu-?ray|bdrip|hdtv|remux|[xh]\.?26[45]|hevc|aac|10bit`)
)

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
	_, season := names.ReadSeasonFolder(dir)
	return kind == "video" && season && validName(file)
}

// epNo 是第几季第几集。End 是双集文件的后一集，平常和 Ep 一样；Season 是 -1 时名字里没写第几季。
type epNo struct{ Season, Ep, End int }

// episodeEntryName 只认资源名里明确的集号。不能用剧内的宽松规则，把带数字的电影名也当成集数。
func episodeEntryName(name string) bool {
	g := names.Parse(name, nil)
	return g.Kind == names.Series && g.Episode != nil && !g.Pack
}

// episodeOf 从一个文件名里认出第几集；work 是作品的文件夹名，里面的数字不算集数。tail 是集数后面还写着的东西。
func episodeOf(work, file string) (e epNo, tail string, ok bool) {
	title := yearTailRe.ReplaceAllString(work, "")
	base, _ := names.SplitSeason(title)
	season, from, to, tail, ok := names.EpisodeTail(file, title, base)
	e = epNo{-1, from, to}
	if season != nil {
		e.Season = *season
	}
	return e, tail, ok
}

// episodeIn 认出季文件夹里的一集：名字里没写第几季时按文件夹的。
func episodeIn(work string, season int, file string) (e epNo, tail string, ok bool) {
	e, tail, ok = episodeOf(work, file)
	if ok && e.Season < 0 {
		e.Season = season
	}
	return e, tail, ok
}

// episodeTitle 是季文件夹里的一集显示的标题：只留“S01E07”，后面有版本或者这一集的名字时写成“S01E07 · 2160p”。
// 认不出第几集的用文件名。
func episodeTitle(work, id string) string {
	dir, file := splitPart(id)
	stem, _ := splitExt(file)
	n, _ := names.ReadSeasonFolder(dir)
	e, rest, ok := episodeIn(work, n, file)
	if !ok {
		return stem
	}
	s := fmt.Sprintf("S%02dE%02d", e.Season, e.Ep)
	if e.End > e.Ep {
		s += fmt.Sprintf("-E%02d", e.End)
	}
	tail, named := strings.CutPrefix(rest, " - ")
	if tail = strings.TrimSpace(strings.TrimLeft(tail, " ._-·:：")); tail == "" || !named && (releaseRe.MatchString(tail) || strings.ContainsAny(tail, "[].")) {
		return s
	}
	return s + " · " + tail
}

// seasonParts 列出一部剧的各个季文件夹里的集。有一个读不到就整个报错：少了几集的列表会让追更以为后来又“更新”了。
func (a *lb) seasonParts(ctx context.Context, t target, inside []lumibox.Entry) ([]part, error) {
	var dirs []string
	for _, e := range inside {
		if _, ok := names.ReadSeasonFolder(e.Name); ok && e.IsDir {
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
					res[i].list = append(res[i].list, part{ID: id, Title: episodeTitle(t.e.Name, id)})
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
	if _, n := names.SplitSeason(name); n != nil {
		flat = *n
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
		n, in := names.ReadSeasonFolder(dir)
		if !in {
			n = flat
		}
		k.epNo, _, k.known = episodeIn(name, n, file)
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

func videoSetKey(connection, dir, name string) string {
	return "video-set\x00" + connection + "\x00" + dir + "\x00" + name
}

// 复用详情、续看等已列出的分集，避免片库为了画叠层逐个打开网盘目录。
// 同集的多个版本和同名的不同格式只算一次。没列过或缓存过期时按单片显示。
func (a *lb) rememberVideoSet(t target, list []part) {
	cfg := a.o.Store.Lumibox()
	if cfg.Connection == "" || !t.c.Matches(cfg.URL, cfg.Token) || !cfg.Libraries.Has("video", t.dir) {
		return
	}
	key := videoSetKey(cfg.Connection, t.dir, t.e.Name)
	var first string
	for _, p := range list {
		if p.Same {
			continue
		}
		stem, _ := splitExt(p.ID)
		base := versionRe.ReplaceAllString(stem, "")
		if first != "" && base != first {
			a.cache.put(key, true, coverTTL)
			return
		}
		first = base
	}
	a.cache.drop(key)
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
		if n, ok := names.ReadSeasonFolder(e.Name); ok && e.IsDir {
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
