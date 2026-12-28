package server

import (
	"context"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 同一部作品被拆开放的两种情况，在媒体库里合成一项：
//
//  1. 同名不同格式：“西遊記.epub”和“西遊記.txt”、“电影.mp4”和“电影.mkv”。留一个最合适的格式当这一项，
//     别的记在 alts 里，详情页上可以换着打开。
//  2. 系列分开放：库里有“Pepper&Carrot”文件夹，旁边又有“Pepper&Carrot 第07话 The Wish”这样以它的名字开头、
//     后面跟着集数的文件夹或文件。后者并进前者，当作它的一集（一话）；这一部分的编号是 seriesMark 加上那个名字。
//
// 并进去的名字照样能直接打开（旧的进度、书签、链接都还在），只是不在媒体库里单独列出来。

// seriesMark 开头的部分编号指的是和系列文件夹并排放着的一项，而不是文件夹里面的。
const seriesMark = store.SeriesMark

// episodeMark 认出名字后半截是“第几集”：第07话、第 3 卷、EP02、Vol.4、#5、S01E02 这样。
// 只有数字（“冰雪奇缘 2”）不算，那多半是续集，是另一部作品。
var episodeMark = regexp.MustCompile(`^[\s_\-·:：.,，]*(第\s*[0-9０-９零〇一二两三四五六七八九十百千]+\s*[话話集卷回章部篇期季]|(?i:s\d+\s*e\d+|ep|episode|vol|volume|ch|chapter|part|#)\.?\s*\d+)`)

// otherWork 认出名字后半截是“第几部、第几季”：里面的话又从头数起，是另一部。
var otherWork = regexp.MustCompile(`^[\s_\-·:：.,，]*第\s*[0-9０-９零〇一二两三四五六七八九十百千]+\s*[部篇期季]`)

// formatRank 越小越优先：浏览器能直接打开的、信息更全的排前面。
var formatRank = map[string]map[string]int{
	"video": {"mp4": 0, "m4v": 1, "webm": 2, "mov": 3, "mkv": 4},
	"novel": {"epub": 0, "md": 1, "txt": 2, "pdf": 3, "azw3": 4, "mobi": 5},
	"comic": {"cbz": 0, "zip": 1, "pdf": 2, "azw3": 3, "mobi": 4},
}

func formatOrder(kind, ext string) int {
	if r, ok := formatRank[kind][ext]; ok {
		return r
	}
	return 9
}

// grouping 是一个库目录里的合并结果。
type grouping struct {
	alts   map[string][]string // 留下的那一项 → 同名的其他格式（按优先顺序）
	hidden map[string]bool     // 并进别处、不在媒体库里单独列出的名字
	series map[string]string   // 并进系列的名字 → 系列文件夹的名字
}

// groupEntries 算出一个库目录里哪些该合并。entries 是这个库目录的列表。
func groupEntries(kind string, entries []lumibox.Entry) grouping {
	exts := kindExts[kind]
	g := grouping{alts: map[string][]string{}, hidden: map[string]bool{}, series: map[string]string{}}
	var folders []string
	for _, e := range entries {
		if e.IsDir && !strings.HasPrefix(e.Name, ".") {
			folders = append(folders, e.Name)
		}
	}
	// 系列：以某个文件夹的名字开头、后面是集数的，并进那个文件夹；有好几个能并的，并进名字最长的那个
	for _, e := range entries {
		if strings.HasPrefix(e.Name, ".") {
			continue
		}
		name := e.Name
		if e.IsDir && kind != "comic" {
			continue // 视频、小说的一集只能是一个文件；“第二季”这样的文件夹另算一部。漫画的见下面
		}
		if !e.IsDir {
			stem, ext := splitExt(name)
			if !exts[ext] {
				continue
			}
			name = stem
		}
		best := ""
		for _, f := range folders {
			if f != e.Name && len(f) > len(best) && len(name) > len(f) && strings.HasPrefix(name, f) && episodeMark.MatchString(name[len(f):]) && !(e.IsDir && otherWork.MatchString(name[len(f):])) {
				best = f
			}
		}
		if best != "" {
			g.series[e.Name] = best
			g.hidden[e.Name] = true
		}
	}
	// 同名不同格式：留优先的那个
	byStem := map[string][]lumibox.Entry{}
	var stems []string
	for _, e := range entries {
		if e.IsDir || g.hidden[e.Name] || strings.HasPrefix(e.Name, ".") {
			continue
		}
		stem, ext := splitExt(e.Name)
		if !exts[ext] {
			continue
		}
		if byStem[stem] == nil {
			stems = append(stems, stem)
		}
		byStem[stem] = append(byStem[stem], e)
	}
	for _, stem := range stems {
		list := byStem[stem]
		if len(list) < 2 {
			continue
		}
		sort.SliceStable(list, func(i, j int) bool {
			_, a := splitExt(list[i].Name)
			_, b := splitExt(list[j].Name)
			if oa, ob := formatOrder(kind, a), formatOrder(kind, b); oa != ob {
				return oa < ob
			}
			return list[i].Name < list[j].Name
		})
		for _, e := range list[1:] {
			g.hidden[e.Name] = true
			g.alts[list[0].Name] = append(g.alts[list[0].Name], e.Name)
		}
	}
	return g
}

// owner 是一个名字在媒体库里归到哪一项（没合并的就是它自己）；part 是“继续看”上写看到哪里用的部分编号。
func (g grouping) owner(name, part string) (string, string) {
	if s := g.series[name]; s != "" {
		return s, seriesMark + name
	}
	for main, alts := range g.alts {
		if slices.Contains(alts, name) {
			return main, part
		}
	}
	return name, part
}

// groupOf 读一个库目录（有缓存）算出合并结果；读不到时什么也不合并。
func (a *lb) groupOf(ctx context.Context, c *lumibox.Client, kind, dir string) grouping {
	entries, err := a.list(ctx, c, dir)
	if err != nil {
		return grouping{}
	}
	return groupEntries(kind, entries)
}

// altFormats 列出和 t 同名、格式不同的文件（按优先顺序），详情页用来换格式打开。读不到目录时是空的。
func (a *lb) altFormats(ctx context.Context, t target) []string {
	out := []string{}
	if t.e.IsDir {
		return out
	}
	stem, _ := splitExt(t.e.Name)
	entries, err := a.list(ctx, t.c, t.dir)
	if err != nil {
		return out
	}
	exts := kindExts[t.kind]
	for _, e := range entries {
		s, ext := splitExt(e.Name)
		if !e.IsDir && e.Name != t.e.Name && s == stem && exts[ext] {
			out = append(out, e.Name)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		_, a := splitExt(out[i])
		_, b := splitExt(out[j])
		return formatOrder(t.kind, a) < formatOrder(t.kind, b)
	})
	return out
}

// seriesTitle 是并进系列的一项去掉系列名之后剩下的部分，比如“第07话 The Wish”。
func seriesTitle(series, name string, isDir bool) string {
	if !isDir {
		name, _ = splitExt(name)
	}
	rest := strings.TrimLeft(strings.TrimPrefix(name, series), " \t_-·:：.,，")
	if rest == "" {
		return name
	}
	return rest
}

// seriesParts 列出并进系列文件夹 t 的那几项，当作它的部分。
func seriesParts(t target, entries []lumibox.Entry) []part {
	g := groupEntries(t.kind, entries)
	out := []part{}
	for _, e := range entries {
		if g.series[e.Name] == t.e.Name {
			out = append(out, part{ID: seriesMark + e.Name, Title: seriesTitle(t.e.Name, e.Name, e.IsDir)})
		}
	}
	return out
}
