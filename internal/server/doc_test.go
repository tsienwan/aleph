package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

// pdfHarness 连上一个漫画库和一个小说库：漫画库里有一个装着 PDF 的系列文件夹，小说库里直接放着一本 PDF。
func pdfHarness(t *testing.T) *harness {
	lists := map[string]string{
		"/漫画":    `[{"name":"画册","is_dir":true}]`,
		"/漫画/画册": `[{"name":"第01卷.pdf","size":12},{"name":"第02卷.cbz","size":9},{"name":"说明.txt","size":3}]`,
		"/小说":    `[{"name":"手册.pdf","size":12},{"name":"西遊記.txt","size":9}]`,
	}
	const body = "%PDF-1.7 abc"
	lb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/api/v1/token":
			w.Write([]byte(`{"user":{"id":1,"name":"tester"},"paths":["/"],"read_only":true}`))
		case r.URL.Path == "/api/v1/fs/list":
			items, ok := lists[r.URL.Query().Get("path")]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				w.Write([]byte(`{"error":{"code":"not_found","message":"目录不存在"}}`))
				return
			}
			w.Write([]byte(`{"items":` + items + `}`))
		case strings.HasPrefix(r.URL.Path, "/d/"):
			// 分段下载：只认 bytes=0-3 这一种，够测转发
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Etag", `"v1"`)
			if r.Header.Get("Range") == "bytes=0-3" {
				w.Header().Set("Content-Range", "bytes 0-3/12")
				w.Header().Set("Content-Length", "4")
				w.WriteHeader(http.StatusPartialContent)
				w.Write([]byte(body[:4]))
				return
			}
			w.Header().Set("Content-Length", "12")
			w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(lb.Close)
	dir := t.TempDir()
	st, _ := store.Open(dir, "")
	chats, _ := store.OpenChats(dir)
	au, _, hh := build(Options{Version: "test", Store: st, Chats: chats, Remux: RemuxOptions{Dir: filepath.Join(dir, "remux")}})
	h := &harness{t: t, h: hh, au: au, st: st, dir: dir}
	login(h)
	if rec := h.do("PUT", "/api/v1/settings/lumibox", `{"url":"`+lb.URL+`","token":"`+testToken+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接失败：%s", rec.Body)
	}
	h.do("PUT", "/api/v1/settings/libraries", `{"video":[],"comic":["/漫画"],"novel":["/小说"]}`)
	return h
}

// TestPdfDoc 检查 PDF 能出现在漫画和小说里，并且只能通过 /doc 取到、带着隔离的响应头。
func TestPdfDoc(t *testing.T) {
	h := pdfHarness(t)

	// 漫画系列里的 PDF 算一话，txt 不算
	cq := "kind=comic&dir=" + url.QueryEscape("/漫画") + "&name=" + url.QueryEscape("画册")
	var item struct{ Parts []part }
	json.Unmarshal(h.do("GET", "/api/v1/item?"+cq, "").Body.Bytes(), &item)
	var ids []string
	for _, p := range item.Parts {
		ids = append(ids, p.ID)
	}
	if strings.Join(ids, ",") != "第01卷.pdf,第02卷.cbz" {
		t.Fatalf("系列里的话不对：%+v", item.Parts)
	}

	// 小说库里直接放的 PDF 是一项
	var media struct{ Items []Item }
	json.Unmarshal(h.do("GET", "/api/v1/media?kind=novel", "").Body.Bytes(), &media)
	found := false
	for _, it := range media.Items {
		found = found || it.ID == "手册.pdf"
	}
	if !found {
		t.Fatalf("小说库里没有 PDF：%+v", media.Items)
	}

	// 整个取：PDF 的类型、当成附件、沙箱
	nq := "kind=novel&dir=" + url.QueryEscape("/小说") + "&name=" + url.QueryEscape("手册.pdf")
	rec := h.do("GET", "/api/v1/doc?"+nq, "")
	if rec.Code != http.StatusOK || rec.Body.String() != "%PDF-1.7 abc" {
		t.Fatalf("取 PDF 失败：%d %q", rec.Code, rec.Body)
	}
	hd := rec.Header()
	if hd.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(hd.Get("Content-Disposition"), "attachment") ||
		!strings.Contains(hd.Get("Content-Security-Policy"), "sandbox") || hd.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("响应头不对：%v", hd)
	}

	// 分段取：pdf.js 按需取一段一段
	req := httptest.NewRequest("GET", "http://127.0.0.1:8660/api/v1/doc?"+cq+"&part="+url.QueryEscape("第01卷.pdf"), nil)
	req.Header.Set("Origin", "http://127.0.0.1:8660")
	req.Header.Set("Range", "bytes=0-3")
	req.AddCookie(h.cookie)
	rec = httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "%PDF" || rec.Header().Get("Content-Range") != "bytes 0-3/12" {
		t.Fatalf("分段取不对：%d %q %v", rec.Code, rec.Body, rec.Header())
	}

	// 不是 PDF 的不给
	if rec := h.do("GET", "/api/v1/doc?"+cq+"&part="+url.QueryEscape("第02卷.cbz"), ""); rec.Code == http.StatusOK {
		t.Fatalf("cbz 不该从 /doc 取到")
	}
	vq := "kind=novel&dir=" + url.QueryEscape("/小说") + "&name=" + url.QueryEscape("西遊記.txt")
	if rec := h.do("GET", "/api/v1/doc?"+vq, ""); rec.Code == http.StatusOK {
		t.Fatalf("txt 不该从 /doc 取到")
	}
}
