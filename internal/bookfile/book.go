// Package bookfile 在保存前只读核对书籍格式，不执行内容、解密或向磁盘解包。
package bookfile

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/kindle"
)

const (
	maxBytes   = 512 << 20
	maxEntries = 4096
)

var (
	invalid = errors.New("文件内容与图书格式不符，或包含无法安全核对的内容")
	be      = binary.BigEndian
	le      = binary.LittleEndian
)

// Supported 只接受不带点的小写扩展名，与保存时的命名规则一致。
func Supported(format string) bool {
	switch format {
	case "pdf", "epub", "txt", "azw3", "mobi", "cbz", "cbr", "zip", "fb2", "djvu":
		return true
	}
	return false
}

// Check 识别下载错误页、格式错配和不安全的归档结构，不保证文档阅读器能打开每一页。
// 错误不透传文件内容、下载地址或临时路径。
func Check(r io.ReaderAt, size int64, format string) error {
	if r == nil || size < 1 || size > maxBytes || !Supported(format) {
		return invalid
	}
	src := io.NewSectionReader(r, 0, size)
	if readAt(src, size-1, 1) == nil {
		return invalid
	}
	if format == "zip" || format == "cbz" || format == "epub" {
		if checkZip(src, format, &budget{}) {
			return nil
		}
	} else if format == "cbr" {
		if checkRAR(src) {
			return nil
		}
	} else if format == "azw3" || format == "mobi" {
		return checkKindle(src, format)
	} else if checkSingle(src, format) {
		return nil
	}
	return invalid
}

func readAt(src *io.SectionReader, off, n int64) []byte {
	if off < 0 || n < 0 || n > src.Size()-off {
		return nil
	}
	buf := make([]byte, n)
	if _, err := src.ReadAt(buf, off); err != nil {
		return nil
	}
	return buf
}

func checkKindle(src *io.SectionReader, format string) error {
	detected, err := kindle.Format(src, src.Size())
	if err != nil {
		return err
	}
	if detected != format {
		return invalid
	}
	return nil
}

func checkSingle(src *io.SectionReader, format string) bool {
	size := src.Size()
	switch format {
	case "pdf":
		h := readAt(src, 0, 9)
		if len(h) != 9 || string(h[:5]) != "%PDF-" || h[6] != '.' ||
			!(h[5] == '1' && h[7] >= '0' && h[7] <= '7' || h[5] == '2' && h[7] == '0') ||
			(h[8] != '\n' && h[8] != '\r') {
			return false
		}
		n := min(size, 4096)
		tail := bytes.TrimSpace(readAt(src, size-n, n))
		at := bytes.LastIndex(tail, []byte("startxref"))
		if at < 0 || !bytes.HasSuffix(tail, []byte("%%EOF")) {
			return false
		}
		off, err := strconv.ParseUint(string(bytes.TrimSpace(tail[at+9:len(tail)-5])), 10, 32)
		return err == nil && off >= 9 && int64(off) < size
	case "azw3", "mobi":
		return checkKindle(src, format) == nil
	case "djvu":
		h := readAt(src, 0, 20)
		return len(h) == 20 && string(h[:8]) == "AT&TFORM" && int64(be.Uint32(h[8:]))+12 == size &&
			(string(h[12:20]) == "DJVUINFO" || string(h[12:20]) == "DJVMDIRM") && size >= 24
	case "txt":
		return size <= 32<<20 && checkText(src)
	case "fb2":
		return size <= 16<<20 && checkXML(src, "FictionBook", "body")
	}
	return false
}

func checkText(src io.Reader) bool {
	b := bufio.NewReader(src)
	found := false
	for {
		r, n, err := b.ReadRune()
		if err != nil {
			return err == io.EOF && found
		}
		if r == utf8.RuneError && n == 1 || unicode.IsControl(r) && !unicode.IsSpace(r) {
			return false
		}
		if !found && !unicode.IsSpace(r) && r != '\ufeff' {
			next, _ := b.Peek(1)
			if r == '<' || r == '{' || r == '[' || r == 'M' && string(next) == "Z" || r == '#' && string(next) == "!" {
				return false
			}
			found = true
		}
	}
}

// 限制单个标签，避免解码器在返回第一个 Token 之前为海量属性分配内存。
type xmlInput struct {
	io.Reader
	inTag int
	quote byte
}

func (x *xmlInput) Read(p []byte) (int, error) {
	n, err := x.Reader.Read(p)
	for _, c := range p[:n] {
		if x.inTag == 0 {
			if c == '<' {
				x.inTag = 1
			}
			continue
		}
		x.inTag++
		if x.inTag > 64<<10 {
			return 0, invalid
		}
		switch {
		case x.quote != 0:
			if c == x.quote {
				x.quote = 0
			}
		case c == '\'' || c == '"':
			x.quote = c
		case c == '>':
			x.inTag = 0
		}
	}
	return n, err
}

// 只解析 XML 结构，不解析外部实体或资源。
func checkXML(src io.Reader, root, required string) bool {
	dec := xml.NewDecoder(&xmlInput{Reader: src})
	depth, found, started := 0, required == "", false
	for {
		t, err := dec.Token()
		if err != nil {
			return err == io.EOF && depth == 0 && started && found
		}
		switch v := t.(type) {
		case xml.Directive:
			return false
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(bytes.TrimPrefix(v, []byte("\ufeff")))) != 0 {
				return false
			}
		case xml.StartElement:
			if depth == 0 && (started || v.Name.Local != root) || depth > 128 {
				return false
			}
			if depth == 1 && v.Name.Local == required {
				found = true
			}
			started = true
			depth++
		case xml.EndElement:
			depth--
		}
	}
}
