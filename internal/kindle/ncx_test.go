package kindle

import (
	"bytes"
	"testing"
)

func ncxFixture(split bool) ([]byte, []byte) {
	meta := make([]byte, 192)
	copy(meta, "INDX")
	be.PutUint32(meta[4:], 192)
	be.PutUint32(meta[24:], 1)
	be.PutUint32(meta[36:], 2)
	be.PutUint32(meta[52:], 1)
	be.PutUint32(meta[180:], 192)
	meta = append(meta, "TAGX"...)
	meta = be.AppendUint32(meta, 48)
	meta = be.AppendUint32(meta, 1)
	meta = append(meta, 1, 1, 1, 0, 2, 1, 2, 0, 3, 1, 4, 0, 4, 1, 8, 0,
		21, 1, 16, 0, 22, 1, 32, 0, 23, 1, 64, 0, 6, 2, 128, 0, 0, 0, 0, 1)
	index := func(rows ...[]byte) []byte {
		r := make([]byte, 192)
		copy(r, "INDX")
		be.PutUint32(r[4:], 192)
		be.PutUint32(r[24:], uint32(len(rows)))
		table := []byte("IDXT")
		for _, row := range rows {
			table = be.AppendUint16(table, uint16(len(r)))
			r = append(r, row...)
		}
		be.PutUint32(r[20:], uint32(len(r)))
		return append(r, table...)
	}
	label := func(s string) []byte { return append([]byte{0x80 | byte(len(s))}, s...) }
	first, second := label(" 星\n海\x00 "), label("第一\u202e章")
	// 位置 131 和 512，带父子关系和 KF8 二元位置，两个标题分别位于字符串表的首部和中间。
	a := []byte{2, '0', '0', 0xef, 1, 0x83, 6, 0x80, 0x80, 0x80, 0x81, 0x81, 0x80, 0x80}
	b := []byte{2, '0', '1', 0x9f, 4, 0x80, 0x81}
	body := bytes.Repeat([]byte("文"), 400)
	recs := [][]byte{body, meta}
	if split {
		be.PutUint32(meta[24:], 2)
		be.PutUint32(meta[52:], 2)
		b = append(b, 4, 0, 0x80, 0x81, 0x80, 0x81, 0x82)
		recs = append(recs, index(a), index(b), first, second)
	} else {
		b = append(b, 0x80|byte(len(first)), 0x81, 0x80, 0x81, 0x82)
		recs = append(recs, index(a, b), append(first, second...))
	}
	data, h := fixture(8, 1, len(body), recs...)
	be.PutUint32(h[108:], 0xffffffff)
	be.PutUint32(h[244:], 2)
	return data, h
}

func TestNCX(t *testing.T) {
	for _, split := range []bool{false, true} {
		data, _ := ncxFixture(split)
		r := &counter{Reader: bytes.NewReader(data)}
		b, err := open(r, int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		r.requests, r.read = 0, 0
		got := b.ncx()
		if len(got) != 2 || got[0] != (ncxEntry{"星海", 131, 0}) || got[1] != (ncxEntry{"第一章", 512, 1}) {
			t.Fatalf("目录位置、标题或层级错误 %v", got)
		}
		if r.requests > 2 || r.read != len(data)-int(b.offsets[2]) {
			t.Fatalf("只应读取目录，读取 %d 次 %d 字节", r.requests, r.read)
		}
	}
}

func TestComicNCXChapterPages(t *testing.T) {
	src, _ := ncxFixture(false)
	offset := func(i int) uint32 { return be.Uint32(src[78+8*i:]) }
	meta, index, labels := src[offset(2):offset(3)], src[offset(3):offset(4)], src[offset(4):]

	// 目录指向正文第 131、512 字节，图片紧随其后。多字节文字和倒序引用
	// 能区分正文字节位置、字符数和图片记录顺序。
	body := bytes.Repeat([]byte(" "), 560)
	copy(body, bytes.Repeat([]byte("文"), 43))
	copy(body[132:], `<img src="kindle:embed:0002">`)
	copy(body[513:], `<img src="kindle:embed:0001">`)
	data, h := fixture(8, 1, len(body), body, meta, index, labels, page(1), page(2))
	be.PutUint32(h[108:], 5)
	be.PutUint32(h[244:], 2)
	pages, chapters, err := Comic(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(pages) != 2 || pages[0].Offset <= pages[1].Offset {
		t.Fatalf("漫画页面未按正文排列：%v %v", pages, err)
	}
	if len(chapters) != 2 || chapters[0] != (Chapter{"星海", 1, 0}) || chapters[1] != (Chapter{"第一章", 2, 1}) {
		t.Fatalf("目录未映射到对应页码和层级：%v", chapters)
	}
}

func TestNCXInvalid(t *testing.T) {
	for _, tc := range []struct {
		name string
		idx  int
		edit func([]byte)
	}{
		{"无目录", 0, func(h []byte) { be.PutUint32(h[244:], 0xffffffff) }},
		{"元记录头越界", 2, func(h []byte) { be.PutUint32(h[4:], 0xffffffff) }},
		{"总项数过多", 2, func(h []byte) { be.PutUint32(h[36:], 4097) }},
		{"目录记录数越界", 2, func(h []byte) { be.PutUint32(h[24:], 0xffffffff) }},
		{"标签表越界", 2, func(h []byte) { be.PutUint32(h[180:], 0xffffffff) }},
		{"标签长度越界", 2, func(h []byte) { be.PutUint32(h[196:], 0xffffffff) }},
		{"位置表越界", 3, func(h []byte) { be.PutUint32(h[20:], 0xffffffff) }},
		{"条目偏移倒序", 3, func(h []byte) { be.PutUint16(h[be.Uint32(h[20:])+6:], 0) }},
		{"键长越界", 3, func(h []byte) { h[192] = 255 }},
		{"正文位置越界", 3, func(h []byte) { h[196] = 127 }},
		{"位置溢出", 3, func(h []byte) { copy(h[196:], []byte{16, 0, 0, 0, 0x80}) }},
		{"标题位置越界", 3, func(h []byte) { h[200] = 0xff }},
		{"标题长度越界", 4, func(h []byte) { h[0] = 0xff }},
		{"标题编码损坏", 4, func(h []byte) { h[1] = 0xff }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, _ := ncxFixture(false)
			tc.edit(data[be.Uint32(data[78+8*tc.idx:]):])
			b, err := open(bytes.NewReader(data), int64(len(data)))
			if err != nil || b.ncx() != nil {
				t.Fatalf("应忽略异常目录 %v", err)
			}
			if text, err := Text(bytes.NewReader(data), int64(len(data))); err != nil || len(text) != b.textSize {
				t.Fatalf("目录异常影响正文 %v", err)
			}
		})
	}
}

func TestNCXReadBudget(t *testing.T) {
	data, _ := ncxFixture(false)
	r := &counter{Reader: bytes.NewReader(data)}
	b, err := open(r, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	r.requests, r.read = 0, 0
	b.offsets[len(b.offsets)-1] += 1 << 20
	if b.ncx() != nil || r.requests != 1 || r.read > 64<<10 {
		t.Fatal("不应读取超限目录")
	}
	r.requests, r.read = 0, 0
	b.offsets[3] += 64 << 10
	if b.ncx() != nil || r.requests != 0 {
		t.Fatal("不应读取超限元记录")
	}
}
