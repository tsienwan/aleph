package kindle

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// 仅用自造记录测试，图片由简单的标识和占位字节组成。
func fixture(version uint32, compression uint16, textSize int, records ...[]byte) ([]byte, []byte) {
	count := len(records) + 1
	start := 80 + 8*count
	data := make([]byte, start+320)
	copy(data[60:], "BOOKMOBI")
	be.PutUint16(data[76:], uint16(count))
	be.PutUint32(data[78:], uint32(start))
	h := data[start:]
	be.PutUint16(h, compression)
	be.PutUint32(h[4:], uint32(textSize))
	be.PutUint16(h[8:], 1)
	be.PutUint16(h[10:], 4096)
	copy(h[16:], "MOBI")
	be.PutUint32(h[20:], 264)
	be.PutUint32(h[28:], 65001)
	be.PutUint32(h[36:], version)
	be.PutUint32(h[108:], 2)
	be.PutUint32(h[168:], 0xffffffff)
	for i, rec := range records {
		be.PutUint32(data[86+i*8:], uint32(len(data)))
		data = append(data, rec...)
	}
	return data, data[start : start+320]
}

func thumbnail(h []byte, idx uint32) {
	be.PutUint32(h[128:], 0x40)
	copy(h[280:], "EXTH")
	be.PutUint32(h[284:], 24)
	be.PutUint32(h[288:], 1)
	be.PutUint32(h[292:], 202)
	be.PutUint32(h[296:], 12)
	be.PutUint32(h[300:], idx)
}

func page(n byte) []byte {
	return append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{n}, 512)...)
}

type counter struct {
	*bytes.Reader
	requests, read int
}

func (c *counter) ReadAt(dst []byte, pos int64) (int, error) {
	c.requests++
	c.read += len(dst)
	return c.Reader.ReadAt(dst, pos)
}

func TestSplitKF8Boundary(t *testing.T) {
	data, h := nestedHUFF()
	thumbnail(h, 7)
	be.PutUint32(h[292:], 121)
	if pages, err := Index(bytes.NewReader(data), int64(len(data))); err != nil || len(pages) != 2 {
		t.Fatalf("独立 KF8 的旧边界指向图片，得到 %d 页，错误 %v", len(pages), err)
	}
	copy(data[len(data)-len(page(2)):], "not an image")
	if _, err := Index(bytes.NewReader(data), int64(len(data))); err != ErrHybrid {
		t.Fatalf("不能忽略未经核实的边界 %v", err)
	}
}

func TestOrderedPages(t *testing.T) {
	body := []byte("<html><head><style>abc</style></head><body><!-- <img recindex=99> -->" +
		"<svg><image xlink:href=\"kindle:embed:0003?mime=image/png\"/></svg>" +
		"<img src='kindle:embed:0001'><img recindex=02><img recindex=3></body></html>")
	data, h := fixture(8, 1, len(body), body, page(1), page(2), page(3))
	thumbnail(h, 1)
	r := &counter{Reader: bytes.NewReader(data)}
	pages, err := Index(r, int64(len(data)))
	if err != nil || len(pages) != 2 || r.requests != 4 || r.read > len(data)-3*len(page(1)) {
		t.Fatalf("页面 %v 错误 %v 请求 %d 读取 %d", pages, err, r.requests, r.read)
	}
	for i, want := range []byte{3, 1} {
		p := pages[i]
		if !bytes.Equal(data[p.Offset:p.Offset+p.Size], page(want)) {
			t.Errorf("第 %d 页顺序或边界错误", i+1)
		}
	}
}

func TestDistantImages(t *testing.T) {
	var html strings.Builder
	recs := [][]byte{nil}
	for j := 1; j <= 300; j++ {
		fmt.Fprintf(&html, "<IMG RECINDEX='%05d'>", 301-j)
		recs = append(recs, page(byte(j)))
	}
	recs[0] = []byte(html.String())
	data, _ := fixture(6, 2, html.Len(), recs...)
	r := &counter{Reader: bytes.NewReader(data)}
	pages, err := Index(r, int64(len(data)))
	if err != nil || len(pages) != 300 || r.requests != 4 || pages[0].Offset < pages[299].Offset {
		t.Fatalf("记录顺序或远端读取次数错误 %d %d %v", len(pages), r.requests, err)
	}
	body := []byte("<img src=\"kindle:embed:000V\">")
	recs[0] = body
	data, _ = fixture(8, 1, len(body), recs...)
	pages, err = Index(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(pages) != 1 || data[pages[0].Offset+9] != 31 {
		t.Fatal("未识别三十二进制图片编号")
	}
}

func TestRecordFallback(t *testing.T) {
	body := []byte("text")
	for _, compression := range []uint16{1, 2} {
		data, h := fixture(8, compression, len(body), body, page(1), page(2), page(3), []byte("FLIS 尾部控制记录"))
		be.PutUint32(h[200:], 5)
		thumbnail(h, 0)
		r := &counter{Reader: bytes.NewReader(data)}
		pages, err := Index(r, int64(len(data)))
		if err != nil || len(pages) != 2 || pages[0].Ext != "png" || data[pages[0].Offset+9] != 2 || r.requests > 5 {
			t.Errorf("回退错误 %v %v", pages, err)
		}
	}
}

func TestRecordFallbackFiltersResources(t *testing.T) {
	body := []byte("text")
	font := []byte("FONT 只是字体记录")
	data, _ := fixture(8, 1, len(body), body, font, page(2), font, page(1))
	r := &counter{Reader: bytes.NewReader(data)}
	pages, err := Index(r, int64(len(data)))
	if err != nil || len(pages) != 2 || data[pages[0].Offset+9] != 2 || data[pages[1].Offset+9] != 1 || r.requests > 5 {
		t.Fatalf("字体混排 %v %v，读取 %d 次", pages, err, r.requests)
	}
	data, _ = fixture(8, 1, len(body), body, page(1), []byte("未知资源记录"), page(2))
	if _, err := Index(bytes.NewReader(data), int64(len(data))); err != ErrUnsupported {
		t.Fatalf("不能把未知类型当图片 %v", err)
	}
	large := append(page(1), make([]byte, 64<<10)...)
	data, _ = fixture(8, 1, len(body), body, large, font, page(2), large, page(3))
	r = &counter{Reader: bytes.NewReader(data)}
	pages, err = Index(r, int64(len(data)))
	if err != nil || len(pages) != 4 || data[pages[3].Offset+9] != 3 || r.requests != 7 || r.read > 2048 {
		t.Fatalf("跨窗口剔除字体 %v %v，读取 %d 次 %d 字节", pages, err, r.requests, r.read)
	}
	// 正文没有图片引用，无法在有限次读取内确认记录类型，不能为每张图发一次请求。
	recs := [][]byte{body}
	for range 32 {
		recs = append(recs, large)
	}
	data, _ = fixture(8, 1, len(body), recs...)
	r = &counter{Reader: bytes.NewReader(data)}
	if pages, err := Index(r, int64(len(data))); err != ErrUnsupported || len(pages) != 0 || r.requests != 4 {
		t.Fatalf("不能猜测无引用大书的页数 %d %v，读取 %d 次", len(pages), err, r.requests)
	}
}

func flowFixture(flows ...string) ([]byte, []byte) {
	fdst := be.AppendUint32([]byte("FDST"), 12)
	fdst = be.AppendUint32(fdst, uint32(len(flows)))
	var combo []byte
	for _, s := range flows {
		fdst = be.AppendUint32(fdst, uint32(len(combo)))
		combo = append(combo, s...)
		fdst = be.AppendUint32(fdst, uint32(len(combo)))
	}
	data, h := fixture(8, 1, len(combo), combo, page(1), page(2), page(3), page(4), fdst)
	be.PutUint32(h[192:], 6)
	be.PutUint32(h[196:], uint32(len(flows)))
	return data, data[len(data)-len(fdst):]
}

func TestSVGFlows(t *testing.T) {
	main := "<p>书名</p><img src='kindle:embed:0001'>" +
		"<img src='kindle:flow:0003?mime=image/svg+xml'>" +
		"<object data='kindle:flow:0001'></object><img src='kindle:flow:0003'>"
	data, _ := flowFixture(main, "<svg><image href='kindle:embed:0002'/></svg>",
		"<svg><image href='kindle:embed:0004'/></svg>",
		"<svg><title>插图</title><image xlink:href='kindle:embed:0003?mime=image/png'/></svg>")
	r := &counter{Reader: bytes.NewReader(data)}
	pages, err := Index(r, int64(len(data)))
	if err != nil || len(pages) != 3 || r.requests != 5 || r.read > len(data)-4*len(page(1)) {
		t.Fatalf("混合引用 %v %v，读取 %d 次 %d 字节", pages, err, r.requests, r.read)
	}
	for i, want := range []byte{1, 3, 2} {
		if data[pages[i].Offset+9] != want {
			t.Fatalf("附加流顺序错误 %v", pages)
		}
	}
	if text, err := Text(bytes.NewReader(data), int64(len(data))); err != nil || text != "书名" {
		t.Fatalf("正文混入附加流 %q %v", text, err)
	}
}

func TestInvalidSVGFlows(t *testing.T) {
	main := "<img src='kindle:embed:0001'><img src='kindle:flow:0001'>"
	for _, secondary := range []string{
		"无图片", "<svg><image href='kindle:flow:0001'/></svg>", "<svg><image href='kindle:embed:0005'/></svg>",
	} {
		data, _ := flowFixture(main, secondary)
		if pages, err := Index(bytes.NewReader(data), int64(len(data))); err == nil || len(pages) > 0 {
			t.Fatalf("不能只返回封面 %v %v", pages, err)
		}
	}
	for _, bad := range []string{"0000", "0002", "XYZ"} {
		data, _ := flowFixture(strings.Replace(main, "flow:0001", "flow:"+bad, 1), "<svg/>")
		if _, err := Index(bytes.NewReader(data), int64(len(data))); err != ErrInvalid {
			t.Fatalf("流编号 %s 未拒绝 %v", bad, err)
		}
	}
	for _, field := range []int{20, 24} {
		data, fdst := flowFixture(main, "<svg><image href='kindle:embed:0002'/></svg>")
		be.PutUint32(fdst[field:], 1)
		if _, err := Index(bytes.NewReader(data), int64(len(data))); err != ErrInvalid {
			t.Fatalf("流边界异常 %d %v", field, err)
		}
	}
}

func TestMultibyteTrailer(t *testing.T) {
	// 乙的第一个字节在第一条记录，后两个字节既出现在跨界副本也出现在第二条记录。
	// 另有两段附加数据，其中一段长度 129，反向变长编码需读取两个字节。
	body := []byte("<p>甲乙</p><img recindex=2><img recindex=1>")
	cut := len("<p>甲") + 1
	for _, compression := range []uint16{1, 2} {
		encode := func(src []byte) []byte {
			if compression == 1 {
				return bytes.Clone(src)
			}
			var dst []byte
			for len(src) > 0 {
				n := min(8, len(src))
				dst = append(dst, byte(n))
				dst = append(dst, src[:n]...)
				src = src[n:]
			}
			return dst
		}
		part1 := append(encode(body[:cut]), body[cut], body[cut+1], 2)
		part1 = append(part1, make([]byte, 127)...)
		part1 = append(part1, 0x81, 0x01, 0x81)
		part2 := append(encode(body[cut:]), 0, 0x81, 0x81)
		data, h := fixture(8, compression, len(body), part1, part2, page(1), page(2))
		be.PutUint16(h[8:], 2)
		be.PutUint32(h[108:], 3)
		be.PutUint16(h[242:], 7)
		text, err := Text(bytes.NewReader(data), int64(len(data)))
		if err != nil || text != "甲乙" {
			t.Errorf("跨块正文 %d %q %v", compression, text, err)
		}
		pages, err := Index(bytes.NewReader(data), int64(len(data)))
		if err != nil || len(pages) != 2 || pages[0].Offset <= pages[1].Offset {
			t.Errorf("跨块索引 %d %v %v", compression, pages, err)
		}
	}
	for _, bad := range [][]byte{{}, {0x00}, {0x80}, {0x82}, {0xff, 0xff, 0xff, 0xff, 0xff}} {
		if _, err := stripTrailer(bad, 7); err != ErrInvalid {
			t.Errorf("接受了畸形附加数据 %x", bad)
		}
	}
}

func TestHybridBoundary(t *testing.T) {
	body := []byte("<p>旧版</p>")
	data, h := fixture(6, 1, len(body), body, page(1), []byte("BOUNDARY"), make([]byte, 280))
	thumbnail(h, 4)
	be.PutUint32(h[292:], 121)
	if _, err := Format(bytes.NewReader(data), int64(len(data))); err != ErrHybrid {
		t.Errorf("未拒绝双头容器 %v", err)
	}
	if _, err := Text(bytes.NewReader(data), int64(len(data))); err != ErrHybrid {
		t.Errorf("不应回退到第一段正文 %v", err)
	}
	be.PutUint32(h[128:], 0)
	if _, err := Index(bytes.NewReader(data), int64(len(data))); err != ErrHybrid {
		t.Errorf("漏掉无 EXTH 的双头书 %v", err)
	}
	// 单卷中可能保留无效值作为占位。
	data, h = fixture(6, 1, len(body), body, page(1))
	thumbnail(h, 0xffffffff)
	be.PutUint32(h[292:], 121)
	if text, err := Text(bytes.NewReader(data), int64(len(data))); err != nil || text != "旧版" {
		t.Errorf("误判单卷 %q %v", text, err)
	}
}

func TestText(t *testing.T) {
	body := []byte("<html><head><title>书名</title></head><body><p>甲 &amp; 乙</p><script>alert()</script><p>下一节</p></body></html>")
	combo := append(bytes.Clone(body), []byte("p {color:red}")...)
	fdst := []byte("FDST\x00\x00\x00\x0c\x00\x00\x00\x02\x00\x00\x00\x00")
	fdst = be.AppendUint32(fdst, uint32(len(body)))
	fdst = be.AppendUint32(fdst, uint32(len(body)))
	fdst = be.AppendUint32(fdst, uint32(len(combo)))
	data, h := fixture(8, 1, len(combo), combo, page(1), fdst)
	be.PutUint32(h[192:], 3)
	be.PutUint32(h[196:], 2)
	text, err := Text(bytes.NewReader(data), int64(len(data)))
	if err != nil || text != "甲 & 乙\n下一节" {
		t.Fatalf("正文 %q 错误 %v", text, err)
	}
	data, h = fixture(6, 2, 11, []byte{'a', 'b', 'c', 0x80, 0x18, 0xc1, 3, 'x', 'y', 'z', 0, 1, 0x82})
	be.PutUint16(h[242:], 3)
	text, err = Text(bytes.NewReader(data), int64(len(data)))
	if err != nil || text != "abcabc Axyz" {
		t.Fatalf("解压结果 %q 错误 %v", text, err)
	}
}

func TestReject(t *testing.T) {
	body := []byte("<img recindex=1>")
	for _, tc := range []struct {
		name   string
		change func([]byte, []byte)
		want   error
	}{
		{"Palm 加密", func(_, h []byte) { h[13] = 1 }, ErrEncrypted},
		{"DRM", func(_, h []byte) { h[175] = 1 }, ErrEncrypted},
		{"截断", func(data, _ []byte) { be.PutUint32(data[94:], uint32(len(data))) }, ErrInvalid},
		{"记录重叠", func(data, _ []byte) { copy(data[94:98], data[86:90]) }, ErrInvalid},
		{"位置错误", func(_, h []byte) { be.PutUint32(h[108:], 1) }, ErrInvalid},
		{"头超长", func(_, h []byte) { be.PutUint32(h[20:], 0xffffffff) }, ErrInvalid},
		{"损坏元数据", func(_, h []byte) { thumbnail(h, 0); h[296] = 1 }, ErrInvalid},
		{"混合版本", func(_, h []byte) { thumbnail(h, 0); be.PutUint32(h[292:], 121) }, ErrHybrid},
		{"HUFF/CDIC", func(_, h []byte) { be.PutUint16(h, 17480) }, ErrCompression},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, h := fixture(8, 1, len(body), body, page(1))
			tc.change(data, h)
			if _, err := Index(bytes.NewReader(data), int64(len(data))); err != tc.want {
				t.Errorf("索引未拒绝 %v", err)
			}
			if _, err := Text(bytes.NewReader(data), int64(len(data))); err != tc.want {
				t.Errorf("正文未拒绝 %v", err)
			}
		})
	}
	for _, bad := range [][]byte{{1}, {0x80, 0}, {0x80, 0x08}, {0xc0}} {
		data, _ := fixture(8, 2, 1, bad)
		if _, err := Text(bytes.NewReader(data), int64(len(data))); err != ErrInvalid {
			t.Errorf("越界正文 %v", bad)
		}
	}
	for _, bad := range []string{"<img src='kindle:embed:0000'>", "<img recindex=65535>", "<img recindex=2>"} {
		data, _ := fixture(8, 1, len(bad), []byte(bad), page(1))
		if _, err := Index(bytes.NewReader(data), int64(len(data))); err != ErrInvalid {
			t.Errorf("越界引用 %s", bad)
		}
	}
}
