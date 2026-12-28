package server

import (
	"archive/zip"
	"regexp"
	"strings"

	"github.com/tsienwan/aleph/internal/bookfile"
	"github.com/tsienwan/aleph/internal/kindle"
	"github.com/tsienwan/aleph/internal/names"
)

type importPreview struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Volume    string `json:"volume"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Format    string `json:"format"`
	Size      int64  `json:"size"`
	Path      string `json:"path"`
	Duplicate string `json:"duplicate"`
	Readable  bool   `json:"readable"`
	Unpack    bool   `json:"unpack"`
	Pages     int    `json:"pages"`
	Chapters  int    `json:"chapters"`
}

// “卷41~卷48”常见于整部合集，先规范成既有卷号分析器支持的写法。
var bookVolumeRange = regexp.MustCompile(`(?:卷|巻)\s*([0-9]{1,4})\s*[-–—~～至]\s*(?:卷|巻)?\s*([0-9]{1,4})(?:卷|巻)?`)

func importLabels(name, kind string) (string, string) {
	stem, _ := splitExt(name)
	text := bookVolumeRange.ReplaceAllString(stem, "第${1}-${2}卷")
	g := names.ParseAs(text, nil, names.Kind(kind))
	title := names.Clean(stem)
	if len(g.Titles) > 0 && g.Titles[0] != "" {
		title = g.Titles[0]
	}
	u, ok := names.ReadUnit(text, 0)
	if !ok {
		return title, ""
	}
	return title, strings.TrimSpace(names.UnitName("", u))
}

// 只用目录中连续出现的卷号修正从文件名猜出的范围。正文目录里的单个数字通常是话号。
func chapterVolumes(chapters []kindle.Chapter) string {
	var first, last names.Num
	for _, ch := range chapters {
		if ch.Depth != 0 {
			continue
		}
		u, ok := names.ReadUnit(ch.Title, 0)
		if !ok || !u.Vol.OK || u.Vol.To != u.Vol.From || u.Vol.From <= 0 || u.Vol.From%10 != 0 {
			continue
		}
		if first == 0 {
			first = u.Vol.From
		} else if u.Vol.From != last+10 && u.Vol.From != last {
			return ""
		}
		last = u.Vol.From
	}
	if last <= first {
		return ""
	}
	return strings.TrimSpace(names.UnitName("", names.Unit{Vol: names.Span{From: first, To: last, OK: true}}))
}

// 由通过格式校验的实际内容决定建议分类。图片合集可直接翻页；书籍合集不在导入时自动解压。
func describeImport(name string, d *bookDraft) importPreview {
	p := importPreview{Path: d.original, Size: d.size, Format: d.format, Kind: "novel", Readable: true}
	var volumes string
	switch d.format {
	case "zip", "cbz":
		p.Kind = "comic"
		z, err := zip.NewReader(d.file, d.size)
		if err == nil {
			for _, f := range z.File {
				if f.FileInfo().IsDir() {
					continue
				}
				_, ext := splitExt(f.Name)
				if bookfile.Supported(ext) || f.Name == "mimetype" {
					p.Unpack = true
				}
				if pageTypes[ext] != "" {
					p.Pages++
				}
			}
		}
		p.Readable = p.Pages > 0 && !p.Unpack
	case "azw3", "mobi":
		pages, chapters, err := kindle.Comic(d.file, d.size)
		if err == nil && len(pages) > 0 {
			p.Pages, p.Chapters = len(pages), len(chapters)
			volumes = chapterVolumes(chapters)
		}
		// 小说也常有封面或插图。只有少量图片时再检查有无可读正文。
		if p.Pages > 8 || volumes != "" {
			p.Kind = "comic"
		} else if text, err := kindle.Text(d.file, d.size); err != nil || len(strings.TrimSpace(text)) < 64 {
			if p.Pages > 0 {
				p.Kind = "comic"
			} else {
				p.Readable = err == nil
			}
		}
	case "cbr":
		p.Kind = "comic"
		p.Readable = false
	case "pdf":
		if names.Parse(name, nil).Kind == names.Comic {
			p.Kind = "comic"
		}
	case "djvu", "fb2":
		p.Readable = false
	}
	p.Title, p.Volume = importLabels(name, p.Kind)
	if volumes != "" {
		p.Volume = volumes
	}
	if p.Title == "" {
		p.Title, _ = splitExt(name)
	}
	p.Name = bookFileName(strings.TrimSpace(p.Title+" "+p.Volume), d.format)
	if d.original != "" {
		p.Name = name
	}
	return p
}
