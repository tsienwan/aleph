package kindle

// HUFF 用高 8 位查短码，长码再按位数查区间。CDIC 词条本身也可以是压缩的。
// 限制字典输入和展开总量，且只展开被正文引用的词条。
type dictionary struct {
	short     [256]uint32
	low, high [33]uint32
	entries   []phrase
	remaining int
}

type phrase struct {
	data          []byte
	plain, active bool
}

func (b *book) dictionary() (*dictionary, error) {
	if len(b.header) < 120 {
		return nil, ErrCompression
	}
	first, count := be.Uint32(b.header[112:]), be.Uint32(b.header[116:])
	if first <= uint32(b.textCount) || count < 2 || count > 257 || uint64(first)+uint64(count) > uint64(b.firstImage) {
		return nil, ErrCompression
	}
	start := b.offsets[first]
	size := b.offsets[first+count] - start
	if size > maxText {
		return nil, ErrCompression
	}
	raw, err := read(b.r, start, size)
	if err != nil {
		return nil, err
	}
	record := func(i uint32) []byte { return raw[b.offsets[i]-start : b.offsets[i+1]-start] }
	h := record(first)
	if len(h) < 24 || string(h[:4]) != "HUFF" || be.Uint32(h[4:]) != 24 {
		return nil, ErrCompression
	}
	a, z := be.Uint32(h[8:]), be.Uint32(h[12:])
	if a < 24 || z < 24 || uint64(a)+1024 > uint64(len(h)) || uint64(z)+256 > uint64(len(h)) {
		return nil, ErrCompression
	}
	d := &dictionary{remaining: maxText}
	for i := range d.short {
		v := be.Uint32(h[int(a)+4*i:])
		if v&31 == 0 || (v&31 <= 8 && v&128 == 0) {
			return nil, ErrCompression
		}
		d.short[i] = v
	}
	for i := 1; i <= 32; i++ {
		p := h[int(z)+8*(i-1):]
		d.low[i], d.high[i] = be.Uint32(p), be.Uint32(p[4:])
	}
	var total, bits uint32
	for i := first + 1; i < first+count; i++ {
		c := record(i)
		if len(c) < 16 || string(c[:4]) != "CDIC" || be.Uint32(c[4:]) != 16 {
			return nil, ErrCompression
		}
		if i == first+1 {
			total, bits = be.Uint32(c[8:]), be.Uint32(c[12:])
			if total == 0 || total > 1<<16 || bits > 16 || ((total-1)>>bits)+1 != count-1 {
				return nil, ErrCompression
			}
			d.entries = make([]phrase, 0, total)
		}
		if total != be.Uint32(c[8:]) || bits != be.Uint32(c[12:]) {
			return nil, ErrCompression
		}
		c = c[16:]
		n := min(1<<bits, int(total)-len(d.entries))
		if 2*n > len(c) {
			return nil, ErrCompression
		}
		for j := range n {
			pos := int(be.Uint16(c[2*j:]))
			if pos < 2*n || pos+2 > len(c) {
				return nil, ErrCompression
			}
			info := be.Uint16(c[pos:])
			end := pos + 2 + int(info&0x7fff)
			if end > len(c) {
				return nil, ErrCompression
			}
			d.entries = append(d.entries, phrase{data: c[pos+2 : end], plain: info&0x8000 != 0})
		}
	}
	return d, nil
}

func (d *dictionary) decode(dst, src []byte, depth int) ([]byte, error) {
	if depth > 32 {
		return nil, ErrCompression
	}
	// 按高位在前读码。记录尾部不足一个码的位是填充，不跨记录拼接。
	var buf uint64
	var available int
	for available > 0 || len(src) != 0 {
		for available < 32 && len(src) > 0 {
			buf |= uint64(src[0]) << (56 - available)
			src = src[1:]
			available += 8
		}
		code := uint32(buf >> 32)
		v := d.short[code>>24]
		n, top := int(v&31), v>>8
		if v&128 == 0 {
			for n <= 32 && code>>(32-n) < d.low[n] {
				n++
			}
			if n > 32 {
				return nil, ErrCompression
			}
			top = d.high[n]
		}
		if n > available {
			break
		}
		num := top - (code >> (32 - n))
		if num >= uint32(len(d.entries)) {
			return nil, ErrCompression
		}
		buf <<= n
		available -= n
		p := &d.entries[num]
		if !p.plain {
			if p.active {
				return nil, ErrCompression
			}
			p.active = true
			data, err := d.decode(nil, p.data, depth+1)
			if err != nil {
				return nil, err
			}
			p.data, p.plain, p.active = data, true, false
		}
		if len(p.data) == 0 {
			return nil, ErrCompression
		}
		if depth > 0 {
			d.remaining -= len(p.data)
			if d.remaining < 0 {
				return nil, ErrCompression
			}
		} else if len(p.data) > cap(dst)-len(dst) {
			return nil, ErrCompression
		}
		dst = append(dst, p.data...)
	}
	return dst, nil
}
