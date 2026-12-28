package kindle

import (
	"bytes"
	"io"
	"regexp"
	"sort"
	"strconv"
)

var reference = regexp.MustCompile("(?i)\\s(?:recindex\\s*=\\s*[\"']?([0-9]+)|(?:src|data|(?:xlink:)?href)\\s*=\\s*[\"']?kindle:(embed|flow):([^\"'?\\s/]*))(?:[\"'?\\s/]|$)")

// Chapter 的页码从一开始，最外层的深度为零。
type Chapter struct {
	Title string `json:"title"`
	Page  int    `json:"page"`
	Depth int    `json:"depth"`
}

func Index(r io.ReaderAt, size int64) ([]Page, error) {
	return index(r, size, nil)
}

// Comic 在同一次解压和扫描中记录图片位置。没有可靠目录时仍可按页阅读。
func Comic(r io.ReaderAt, size int64) ([]Page, []Chapter, error) {
	var chapters []Chapter
	pages, err := index(r, size, &chapters)
	return pages, chapters, err
}

// 优先按正文中图片的首次出现顺序排列，跳过缩略图和重复引用。
// 没有可读引用时才回退到图像记录顺序，不下载整本书来判断单张图片类型。
func index(r io.ReaderAt, size int64, chapters *[]Chapter) ([]Page, error) {
	b, err := open(r, size)
	if err != nil {
		return nil, err
	}
	if b.firstImage >= b.endImage {
		return nil, ErrUnsupported
	}
	var pages []Page
	seen := make(map[int]bool)
	add := func(index int) error {
		if index < b.firstImage || index >= b.endImage {
			return ErrInvalid
		}
		if index == b.thumbnail || seen[index] {
			return nil
		}
		size := b.offsets[index+1] - b.offsets[index]
		if size < 12 {
			return ErrInvalid
		}
		if size > maxImage || len(pages) >= maxPages {
			return ErrUnsupported
		}
		seen[index] = true
		pages = append(pages, Page{Offset: b.offsets[index], Size: size})
		return nil
	}
	flows, err := b.content()
	if err != nil && err != ErrUnsupported {
		return nil, err
	}
	var positions []int
	if err == nil {
		err = scanImages(flows, func(number, pos int) error {
			before := len(pages)
			err := add(b.firstImage + number - 1)
			if chapters != nil && len(pages) > before {
				positions = append(positions, pos)
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	if len(pages) > 0 {
		if chapters != nil {
			*chapters = chapterPages(b.ncx(), positions)
		}
		return pages, nil
	}
	for i := b.firstImage; i < b.endImage; i++ {
		if b.offsets[i+1]-b.offsets[i] < 12 || i == b.thumbnail {
			continue
		}
		if err := add(i); err != nil {
			return nil, err
		}
	}
	return fallbackPages(r, pages)
}

// NCX 的位置以解压后的正文为准，不能拿它去除文件大小或直接当成页码。
// 书中常先列出所有卷，再列每卷的各话。按页排序后保持同一页的父项在前。
func chapterPages(entries []ncxEntry, positions []int) []Chapter {
	var out []Chapter
	for _, e := range entries {
		i := sort.SearchInts(positions, e.pos)
		if i < len(positions) {
			out = append(out, Chapter{Title: e.title, Page: i + 1, Depth: e.depth})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Page != out[j].Page {
			return out[i].Page < out[j].Page
		}
		return out[i].Depth < out[j].Depth
	})
	return out
}

// 只跟随正文明确引用的本书 SVG，按引用位置插入图像，不解析其他样式或外部地址。
// 每个附加流最多扫描一次，遇到嵌套流或无法提取图片的流时不能只返回封面。
func scanImages(flows [][]byte, add func(int, int) error) error {
	visited := make([]bool, len(flows))
	var walk func(int, int) error
	walk = func(id, origin int) error {
		if visited[id] {
			return nil
		}
		visited[id] = true
		var svg, image bool
		err := scan(flows[id], func(key string, raw []byte, pos int) error {
			switch key {
			case "svg", "svg:svg":
				svg = true
				return nil
			case "img", "image", "svg:image", "object":
			default:
				return nil
			}
			m := reference.FindSubmatch(raw)
			if m == nil {
				return nil
			}
			number, base := m[1], 10
			if len(number) == 0 {
				number, base = m[3], 32
			}
			v, err := strconv.ParseUint(string(number), base, 16)
			if err != nil || v == 0 {
				return ErrInvalid
			}
			if bytes.EqualFold(m[2], []byte("flow")) {
				if int(v) >= len(flows) {
					return ErrInvalid
				}
				if id != 0 {
					return ErrUnsupported
				}
				return walk(int(v), pos)
			}
			image = true
			if id != 0 {
				pos = origin
			}
			return add(int(v), pos)
		})
		if err == nil && id != 0 && (!svg || !image) {
			return ErrUnsupported
		}
		return err
	}
	return walk(0, 0)
}

// 没有引用时，资源区还可能夹着字体。只在最多四个 64 KiB 窗口可核对所有
// 记录头时回退。先规划再读取，避免无引用的大书逐页请求或猜测页数。
func fallbackPages(r io.ReaderAt, pages []Page) ([]Page, error) {
	const header = 12
	var ends [4]int
	n := 0
	for i := 0; i < len(pages); {
		if n == len(ends) {
			return nil, ErrUnsupported
		}
		limit := pages[i].Offset + 64<<10
		for i < len(pages) && pages[i].Offset+header <= limit {
			i++
		}
		ends[n] = i
		n++
	}
	out := pages[:0]
	start := 0
	for _, end := range ends[:n] {
		off := pages[start].Offset
		buf, err := read(r, off, pages[end-1].Offset+header-off)
		if err != nil {
			return nil, err
		}
		for _, p := range pages[start:end] {
			h := buf[p.Offset-off : p.Offset-off+header]
			if string(h[:4]) == "FONT" {
				continue
			}
			p.Ext = imageExt(h)
			if p.Ext == "" {
				return nil, ErrUnsupported
			}
			out = append(out, p)
		}
		start = end
	}
	if len(out) == 0 {
		return nil, ErrUnsupported
	}
	return out, nil
}

// 两个调用方均已验证记录至少有 12 个字节。
func imageExt(h []byte) string {
	switch {
	case h[0] == 0xff && h[1] == 0xd8 && h[2] == 0xff:
		return "jpg"
	case string(h[:8]) == "\x89PNG\r\n\x1a\n":
		return "png"
	case string(h[:6]) == "GIF87a" || string(h[:6]) == "GIF89a":
		return "gif"
	case string(h[:4]) == "RIFF" && string(h[8:12]) == "WEBP":
		return "webp"
	}
	return ""
}
