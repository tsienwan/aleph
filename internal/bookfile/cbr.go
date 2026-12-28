package bookfile

import (
	"encoding/binary"
	"hash/crc32"
	"io"
	"path"
	"strings"
)

// 标准库不能解压 RAR。CBR 仅接收单卷、逐页原样存储的图片集，逐页核对内容和 CRC。
type rarBlock struct {
	name     string
	size     int64
	crc      uint32
	dir, end bool
}

func checkRAR(src *io.SectionReader) bool {
	h := readAt(src, 0, 8)
	if h == nil || string(h[:6]) != "Rar!\x1a\x07" {
		return false
	}
	pos, header := int64(7), rar4
	if h[6] == 1 && h[7] == 0 {
		pos, header = 8, rar5
	} else if h[6] != 0 {
		return false
	}
	seen, image := names{}, false
	for i := 0; i <= maxEntries+1; i++ {
		block, length := header(src, pos, i == 0)
		if length == 0 {
			return false
		}
		pos += length
		if i == 0 {
			continue
		}
		if block.end {
			return image && seen.valid() && pos == src.Size()
		}
		name := strings.ReplaceAll(block.name, "\\", "/")
		if !seen.add(name, block.dir) || block.size > src.Size()-pos {
			return false
		}
		if block.dir {
			if block.size != 0 {
				return false
			}
			continue
		}
		sum := crc32.NewIEEE()
		r := io.TeeReader(io.NewSectionReader(src, pos, block.size), sum)
		if strings.EqualFold(name, "ComicInfo.xml") {
			if block.size > 1<<20 || !checkXML(r, "ComicInfo", "") {
				return false
			}
		} else {
			if !checkImage(r, strings.TrimPrefix(strings.ToLower(path.Ext(name)), "."), block.size) {
				return false
			}
			image = true
		}
		if _, err := io.Copy(io.Discard, r); err != nil || sum.Sum32() != block.crc {
			return false
		}
		pos += block.size
	}
	return false
}

func rarAttrs(attr uint64, unix, dir bool) bool {
	if unix {
		return attr>>12 == 8 && !dir || attr>>12 == 4 && dir
	}
	return attr&0x400 == 0 && (attr&0x10 != 0) == dir
}

func rar4(src *io.SectionReader, pos int64, main bool) (rarBlock, int64) {
	var b rarBlock
	h := readAt(src, pos, 7)
	if h == nil {
		return b, 0
	}
	n := int64(le.Uint16(h[5:]))
	if n < 7 || n > 4096 {
		return b, 0
	}
	h = readAt(src, pos, n)
	if h == nil || uint16(crc32.ChecksumIEEE(h[2:])) != le.Uint16(h) {
		return b, 0
	}
	flags := le.Uint16(h[3:])
	switch {
	case main && h[2] == 0x73 && n == 13 && flags == 0:
	case !main && h[2] == 0x7b && n == 7 && flags & ^uint16(0x4000) == 0:
		b.end = true
	case !main && h[2] == 0x74 && n >= 32 && flags & ^uint16(0xe0) == 0x8000:
		b.dir = flags&0xe0 == 0xe0
		if h[25] != 0x30 || le.Uint32(h[7:]) != le.Uint32(h[11:]) || int64(le.Uint16(h[26:])) != n-32 ||
			h[15] > 3 || !rarAttrs(uint64(le.Uint32(h[28:])), h[15] == 3, b.dir) {
			return b, 0
		}
		b.name, b.size, b.crc = string(h[32:]), int64(le.Uint32(h[7:])), le.Uint32(h[16:])
	default:
		return b, 0
	}
	return b, n
}

func rar5(src *io.SectionReader, pos int64, main bool) (rarBlock, int64) {
	var b rarBlock
	h := readAt(src, pos, 7)
	if h == nil {
		return b, 0
	}
	length, k := binary.Uvarint(h[4:])
	if k <= 0 || length < 2 || length > 4096 {
		return b, 0
	}
	n := int64(4+k) + int64(length)
	h = readAt(src, pos, n)
	if h == nil || crc32.ChecksumIEEE(h[4:]) != le.Uint32(h) {
		return b, 0
	}
	data := h[4+k:]
	ok := true
	next := func() uint64 {
		v, size := binary.Uvarint(data)
		if size <= 0 {
			ok = false
			return 0
		}
		data = data[size:]
		return v
	}
	kind, flags := next(), next()
	// 不接受附加区或服务块，以免漏掉重定向、加密及其他不可核实的内容。
	switch {
	case main && kind == 1 && flags == 0 && next() == 0:
	case !main && kind == 5 && flags == 0 && next() == 0:
		b.end = true
	case !main && kind == 2 && (flags == 2 || flags == 0):
		if flags == 2 {
			b.size = int64(next())
		}
		fileFlags, size, attr := next(), next(), next()
		b.dir = fileFlags&1 != 0
		if fileFlags > 7 || !b.dir && fileFlags&4 == 0 || size > maxBytes || int64(size) != b.size {
			return b, 0
		}
		if fileFlags&2 != 0 {
			if len(data) < 4 {
				return b, 0
			}
			data = data[4:]
		}
		if fileFlags&4 != 0 {
			if len(data) < 4 {
				return b, 0
			}
			b.crc, data = le.Uint32(data), data[4:]
		}
		compression, host, nameLen := next(), next(), next()
		if compression&0x3ff != 0 || host > 1 || !rarAttrs(attr, host == 1, b.dir) || nameLen != uint64(len(data)) {
			return b, 0
		}
		b.name, data = string(data), nil
	default:
		return b, 0
	}
	if !ok || len(data) != 0 {
		return b, 0
	}
	return b, n
}
