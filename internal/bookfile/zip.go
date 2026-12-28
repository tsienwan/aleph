package bookfile

import (
	"archive/zip"
	"bytes"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"path"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 外层合集和内层书籍共享限额。最多进入一层 EPUB/CBZ，不递归处理任意压缩包。
type budget struct {
	entries int
	total   uint64
}

type names map[string]bool

func (seen names) add(name string, dir bool) bool {
	if len(name) > 512 || !utf8.ValidString(name) || strings.ContainsAny(name, "\\:") ||
		strings.IndexFunc(name, func(r rune) bool { return unicode.Is(unicode.C, r) }) >= 0 {
		return false
	}
	name = strings.ToLower(strings.TrimSuffix(name, "/"))
	if _, exists := seen[name]; exists {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		stem, _, _ := strings.Cut(part, ".")
		switch strings.TrimSpace(stem) {
		case "con", "prn", "aux", "nul", "com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9",
			"lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9":
			return false
		}
		if part == "" || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
	}
	seen[name] = dir
	return true
}

// 同一路径不能既是普通文件又是其他文件的上级目录。
func (seen names) valid() bool {
	for name := range seen {
		for i, c := range name {
			if c == '/' {
				if dir, exists := seen[name[:i]]; exists && !dir {
					return false
				}
			}
		}
	}
	return true
}

// 先核对目录边界和真实条数，再让 archive/zip 分配条目。拒绝分卷、ZIP64 和自解压前缀。
func zipDirectory(src *io.SectionReader, b *budget) bool {
	n := min(src.Size(), 65557)
	tail := readAt(src, src.Size()-n, n)
	i := bytes.LastIndex(tail, []byte("PK\x05\x06"))
	if i < 0 || len(tail)-i < 22 || (i >= 20 && string(tail[i-20:i-16]) == "PK\x06\x07") {
		return false
	}
	end := tail[i:]
	count := int(le.Uint16(end[10:]))
	length, start := int64(le.Uint32(end[12:])), int64(le.Uint32(end[16:]))
	if le.Uint32(end[4:]) != 0 || int(le.Uint16(end[8:])) != count || count < 1 || count+b.entries > maxEntries ||
		length > 4<<20 || start+length+int64(len(end)) != src.Size() || len(end) != 22+int(le.Uint16(end[20:])) {
		return false
	}
	b.entries += count
	cd := readAt(src, start, length)
	type span struct{ from, to int64 }
	spans := make([]span, 0, count)
	for range count {
		if len(cd) < 46 || string(cd[:4]) != "PK\x01\x02" || le.Uint16(cd[34:]) != 0 {
			return false
		}
		nameLen, extra := int(le.Uint16(cd[28:])), int(le.Uint16(cd[30:]))
		next := 46 + nameLen + extra + int(le.Uint16(cd[32:]))
		if nameLen == 0 || nameLen > 512 || next > len(cd) || !safeExtra(cd[46+nameLen:46+nameLen+extra]) {
			return false
		}
		// 一些解包器读取本地头而不是中央目录。两处路径和标志必须一致。
		off := int64(le.Uint32(cd[42:]))
		local := readAt(src, off, 30+int64(nameLen))
		if local == nil || string(local[:4]) != "PK\x03\x04" || !bytes.Equal(local[6:10], cd[8:12]) ||
			int(le.Uint16(local[26:])) != nameLen || !bytes.Equal(local[30:], cd[46:46+nameLen]) {
			return false
		}
		extraLen := int64(le.Uint16(local[28:]))
		pos := off + int64(len(local))
		if extraLen > 4096 || extraLen != 0 && !safeExtra(readAt(src, pos, extraLen)) {
			return false
		}
		pos += extraLen + int64(le.Uint32(cd[20:]))
		if le.Uint16(cd[8:])&8 != 0 {
			desc := readAt(src, pos, 16)
			if desc == nil {
				return false
			}
			if string(desc[:4]) == "PK\x07\x08" {
				pos += 4
				desc = desc[4:]
			}
			if !bytes.Equal(desc[:12], cd[16:28]) {
				return false
			}
			pos += 12
		} else if !bytes.Equal(local[14:26], cd[16:28]) {
			return false
		}
		spans = append(spans, span{off, pos})
		cd = cd[next:]
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].from < spans[j].from })
	var offset int64
	for _, s := range spans {
		if offset != s.from {
			return false
		}
		offset = s.to
	}
	return len(cd) == 0 && offset == start
}

func safeExtra(data []byte) bool {
	if data == nil {
		return false
	}
	for len(data) > 0 {
		if len(data) < 4 {
			return false
		}
		switch le.Uint16(data) {
		case 1, 0x000d, 0x7075, 0x756e, 0x9901: // ZIP64、可带链接的 Unix 扩展、备用路径、AES
			return false
		}
		n := 4 + int(le.Uint16(data[2:]))
		if n > len(data) {
			return false
		}
		data = data[n:]
	}
	return true
}

func checkZip(src *io.SectionReader, format string, b *budget) bool {
	if !zipDirectory(src, b) {
		return false
	}
	z, err := zip.NewReader(src, src.Size())
	if err != nil || len(z.File) == 0 {
		return false
	}
	seen := names{}
	epub := z.File[0].Name == "mimetype"
	if format == "epub" && !epub || format == "cbz" && epub {
		return false
	}
	for _, f := range z.File {
		dir := f.Mode().IsDir()
		t := f.ExternalAttrs >> 28
		b.total += f.UncompressedSize64
		// 仅允许压缩选项、数据描述符和 UTF-8 标记。拒绝加密、链接和异常体积。
		if f.Flags & ^uint16(0x80e) != 0 || (f.Method != zip.Store && f.Method != zip.Deflate) ||
			!f.Mode().IsRegular() && !dir || dir != strings.HasSuffix(f.Name, "/") ||
			t != 0 && !(t == 4 && dir || t == 8 && !dir) ||
			!seen.add(f.Name, dir) || b.total > maxBytes || f.UncompressedSize64 > max(4<<20, f.CompressedSize64*200) ||
			f.Method == zip.Store && f.CompressedSize64 != f.UncompressedSize64 ||
			dir && (f.UncompressedSize64 != 0 || f.CompressedSize64 != 0) || !dir && f.UncompressedSize64 == 0 {
			return false
		}
	}
	if !seen.valid() {
		return false
	}
	var image, container, opf, page bool
	books := 0
	for _, f := range z.File {
		if f.Mode().IsDir() {
			continue
		}
		ext := strings.TrimPrefix(strings.ToLower(path.Ext(f.Name)), ".")
		switch {
		case epub:
			switch {
			case f.Name == "mimetype":
				if f.Method != zip.Store || f.UncompressedSize64 != 20 {
					return false
				}
			case f.Name == "META-INF/container.xml":
				container = true
			case strings.EqualFold(f.Name, "META-INF/encryption.xml"):
				return false
			case ext == "opf":
				opf = true
			case ext == "xhtml" || ext == "html" || ext == "htm":
				page = true
			case !imageExt(ext):
				switch ext {
				case "xml", "ncx", "css", "svg", "otf", "ttf", "woff", "woff2", "smil", "mp3", "mp4", "m4a":
				default:
					return false
				}
			}
		case imageExt(ext):
			image = true
		case strings.EqualFold(f.Name, "ComicInfo.xml"):
		case format == "zip" && Supported(ext) && ext != "zip" && ext != "cbr" && books < 50:
			books++
		default:
			return false
		}
		if !checkMember(src, f, ext, epub, b) {
			return false
		}
	}
	if epub {
		return container && opf && page
	}
	return image || books > 0
}

func checkMember(src *io.SectionReader, f *zip.File, ext string, epub bool, b *budget) bool {
	r, err := f.Open()
	if err != nil {
		return false
	}
	defer r.Close()
	size := int64(f.UncompressedSize64)
	switch {
	case imageExt(ext):
		if !checkImage(r, ext, size) {
			return false
		}
	case f.Name == "mimetype":
		var mime [20]byte
		if _, err := io.ReadFull(r, mime[:]); err != nil || string(mime[:]) != "application/epub+zip" {
			return false
		}
	case f.Name == "META-INF/container.xml":
		if size > 256<<10 || !checkXML(r, "container", "rootfiles") {
			return false
		}
	case strings.EqualFold(f.Name, "ComicInfo.xml"):
		if size > 1<<20 || !checkXML(r, "ComicInfo", "") {
			return false
		}
	case !epub:
		var entry *io.SectionReader
		if f.Method == zip.Store {
			pos, err := f.DataOffset()
			if err != nil {
				return false
			}
			entry = io.NewSectionReader(src, pos, size)
		} else {
			// 随机访问压缩条目需要临时缓冲，限制单本峰值内存。
			if size > 16<<20 {
				return false
			}
			data := make([]byte, size)
			if _, err := io.ReadFull(r, data); err != nil {
				return false
			}
			entry = io.NewSectionReader(bytes.NewReader(data), 0, size)
		}
		if ext == "cbz" || ext == "epub" {
			if !checkZip(entry, ext, b) {
				return false
			}
		} else if !checkSingle(entry, ext) {
			return false
		}
	}
	// 读到 EOF 让标准库核对实际长度和 CRC。archive/zip 会截断超出声明长度的流。
	_, err = io.Copy(io.Discard, r)
	return err == nil
}

func imageExt(ext string) bool {
	switch ext {
	case "jpg", "jpeg", "png", "gif", "webp", "avif":
		return true
	}
	return false
}

// 只读图片头部和尺寸，不为整张图片分配像素缓冲。
func checkImage(r io.Reader, ext string, size int64) bool {
	head := io.LimitReader(r, 256<<10)
	var cfg image.Config
	var err error
	switch ext {
	case "jpg", "jpeg":
		cfg, err = jpeg.DecodeConfig(head)
	case "png":
		cfg, err = png.DecodeConfig(head)
	case "gif":
		cfg, err = gif.DecodeConfig(head)
	case "webp", "avif":
		var data [20]byte
		if _, err := io.ReadFull(head, data[:]); err != nil {
			return false
		}
		if ext == "webp" {
			return string(data[:4]) == "RIFF" && int64(le.Uint32(data[4:]))+8 == size &&
				string(data[8:15]) == "WEBPVP8" && strings.ContainsRune(" XL", rune(data[15])) &&
				int64(le.Uint32(data[16:]))+20 <= size
		}
		box := int64(be.Uint32(data[:]))
		return box >= 16 && box < size && (string(data[4:12]) == "ftypavif" || string(data[4:12]) == "ftypavis")
	default:
		return false
	}
	return err == nil && cfg.Width > 0 && cfg.Height > 0 && int64(cfg.Width)*int64(cfg.Height) <= 128<<20
}
