package server

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tsienwan/aleph/internal/lumibox"
)

func TestEpubText(t *testing.T) {
	files := map[string]string{
		"META-INF/container.xml": `<?xml version="1.0"?><container><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"OEBPS/content.opf": `<package><manifest>
			<item id="c2" href="text/ch%202.xhtml" media-type="application/xhtml+xml"/>
			<item id="c1" href="text/ch1.xhtml" media-type="application/xhtml+xml"/>
			<item id="css" href="s.css" media-type="text/css"/>
			<item id="bad" href="../../etc/passwd" media-type="application/xhtml+xml"/>
		</manifest><spine><itemref idref="c1"/><itemref idref="css"/><itemref idref="bad"/><itemref idref="missing"/><itemref idref="c2"/></spine></package>`,
		"OEBPS/text/ch1.xhtml": `<html><head><title>不要</title><style>p{}</style></head><body><h1>第一章</h1><p>天&nbsp;亮了，
		  他出门。</p><p>　　第二段<br/>换行</p><script>alert(1)</script></body></html>`,
		"OEBPS/text/ch 2.xhtml": `<html><body><h2>第二章 &amp; 尾声</h2><div><p>结束</p></div></body></html>`,
	}
	read := func(inner string) ([]byte, error) {
		if s, ok := files[inner]; ok {
			return []byte(s), nil
		}
		return nil, errors.New("没有")
	}
	got, err := epubText(context.Background(), read, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	want := "第一章\n\n天 亮了， 他出门。\n\n　　第二段\n\n换行\n\n第二章 & 尾声\n\n结束"
	if got != want {
		t.Fatalf("得到 %q\n想要 %q", got, want)
	}
	if strings.Contains(got, "alert") || strings.Contains(got, "不要") {
		t.Fatal("脚本和标题不该出现在正文里")
	}
	if s, _ := epubText(context.Background(), read, 10); len(s) > 10 {
		t.Fatalf("没有按上限截断：%d", len(s))
	}
	if _, err := epubText(context.Background(), func(string) ([]byte, error) { return nil, errors.New("x") }, 100); err == nil {
		t.Fatal("坏的 epub 应该报错")
	}
}

// 不大的 epub 整本取一次就够了，不再逐章向 Lumibox 要。
func TestEpubWholeFile(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="book.opf"/></rootfiles></container>`,
		"book.opf":               `<package><manifest><item id="a" href="a.xhtml" media-type="application/xhtml+xml"/><item id="b" href="b.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="a"/><itemref idref="b"/></spine></package>`,
		"a.xhtml":                `<html><body><p>第一回</p></body></html>`,
		"b.xhtml":                `<html><body><p>第二回</p></body></html>`,
	} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	var whole, inner atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/d/"):
			whole.Add(1)
			w.Write(buf.Bytes())
		default:
			inner.Add(1)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	a := &lb{slots: make(chan struct{}, 1)}
	got, err := a.epubFromLumibox(context.Background(), lumibox.New(srv.URL, "t"), "/书/西游.epub")
	if err != nil {
		t.Fatal(err)
	}
	if got != "第一回\n\n第二回" {
		t.Fatalf("得到 %q", got)
	}
	if whole.Load() != 1 || inner.Load() != 0 {
		t.Fatalf("整本取了 %d 次，逐章要了 %d 次", whole.Load(), inner.Load())
	}
}

// 单独检查密集标签后的正文仍能读到，不需要在总量测试里反复解析同一批标签。
func TestEpubDenseMarkup(t *testing.T) {
	chapter := []byte("<html><body>" + strings.Repeat("<i/>", 1<<18) + "章末</body></html>")
	if got := htmlText(chapter); got != "章末" {
		t.Fatal("大量空标签后的正文应该保留")
	}
}

// TestEpubBomb：书脊把一个没有文字的大章节重复几千次，读到总量上限就停；页面关掉以后也不接着解。
func TestEpubBomb(t *testing.T) {
	// 用注释填满一章，仍然让真实解析器处理全部字节。章节恰好整除上限，能查出多读一章。
	const head, tail = "<html><body><!--", "--></body></html>"
	empty := []byte(head + strings.Repeat("x", (1<<20)-len(head)-len(tail)) + tail)
	n := 0
	read := func(inner string) ([]byte, error) {
		switch inner {
		case "META-INF/container.xml":
			return []byte(`<container><rootfiles><rootfile full-path="b.opf"/></rootfiles></container>`), nil
		case "b.opf":
			return []byte(`<package><manifest><item id="a" href="a.xhtml" media-type="application/xhtml+xml"/></manifest><spine>` + strings.Repeat(`<itemref idref="a"/>`, 2000) + `</spine></package>`), nil
		}
		n++
		return empty, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := epubText(ctx, read, 1<<20); !errors.Is(err, context.Canceled) || n != 0 {
		t.Fatalf("取消之后不该接着读：%v，读了 %d 章", err, n)
	}
	if testing.Short() {
		return
	}
	if _, err := epubText(context.Background(), read, 1<<20); !errors.Is(err, errBadEpub) {
		t.Fatalf("全是空章节的书不应产生正文：%v", err)
	}
	if want := maxEpubTotal / len(empty); n != want {
		t.Fatalf("应该读到总量上限就停，读了 %d 章，期望 %d", n, want)
	}
}
