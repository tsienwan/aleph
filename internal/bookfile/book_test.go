package bookfile

import (
	"archive/zip"
	"bytes"
	"hash/crc32"
	"image"
	"image/png"
	"io/fs"
	"testing"
)

func expect(t *testing.T, format string, data []byte, want bool) {
	t.Helper()
	got := Check(bytes.NewReader(data), int64(len(data)), format) == nil
	if got != want {
		t.Fatalf("%s (%d 字节) 核对结果 %v，期望 %v", format, len(data), got, want)
	}
}

func fakeMobi(version uint32) []byte {
	data := make([]byte, 512)
	copy(data[60:], "BOOKMOBI")
	be.PutUint16(data[76:], 3)
	be.PutUint32(data[78:], 104)
	be.PutUint32(data[86:], 400)
	be.PutUint32(data[94:], 411)
	rec := data[104:400]
	be.PutUint16(rec, 1)
	be.PutUint32(rec[4:], 11)
	be.PutUint16(rec[8:], 1)
	be.PutUint16(rec[10:], 4096)
	copy(rec[16:], "MOBI")
	be.PutUint32(rec[20:], 264)
	be.PutUint32(rec[36:], version)
	be.PutUint32(rec[108:], 2)
	be.PutUint32(rec[168:], 0xffffffff)
	copy(data[400:], "<p>Test</p>")
	return data
}

func TestSingle(t *testing.T) {
	pdf := []byte("%PDF-1.6\n1 0 obj\n<<>>\nendobj\nstartxref\n9\n%%EOF\n")
	djvu := []byte("AT&TFORM\x00\x00\x00\x16DJVUINFO\x00\x00\x00\x0a1234567890")
	expect(t, "djvu", djvu, true)
	expect(t, "djvu", djvu[:24], false)
	expect(t, "pdf", pdf, true)
	expect(t, "pdf", pdf[:20], false)
	expect(t, "pdf", []byte("%PDF-1.5\nstartxref\n9999\n%%EOF"), false)
	expect(t, "txt", []byte("\ufeff\n书名\n第一章\n"), true)
	expect(t, "txt", append(bytes.Repeat([]byte("a"), 8191), []byte("中文")...), true)
	expect(t, "fb2", []byte("<?xml version=\"1.0\"?><FictionBook><body><p>正文</p></body></FictionBook>"), true)
	expect(t, "fb2", []byte("<FictionBook><body>"), false)
	expect(t, "fb2", []byte("<!DOCTYPE x><FictionBook><body/></FictionBook>"), false)
	expect(t, "fb2", bytes.Join([][]byte{[]byte("<FictionBook "), bytes.Repeat([]byte("a='x' "), 20000), []byte("><body/></FictionBook>")}, nil), false)
	expect(t, "azw3", fakeMobi(8), true)
	expect(t, "azw3", fakeMobi(6), false)
	expect(t, "mobi", fakeMobi(6), true)
	for _, change := range []func([]byte){
		func(p []byte) { p[117] = 1 },
		func(p []byte) { p[60] = 0 },
		func(p []byte) { be.PutUint32(p[86:], 104) },
		func(p []byte) { be.PutUint32(p[94:], 600) },
		func(p []byte) { be.PutUint32(p[124:], 1024) },
	} {
		p := fakeMobi(8)
		change(p)
		expect(t, "azw3", p, false)
	}
	for _, s := range []string{"\x00", "  ", "\ufeff  <html>登录</html>", "MZsomething", "[1]", "{\"error\":1}", "文本\x80", "#!/bin/sh"} {
		expect(t, "txt", []byte(s), false)
	}
	for _, format := range []string{"pdf", "epub", "txt", "azw3", "mobi", "cbz", "cbr", "zip", "fb2", "djvu"} {
		if !Supported(format) {
			t.Errorf("缺少 %s", format)
		}
		for _, bad := range []string{"", "<html>请登录</html>", "MZ\x00", "PK\x03\x04", "\x7fELF"} {
			expect(t, format, []byte(bad), false)
		}
	}
	if Supported(".txt") || Supported("PDF") || Supported("exe") || Check(nil, 10, "pdf") == nil ||
		Check(bytes.NewReader(nil), maxBytes+1, "pdf") == nil {
		t.Error("未拒绝无效输入")
	}
}

type member struct {
	name string
	data []byte
}

func testZip(t *testing.T, files ...member) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, m := range files {
		h := &zip.FileHeader{Name: m.name, Method: zip.Store}
		if m.name == "link.jpg" {
			h.SetMode(fs.ModeSymlink | 0777)
		}
		if m.name == "compressed.txt" {
			h.Method = zip.Deflate
		}
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(m.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func testPNG(t *testing.T) []byte {
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestArchives(t *testing.T) {
	pic := testPNG(t)
	image1 := member{"第一卷/01.png", pic}
	cb := testZip(t, member{"第一卷/", nil}, image1, member{"ComicInfo.xml", []byte("<ComicInfo/>")})
	expect(t, "cbz", cb, true)
	expect(t, "zip", cb, true)
	expect(t, "epub", cb, false)
	book := member{"compressed.txt", []byte("正文")}
	expect(t, "zip", testZip(t, book, member{"2.cbz", cb}), true)
	expect(t, "cbz", testZip(t, book), false)
	expect(t, "zip", testZip(t, member{"book.zip", cb}), false)
	ep := testZip(t, member{"mimetype", []byte("application/epub+zip")},
		member{"META-INF/container.xml", []byte("<container><rootfiles><rootfile full-path=\"book.opf\"/></rootfiles></container>")},
		member{"book.opf", []byte("<package/>")}, member{"chapter.xhtml", []byte("<html/>")}, image1)
	expect(t, "epub", ep, true)
	expect(t, "zip", ep, true)
	expect(t, "cbz", ep, false)
	for _, name := range []string{"../x.png", "./x.png", "/x.png", "a//b.png", "C:x.png", "dir\\a.png", "link.jpg",
		"aux.png", "dir. /x.png", "a\u202ex.png", "第一卷/01.PNG", "第一卷/01.png/x.png", "x.exe", "x.sh", "x.xml"} {
		t.Run(name, func(t *testing.T) { expect(t, "zip", testZip(t, image1, member{name, pic}), false) })
	}
	expect(t, "cbz", testZip(t, member{"a.jpg", []byte("<html>登录已过期</html>")}), false)
	expect(t, "zip", testZip(t, member{"a.pdf", []byte("<!doctype html>")}), false)
	expect(t, "zip", testZip(t, member{"compressed.txt", bytes.Repeat([]byte("a"), 5<<20)}), false)
	for _, change := range []func([]byte, int){
		func(b []byte, i int) { b[30] = '.' },
		func(b []byte, i int) { b[6] |= 1; b[i+8] |= 1 },
		func(b []byte, i int) { b[bytes.Index(b, pic)+20] ^= 1 },
		func(b []byte, i int) { le.PutUint16(b[len(b)-12:], 65535) },
		func(b []byte, i int) { le.PutUint32(b[len(b)-10:], 0xffffffff) },
		func(b []byte, i int) { le.PutUint32(b[i+42:], 1) },
	} {
		z := testZip(t, image1)
		change(z, bytes.Index(z, []byte("PK\x01\x02")))
		expect(t, "cbz", z, false)
	}
}

func testRAR(name string, pic []byte, v5 bool) []byte {
	h := []byte("Rar!\x1a\x07\x00")
	if v5 {
		h[6] = 1
		h = append(h, 0)
		block := func(body []byte) {
			encoded := append([]byte{byte(len(body))}, body...)
			h = le.AppendUint32(h, crc32.ChecksumIEEE(encoded))
			h = append(h, encoded...)
		}
		block([]byte{1, 0, 0})
		file := []byte{2, 2, byte(len(pic)), 4, byte(len(pic)), 32}
		file = le.AppendUint32(file, crc32.ChecksumIEEE(pic))
		file = append(file, 0, 0, byte(len(name)))
		block(append(file, name...))
		h = append(h, pic...)
		block([]byte{5, 0, 0})
	} else {
		block := func(b []byte) {
			le.PutUint16(b[5:], uint16(len(b)))
			le.PutUint16(b, uint16(crc32.ChecksumIEEE(b[2:])))
			h = append(h, b...)
		}
		main := make([]byte, 13)
		main[2] = 0x73
		block(main)
		file := make([]byte, 32)
		file[2], file[4], file[15], file[24], file[25], file[26], file[28] = 0x74, 0x80, 2, 20, 0x30, byte(len(name)), 32
		le.PutUint32(file[7:], uint32(len(pic)))
		le.PutUint32(file[11:], uint32(len(pic)))
		le.PutUint32(file[16:], crc32.ChecksumIEEE(pic))
		block(append(file, name...))
		h = append(h, pic...)
		block([]byte{0, 0, 0x7b, 0, 0x40, 0, 0})
	}
	return h
}

func TestCBR(t *testing.T) {
	for _, v5 := range []bool{false, true} {
		pic := testPNG(t)
		archive := testRAR("1.png", pic, v5)
		expect(t, "cbr", archive, true)
		expect(t, "cbr", archive[:len(archive)-1], false)
		expect(t, "cbr", testRAR("../bad.png", pic, v5), false)
		expect(t, "cbr", testRAR("bad.exe", pic, v5), false)
		archive[bytes.Index(archive, pic)+17] ^= 1
		expect(t, "cbr", archive, false)
	}
}

func TestIOError(t *testing.T) {
	if Check(bytes.NewReader([]byte("%PDF-1.6\n")), 8192, "pdf") == nil {
		t.Error("读失败却通过")
	}
}
