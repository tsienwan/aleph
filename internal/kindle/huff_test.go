package kindle

import (
	"bytes"
	"testing"
)

// 自造八位码表。0xff 对应第 0 项，0xfe 对应第 1 项，依此类推。
func testHUFF() []byte {
	const base = 24 + 256*4
	h := make([]byte, base+64*4)
	copy(h, "HUFF")
	be.PutUint32(h[4:], 24)
	be.PutUint32(h[8:], 24)
	be.PutUint32(h[12:], base)
	for i := range 256 {
		be.PutUint32(h[24+i*4:], 255<<8|0x80|8)
	}
	be.PutUint32(h[base+7*8+4:], 255)
	return h
}

type testPhrase struct {
	data string
	raw  bool
}

// 每个词典容纳两项。偏移相对第 16 字节，长度的最高位表示原文。
func testCDIC(total uint32, phrases ...testPhrase) []byte {
	h := make([]byte, 16+2*len(phrases))
	copy(h, "CDIC")
	be.PutUint32(h[4:], 16)
	be.PutUint32(h[8:], total)
	be.PutUint32(h[12:], 1)
	for i, p := range phrases {
		be.PutUint16(h[16+2*i:], uint16(len(h)-16))
		n := uint16(len(p.data))
		if p.raw {
			n |= 0x8000
		}
		h = be.AppendUint16(h, n)
		h = append(h, p.data...)
	}
	return h
}

func nestedHUFF() ([]byte, []byte) {
	const title = "<p>星海</p>"
	const images = "<img recindex=2><img recindex=1>"
	// 词条 3 → 1、0，词条 1 → 0、2。先读词条 3，再从下条正文复用 1。
	first := testCDIC(4, testPhrase{title, true}, testPhrase{"\xff\xfd", false})
	second := testCDIC(4, testPhrase{images, true}, testPhrase{"\xfe\xff", false})
	raw := title + images + title + images + title + images
	data, h := fixture(8, 17480, len(raw), []byte{0xfc, 0x81}, []byte{0xfd, 0xfe, 0x81},
		testHUFF(), first, second, page(1), page(2))
	be.PutUint16(h[8:], 2)
	be.PutUint32(h[108:], 6)
	be.PutUint32(h[112:], 3)
	be.PutUint32(h[116:], 3)
	be.PutUint16(h[242:], 2) // 两条正文末尾均有一字节附加数据。
	return data, h
}

func TestHUFFNested(t *testing.T) {
	data, _ := nestedHUFF()
	r := &counter{Reader: bytes.NewReader(data)}
	pages, err := Index(r, int64(len(data)))
	if err != nil || len(pages) != 2 || data[pages[0].Offset+9] != 2 || data[pages[1].Offset+9] != 1 {
		t.Fatalf("跨词典图片顺序错误 %v %v", pages, err)
	}
	if r.requests > 5 || r.read > len(data)-2*len(page(1)) {
		t.Fatalf("应合并读词典且不预读图片，读取 %d 次 %d 字节", r.requests, r.read)
	}
	if text, err := Text(bytes.NewReader(data), int64(len(data))); err != nil || text != "星海\n星海\n星海" {
		t.Fatalf("跨词典正文 %q %v", text, err)
	}
}

func TestHUFFLongCodes(t *testing.T) {
	huff := testHUFF()
	// 前八位全是 1 时改查次表。9 位的 0x1ff 对应 0，10 位的 0x3fd 对应 1。
	be.PutUint32(huff[24+255*4:], 9)
	table := huff[be.Uint32(huff[12:]):]
	be.PutUint32(table[8*8:], 0x1ff)
	be.PutUint32(table[8*8+4:], 0x1ff)
	be.PutUint32(table[9*8:], 0x3fd)
	be.PutUint32(table[9*8+4:], 0x3fe)
	// 9 + 10 + 9 位，末尾四位补零，不应额外解出词条。
	bits := be.AppendUint32(nil, 0x1ff<<23|0x3fd<<13|0x1ff<<4)
	const illustration = "<img recindex=2>"
	dict := testCDIC(2, testPhrase{"云", true}, testPhrase{illustration, true})
	data, h := fixture(6, 17480, len("云"+illustration+"云"), bits, huff, dict, page(1), page(2))
	be.PutUint32(h[108:], 4)
	be.PutUint32(h[112:], 2)
	be.PutUint32(h[116:], 2)
	if text, err := Text(bytes.NewReader(data), int64(len(data))); err != nil || text != "云云" {
		t.Fatalf("长码正文 %q %v", text, err)
	}
	if pages, err := Index(bytes.NewReader(data), int64(len(data))); err != nil || len(pages) != 1 || data[pages[0].Offset+9] != 2 {
		t.Fatalf("长码索引 %v %v", pages, err)
	}
}

func TestHUFFReject(t *testing.T) {
	for _, tc := range []struct {
		name   string
		record int
		change func([]byte)
	}{
		{"词典超出记录表", 0, func(h []byte) { be.PutUint32(h[112:], 0xfffffffe) }},
		{"缺第二词典", 0, func(h []byte) { be.PutUint32(h[116:], 2) }},
		{"正文长度不足", 0, func(h []byte) { be.PutUint32(h[4:], be.Uint32(h[4:])-1) }},
		{"正文长度超出", 0, func(h []byte) { be.PutUint32(h[4:], be.Uint32(h[4:])+1) }},
		{"词条编号越界", 1, func(h []byte) { h[0] = 0xfb }},
		{"码表标记", 3, func(h []byte) { h[0] = 'X' }},
		{"前缀表越界", 3, func(h []byte) { be.PutUint32(h[8:], 0xfffffffc) }},
		{"长码表越界", 3, func(h []byte) { be.PutUint32(h[12:], 0xffffffff) }},
		{"零码长", 3, func(h []byte) { be.PutUint32(h[24+252*4:], 0xff80) }},
		{"词典标记", 4, func(h []byte) { h[0] = 'X' }},
		{"词典容量越界", 4, func(h []byte) { be.PutUint32(h[12:], 64) }},
		{"词条偏移越界", 4, func(h []byte) { be.PutUint16(h[16:], 0xffff) }},
		{"词条与偏移表重叠", 4, func(h []byte) { be.PutUint16(h[16:], 0) }},
		{"词条长度越界", 4, func(h []byte) { be.PutUint16(h[20:], 0xffff) }},
		{"空压缩词条", 4, func(h []byte) { be.PutUint16(h[20:], 0) }},
		{"词典总项数不一致", 5, func(h []byte) { be.PutUint32(h[8:], 3) }},
		{"直接自引", 5, func(h []byte) { h[18+be.Uint16(h[18:])] = 0xfc }},
		{"跨词典循环", 4, func(h []byte) { h[18+be.Uint16(h[18:])] = 0xfc }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, _ := nestedHUFF()
			tc.change(data[be.Uint32(data[78+tc.record*8:]):])
			if text, err := Text(bytes.NewReader(data), int64(len(data))); err == nil || text != "" {
				t.Errorf("不应输出损坏的正文 %q %v", text, err)
			}
			if pages, err := Index(bytes.NewReader(data), int64(len(data))); err == nil || len(pages) != 0 {
				t.Errorf("不应回退到原始图像顺序 %v %v", pages, err)
			}
		})
	}
}
