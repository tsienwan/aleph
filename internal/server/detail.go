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

// 没选过资料时，详情页的简介从 Lumibox 里的旁注文件读：文件夹里的 description.txt、summary.txt、简介.txt 这类文本，
// 或者标准的资料文件：.nfo（取 <plot>）、小说的 metadata.opf、漫画的 ComicInfo.xml，Aleph 自己写的也是这几种（见 metafiles.go）；
// 单个文件则找同名的 .nfo 或 .txt。都没有就不显示简介。

const (
	maxDesc      = 64 << 10 // 简介文件最大多少字节，再大就不是简介了
	maxDescRunes = 3000     // 简介最多显示多少字
)

// descNames 是放简介的文本文件名（小写），按优先顺序。
var descNames = []string{"description.txt", "summary.txt", "intro.txt", "plot.txt", "简介.txt"}

// descTags 是各种资料文件里写简介的地方，按扩展名。
var descTags = map[string]*regexp.Regexp{
	"nfo": regexp.MustCompile(`(?s)<plot>(.*?)</plot>`),
	"opf": regexp.MustCompile(`(?s)<dc:description(?:\s[^>]*)?>(.*?)</dc:description>`),
	"xml": regexp.MustCompile(`(?s)<Summary>(.*?)</Summary>`),
}

// 有些旧分集资料只写了数字文件名，要看内容才能和整剧简介分开。
var episodeNFORe = regexp.MustCompile(`(?i)<episodedetails\b`)

// Calibre 写的简介常是一段 HTML：换行的标签换成换行，别的去掉，当纯文本显示。
var (
	htmlBreakRe = regexp.MustCompile(`(?i)<br\s*/?>|</(?:p|div|li|h[1-6]|blockquote)>`)
	htmlTagRe   = regexp.MustCompile(`(?i)</?(?:p|div|span|br|b|i|u|em|strong|a|ul|ol|li|h[1-6]|blockquote|font|small|sup|sub|hr)(?:\s[^>]*)?/?>`)
	manyLinesRe = regexp.MustCompile(`\n{3,}`)
)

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
				if t.kind == "video" && (low == "tvshow.nfo" || low == "season.nfo") {
					continue
				}
				nfos = append(nfos, e.Name)
			}
		}
		for _, n := range descNames {
			if real, ok := have[n]; ok {
				names = append(names, real)
			}
		}
		// 旧的分集资料可能比 tvshow.nfo 排得靠前，不能当成整部剧的简介。
		if t.kind == "video" {
			for _, n := range []string{"tvshow.nfo", "season.nfo"} {
				if real := have[n]; real != "" {
					names = append(names, real)
				}
			}
		}
		sort.Strings(nfos)
		names = append(names, nfos...)
		for _, n := range []string{"metadata.opf", "comicinfo.xml"} {
			if real, ok := have[n]; ok {
				names = append(names, real)
			}
		}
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
		if t.kind == "video" {
			if stem, ext := splitExt(n); ext == "nfo" && episodeEntryName(stem) {
				continue
			}
		}
		if s := readDesc(ctx, t.c, path.Join(dir, n)); s != "" {
			return s
		}
	}
	return ""
}

// readDesc 读一个简介文件。只认 UTF-8；资料文件只取写简介的那一段。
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
	if _, ext := splitExt(file); descTags[ext] != nil {
		if ext == "nfo" && episodeNFORe.MatchString(s) {
			return ""
		}
		m := descTags[ext].FindStringSubmatch(s)
		if m == nil {
			return ""
		}
		s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(m[1]), "<![CDATA["), "]]>")
		s = html.UnescapeString(s)
		if htmlTagRe.MatchString(s) {
			s = htmlTagRe.ReplaceAllString(htmlBreakRe.ReplaceAllString(s, "\n"), "")
			s = manyLinesRe.ReplaceAllString(html.UnescapeString(s), "\n\n")
		}
	}
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if r := []rune(s); len(r) > maxDescRunes {
		s = string(r[:maxDescRunes]) + "…"
	}
	return s
}
