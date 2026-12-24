package server

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/tsienwan/aleph/internal/names"
)

// 漫画、小说的文件夹里各卷各话的顺序和标题。第几卷第几话由 internal/names 去认，和下载时起名字的规则一样。

// copyRe 是撞名时加在后面的编号：“星港漫游 Vol.01 (2)”。
var copyRe = regexp.MustCompile(` \(\d{1,2}\)$`)

// bookStem 去掉认得的扩展名。文件夹“Ch.007.5”里的点不是扩展名，照原样。
func bookStem(id string) (stem, ext string) {
	if s, x := splitExt(id); comicExt[x] || novelExt[x] {
		return s, x
	}
	return id, ""
}

// workTitle 是文件夹名里的书名：去掉末尾括号里的作者。
func workTitle(folder string) string {
	title, _ := names.SplitAuthor(folder)
	return title
}

// bookTitle 是一卷、一话显示的标题：前面写着书名、后面是第几卷第几话的，只留后面那截（“Vol.12 特装版”）。
func bookTitle(work, id string) string {
	if sib, ok := strings.CutPrefix(id, seriesMark); ok {
		stem, _ := bookStem(sib)
		return seriesTitle(work, stem, true)
	}
	stem, _ := bookStem(id)
	for _, title := range []string{work, workTitle(work)} {
		if !startsWith(stem, title) {
			continue
		}
		if rest := seriesTitle(title, stem, true); rest != stem {
			if _, ok := names.ReadUnit(rest, 0); ok {
				return rest
			}
		}
	}
	return stem
}

// sortBook 给漫画、小说排顺序：认得出的在前，先按卷再按话，只有话的在卷后面；番外这些认不出的跟在最后。
// 只写着数字的（01.cbz）按同一个文件夹里别的文件用的单位算；没有一个写明是卷还是话的，照旧按名字排。
// 同一卷的另一种格式、另一份标成 Same，好打开的格式在前。
func sortBook(kind, work string, list []part) {
	type key struct {
		names.Unit
		known     bool
		name      string // 去掉书名以后剩下的，排顺序用
		stem, ext string
	}
	title := workTitle(work)
	keys := make(map[string]*key, len(list))
	vols, chs := 0, 0
	for _, p := range list {
		k := &key{}
		k.stem, k.ext = bookStem(strings.TrimPrefix(p.ID, seriesMark))
		k.name = strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(p.Title, work), title), " \t_-·:：.,，")
		k.Unit, k.known = names.ReadUnit(k.stem, 0, title)
		switch {
		case k.Vol.OK:
			vols++
		case k.Ch.OK:
			chs++
		}
		keys[p.ID] = k
	}
	if vols+chs > 0 {
		alone := byte('v')
		if chs > vols {
			alone = 'c'
		}
		for _, k := range keys {
			if !k.known {
				k.Unit, k.known = names.ReadUnit(k.stem, alone, title)
			}
		}
	}
	rank := func(k *key) int {
		switch {
		case !k.known:
			return 2
		case !k.Vol.OK:
			return 1
		}
		return 0
	}
	natural := func(a, b string) int {
		switch {
		case a == b:
			return 0
		case naturalLess(a, b):
			return -1
		}
		return 1
	}
	slices.SortStableFunc(list, func(x, y part) int {
		a, b := keys[x.ID], keys[y.ID]
		c := cmp.Compare(rank(a), rank(b))
		if c == 0 && a.known {
			c = cmp.Or(cmp.Compare(a.Vol.From, b.Vol.From), cmp.Compare(a.Vol.To, b.Vol.To), cmp.Compare(a.Ch.From, b.Ch.From), cmp.Compare(a.Ch.To, b.Ch.To))
		}
		return cmp.Or(c, natural(a.name, b.name), cmp.Compare(formatOrder(kind, a.ext), formatOrder(kind, b.ext)), natural(x.ID, y.ID))
	})
	// 同一个名字的几种格式，还有撞名时编了号的另一份
	have := map[string]bool{}
	for _, k := range keys {
		have[k.stem] = true
	}
	first := map[string]bool{}
	for i := range list {
		k := keys[list[i].ID]
		base := copyRe.ReplaceAllString(k.stem, "")
		if !have[base] {
			base = k.stem
		}
		if !first[base] {
			first[base] = true
			continue
		}
		if list[i].Same = true; base == k.stem && k.ext != "" {
			list[i].Title += " · " + strings.ToUpper(k.ext)
		}
	}
}
