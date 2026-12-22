package server

import (
	"bytes"
	"context"
	"html"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/lumibox"
)

// 详情页的简介从 Lumibox 里的旁注文件读：文件夹里的 description.txt、summary.txt、简介.txt 这类文本，
// 或者刮削软件写的 .nfo（取 <plot>）；单个文件则找同名的 .nfo 或 .txt。都没有就不显示简介。

const (
	maxDesc      = 64 << 10 // 简介文件最大多少字节，再大就不是简介了
	maxDescRunes = 3000     // 简介最多显示多少字
)

// descNames 是放简介的文本文件名（小写），按优先顺序。
var descNames = []string{"description.txt", "summary.txt", "intro.txt", "plot.txt", "简介.txt"}

var plotRe = regexp.MustCompile(`(?s)<plot>(.*?)</plot>`)

// description 找出一项的简介；找不到或读不出来时返回空字符串，不报错。
func (a *lb) description(ctx context.Context, t target) string {
	var dir string
	var names []string
	if t.e.IsDir {
		inside, err := a.list(ctx, t.c, t.full)
		if err != nil {
			return ""
		}
		dir = t.full
		have := map[string]string{}
		nfos := []string{}
		for _, e := range inside {
			if e.IsDir || e.Size > maxDesc {
				continue
			}
			low := strings.ToLower(e.Name)
			have[low] = e.Name
			if strings.HasSuffix(low, ".nfo") {
				nfos = append(nfos, e.Name)
			}
		}
		for _, n := range descNames {
			if real, ok := have[n]; ok {
				names = append(names, real)
			}
		}
		sort.Strings(nfos)
		names = append(names, nfos...)
	} else {
		siblings, err := a.list(ctx, t.c, t.dir)
		if err != nil {
			return ""
		}
		dir = t.dir
		stem, _ := splitExt(t.e.Name)
		for _, e := range siblings {
			s, x := splitExt(e.Name)
			// 小说本身就是 txt，同名的 txt 就是它自己，不能当简介
			if !e.IsDir && e.Name != t.e.Name && e.Size <= maxDesc && s == stem && (x == "nfo" || (x == "txt" && t.kind != "novel")) {
				names = append(names, e.Name)
			}
		}
	}
	for _, n := range names {
		if s := readDesc(ctx, t.c, path.Join(dir, n)); s != "" {
			return s
		}
	}
	return ""
}

// readDesc 读一个简介文件。只认 UTF-8；.nfo 只取 <plot> 里的文字。
func readDesc(ctx context.Context, c *lumibox.Client, file string) string {
	res, err := c.Download(ctx, file, "", "")
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxDesc))
	if err != nil || !utf8.Valid(b) {
		return ""
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	s := string(b)
	if strings.HasSuffix(strings.ToLower(file), ".nfo") {
		m := plotRe.FindStringSubmatch(s)
		if m == nil {
			return ""
		}
		s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(m[1]), "<![CDATA["), "]]>")
		s = html.UnescapeString(s)
	}
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if r := []rune(s); len(r) > maxDescRunes {
		s = string(r[:maxDescRunes]) + "…"
	}
	return s
}
