package kindle

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type ncxEntry struct {
	title string
	pos   int // 解压后正文的字节位置，从零起算，不能按字符数换算。
	depth int
}

// 目录可选。先读元记录，再一次读完紧随其后的 INDX 和 CNCX，损坏或超限时放弃目录。
func (b *book) ncx() []ncxEntry {
	if len(b.header) < 248 {
		return nil
	}
	i := be.Uint32(b.header[244:])
	if i <= uint32(b.textCount) || i >= uint32(len(b.offsets)-1) {
		return nil
	}
	start := b.offsets[i+1]
	if start-b.offsets[i] > 64<<10 {
		return nil
	}
	meta, err := read(b.r, b.offsets[i], start-b.offsets[i])
	if err != nil || len(meta) < 56 || string(meta[:4]) != "INDX" {
		return nil
	}
	n, total, labels := be.Uint32(meta[24:]), be.Uint32(meta[36:]), be.Uint32(meta[52:])
	if n == 0 || n > 64 || labels == 0 || labels > 64 || total == 0 || total > 4096 || i+1+n+labels >= uint32(len(b.offsets)) {
		return nil
	}
	header := be.Uint32(meta[4:])
	if header < 56 || header > uint32(len(meta)-12) {
		return nil
	}
	tag := header
	if header >= 184 && be.Uint32(meta[180:]) != 0 {
		tag = be.Uint32(meta[180:])
	}
	if tag < header || tag > uint32(len(meta)-12) || string(meta[tag:tag+4]) != "TAGX" {
		return nil
	}
	length, controls := be.Uint32(meta[tag+4:]), be.Uint32(meta[tag+8:])
	if length < 16 || length > 12+4*64 || length%4 != 0 || tag+length > uint32(len(meta)) || controls == 0 || controls > 8 {
		return nil
	}
	tags := meta[tag+12 : tag+length]
	size := b.offsets[i+1+n+labels] - start
	if size > 1<<20 {
		return nil
	}
	data, err := read(b.r, start, size)
	if err != nil {
		return nil
	}
	record := func(j uint32) []byte {
		return data[b.offsets[i+1+j]-start : b.offsets[i+2+j]-start]
	}
	out := make([]ncxEntry, 0, total)
	for j := range n {
		r := record(j)
		if len(r) < 28 || string(r[:4]) != "INDX" {
			return nil
		}
		header, end, count := be.Uint32(r[4:]), be.Uint32(r[20:]), be.Uint32(r[24:])
		if header < 28 || header >= end || end > uint32(len(r)-4) || count == 0 || count > total-uint32(len(out)) ||
			end+4+count*2 > uint32(len(r)) || string(r[end:end+4]) != "IDXT" {
			return nil
		}
		offsets := r[end+4:]
		for k := range count {
			at, next := uint32(be.Uint16(offsets[k*2:])), end
			if k+1 < count {
				next = uint32(be.Uint16(offsets[k*2+2:]))
			}
			if at < header || at >= next || next > end {
				return nil
			}
			pos, title, depth, ok := ncxRow(r[at:next], tags, int(controls))
			if !ok || pos >= uint32(b.textSize) || title>>16 >= labels || depth > 32 {
				return nil
			}
			s := ncxTitle(record(n+(title>>16)), int(title&0xffff))
			if s == "" {
				return nil
			}
			out = append(out, ncxEntry{s, int(pos), int(depth)})
		}
	}
	if len(out) != int(total) {
		return nil
	}
	return out
}

// 普通目录的每项由一个控制位启用，值可以是多元组（如 KF8 的片段号和偏移）。
// 不猜测可变长度标签的排列，避免将别的值当成正文位置。
func ncxRow(row, tags []byte, controls int) (pos, title, depth uint32, ok bool) {
	length := 1 + int(row[0])
	if length+controls > len(row) {
		return
	}
	flags, values := row[length:length+controls], row[length+controls:]
	var seen [5]bool
	for len(tags) > 0 {
		id, count, mask, end := tags[0], tags[1], tags[2], tags[3]
		tags = tags[4:]
		if len(flags) == 0 {
			return
		}
		if end == 1 {
			if id != 0 || count != 0 || mask != 0 {
				return
			}
			flags = flags[1:]
			continue
		}
		if end != 0 || mask == 0 || mask&(mask-1) != 0 || count == 0 {
			return
		}
		if flags[0]&mask == 0 {
			continue
		}
		for range count {
			v, valid := ncxUint(&values)
			if !valid {
				return
			}
			switch id {
			case 1, 3, 4:
				if seen[id] {
					return
				}
				seen[id] = true
				switch id {
				case 1:
					pos = v
				case 3:
					title = v
				case 4:
					depth = v
				}
			}
		}
	}
	ok = len(flags) == 0 && seen[1] && seen[3]
	return
}

func ncxTitle(record []byte, offset int) string {
	if offset >= len(record) {
		return ""
	}
	s := record[offset:]
	n, ok := ncxUint(&s)
	if !ok || n == 0 || n > 512 || n > uint32(len(s)) || !utf8.Valid(s[:n]) {
		return ""
	}
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, string(s[:n])))
}

// INDX、CNCX 的整数高位在前，最后一个字节最高位为 1。
func ncxUint(data *[]byte) (uint32, bool) {
	var v uint32
	for range 5 {
		if len(*data) == 0 || v > 0x1ffffff {
			break
		}
		c := (*data)[0]
		*data = (*data)[1:]
		v = v<<7 | uint32(c&127)
		if c&128 != 0 {
			return v, true
		}
	}
	return 0, false
}
