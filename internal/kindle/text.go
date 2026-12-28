package kindle

import (
	"bytes"
	"html"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Text 只提取纯文本。不会加载嵌入的图片、链接、字体或执行网页脚本。
func Text(r io.ReaderAt, size int64) (string, error) {
	b, err := open(r, size)
	if err != nil {
		return "", err
	}
	flows, err := b.content()
	if err != nil {
		return "", err
	}
	data := flows[0]
	if !utf8.Valid(data) {
		return "", ErrUnsupported
	}
	var out strings.Builder
	err = scan(data, func(name string, raw []byte, _ int) error {
		switch name {
		case "":
			out.WriteString(html.UnescapeString(string(raw)))
		case "br", "p", "div", "li", "h1", "h2", "h3", "h4", "h5", "h6", "tr", "section", "mbp:pagebreak":
			out.WriteByte('\n')
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' || r == '\ufeff' {
			return -1
		}
		return r
	}, out.String()))
	if text == "" {
		return "", ErrUnsupported
	}
	return text, nil
}

// 主流是正文，附加流可包含样式表或被正文引用的 SVG。共用解压后的缓冲区。
func (b *book) content() ([][]byte, error) {
	if b.compression == 17480 && b.textSize > maxText {
		return nil, ErrCompression
	}
	if b.textCount == 0 || b.textSize == 0 || b.textSize > maxText {
		return nil, ErrUnsupported
	}
	start := b.offsets[1]
	n := b.offsets[1+b.textCount] - start
	if n > maxText {
		return nil, ErrUnsupported
	}
	raw, err := read(b.r, start, n)
	if err != nil {
		return nil, err
	}
	var flags uint16
	if len(b.header) >= 244 {
		flags = be.Uint16(b.header[242:])
	}
	var dict *dictionary
	if b.compression == 17480 {
		dict, err = b.dictionary()
		if err != nil {
			return nil, err
		}
	}
	dst := make([]byte, 0, b.textSize)
	for i := 1; i <= b.textCount; i++ {
		rec := raw[b.offsets[i]-start : b.offsets[i+1]-start]
		rec, err = stripTrailer(rec, flags)
		if err != nil {
			return nil, err
		}
		if dict != nil {
			dst, err = dict.decode(dst, rec, 0)
			if err != nil {
				return nil, err
			}
		} else if b.compression == 1 {
			if len(rec) > cap(dst)-len(dst) {
				return nil, ErrInvalid
			}
			dst = append(dst, rec...)
		} else {
			dst, err = palmDOC(dst, rec)
			if err != nil {
				return nil, err
			}
		}
	}
	if len(dst) != b.textSize {
		return nil, ErrInvalid
	}
	if b.version != 8 || len(b.header) < 200 {
		return [][]byte{dst}, nil
	}
	count := be.Uint32(b.header[196:])
	if count <= 1 || count == 0xffffffff {
		return [][]byte{dst}, nil
	}
	idx := be.Uint32(b.header[192:])
	size := 12 + 8*int64(count)
	if count > 1<<16 || idx <= uint32(b.textCount) || idx >= uint32(len(b.offsets)-1) || b.offsets[idx+1]-b.offsets[idx] < size {
		return nil, ErrInvalid
	}
	// 一次读完整张流表。拒绝重叠区间，避免重复扫描同一段正文。
	f, err := read(b.r, b.offsets[idx], size)
	if err != nil {
		return nil, err
	}
	if string(f[:4]) != "FDST" || be.Uint32(f[4:]) != 12 || be.Uint32(f[8:]) != count || be.Uint32(f[12:]) != 0 {
		return nil, ErrInvalid
	}
	flows := make([][]byte, count)
	var prev uint32
	for i := range flows {
		entry := f[12+8*i:]
		start, end := be.Uint32(entry), be.Uint32(entry[4:])
		if start < prev || end <= start || end > uint32(len(dst)) {
			return nil, ErrInvalid
		}
		flows[i] = dst[start:end]
		prev = end
	}
	return flows, nil
}

func stripTrailer(data []byte, flags uint16) ([]byte, error) {
	for bits := flags >> 1; bits > 0; bits >>= 1 {
		if bits&1 == 0 {
			continue
		}
		n := 0
		for k := 0; ; k++ {
			if k >= 4 || k >= len(data) {
				return nil, ErrInvalid
			}
			v := data[len(data)-1-k]
			n |= int(v&127) << (7 * k)
			if v&128 != 0 {
				if n < k+1 || n > len(data) {
					return nil, ErrInvalid
				}
				data = data[:len(data)-n]
				break
			}
		}
	}
	if flags&1 != 0 {
		if len(data) == 0 {
			return nil, ErrInvalid
		}
		n := int(data[len(data)-1]&3) + 1
		if n > len(data) {
			return nil, ErrInvalid
		}
		data = data[:len(data)-n]
	}
	return data, nil
}

// PalmDOC 引用仅能向当前记录内回看，所有输出均限于预先声明的正文容量。
func palmDOC(dst, src []byte) ([]byte, error) {
	base := len(dst)
	for len(src) > 0 {
		c := src[0]
		src = src[1:]
		room := cap(dst) - len(dst)
		switch {
		case c >= 1 && c <= 8:
			n := int(c)
			if n > room || n > len(src) {
				return nil, ErrInvalid
			}
			dst = append(dst, src[:n]...)
			src = src[n:]
		case c < 128:
			if room == 0 {
				return nil, ErrInvalid
			}
			dst = append(dst, c)
		case c < 192:
			if len(src) == 0 {
				return nil, ErrInvalid
			}
			v := int(c&63)<<8 | int(src[0])
			src = src[1:]
			distance, n := v>>3, (v&7)+3
			if distance == 0 || distance > len(dst)-base || n > room {
				return nil, ErrInvalid
			}
			for range n {
				dst = append(dst, dst[len(dst)-distance])
			}
		default:
			if room < 2 {
				return nil, ErrInvalid
			}
			dst = append(dst, ' ', c^128)
		}
	}
	return dst, nil
}

// 同时支持老式 HTML 与 KF8 中分开的标签片段，不要求完整的 XML 树。
func scan(data []byte, visit func(string, []byte, int) error) error {
	hidden := ""
	total := len(data)
	for len(data) > 0 {
		plain, rest, tag := bytes.Cut(data, []byte("<"))
		if hidden == "" && len(plain) > 0 {
			if err := visit("", plain, total-len(data)); err != nil {
				return err
			}
		}
		if !tag {
			break
		}
		if bytes.HasPrefix(rest, []byte("!--")) {
			_, tail, ok := bytes.Cut(rest[3:], []byte("-->"))
			if !ok {
				return ErrInvalid
			}
			data = tail
			continue
		}
		var quote byte
		i := 0
		for ; i < len(rest) && i < 64<<10; i++ {
			c := rest[i]
			if quote != 0 {
				if c == quote {
					quote = 0
				}
			} else if c == '\'' || c == '"' {
				quote = c
			} else if c == '>' {
				break
			}
		}
		if i == len(rest) || i >= 64<<10 {
			return ErrInvalid
		}
		raw := bytes.TrimSpace(rest[:i])
		data = rest[i+1:]
		closing := bytes.HasPrefix(raw, []byte("/"))
		name := bytes.TrimPrefix(raw, []byte("/"))
		if idx := bytes.IndexAny(name, " \r\n\t/"); idx >= 0 {
			name = name[:idx]
		}
		if len(name) == 0 || len(name) > 64 {
			continue
		}
		key := strings.ToLower(string(name))
		if hidden != "" {
			if closing && key == hidden {
				hidden = ""
			}
			continue
		}
		if closing {
			continue
		}
		switch key {
		case "head", "script", "style", "title", "metadata", "iframe", "form", "template":
			if !bytes.HasSuffix(raw, []byte("/")) {
				hidden = key
			}
		default:
			if err := visit(key, raw, total-len(rest)-1); err != nil {
				return err
			}
		}
	}
	return nil
}
