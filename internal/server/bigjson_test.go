package server

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

// ask 和 do 一样，只是说清楚浏览器认哪些压缩。
func (h *harness) ask(method, target, accept string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://127.0.0.1:8660"+target, nil)
	req.Header.Set("Accept-Encoding", accept)
	req.AddCookie(h.cookie)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

func unzip(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("解不开：%v", err)
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("解不开：%v", err)
	}
	return string(b)
}

// 会话、列表、媒体库这些成片的 JSON，浏览器支持时压过再发；很短的、出错的不压。
func TestBigJSON(t *testing.T) {
	h := newHarness(t)
	long := strings.Repeat("今天把备份跑完了，明天再看一遍日志。", 20)

	// 假的 Lumibox：一个目录里有很多文件
	var files, chats, turns []string
	for i := range 40 {
		files = append(files, fmt.Sprintf(`{"name":"影片%02d.mkv","size":%d,"mtime":"2026-01-02T00:00:00Z"}`, i, i+1))
		chats = append(chats, fmt.Sprintf(`{"id":"ch-%d","title":"第%d个","peers":[{"host":"web-1","kind":"claude"}],"at":"2026-01-02T00:00:00Z","last":%q}`, i, i, long))
		turns = append(turns, fmt.Sprintf(`{"at":"2026-01-02T00:00:00Z","text":%q,"replies":[]}`, long))
	}
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/token":
			io.WriteString(w, `{"user":{"id":1,"name":"tester","role":"user"},"paths":["/"],"read_only":true}`)
		case r.URL.Path == "/api/v1/fs/list" && r.URL.Query().Get("path") == "/空的":
			io.WriteString(w, `{"path":"","items":[]}`)
		default:
			io.WriteString(w, `{"path":"","items":[`+strings.Join(files, ",")+`]}`)
		}
	}))
	t.Cleanup(box.Close)
	if rec := h.do("PUT", "/api/v1/settings/lumibox", `{"url":"`+box.URL+`","token":"`+testToken+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接假 Lumibox：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("PUT", "/api/v1/settings/libraries", `{"video":["/视频"],"comic":[],"novel":[]}`); rec.Code != http.StatusOK {
		t.Fatalf("选媒体库：%d %s", rec.Code, rec.Body)
	}
	// 假的 Hostower 会话入口
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch strings.TrimPrefix(r.URL.Path, "/chatlink/v1") {
		case "/agents":
			io.WriteString(w, `{"agents":[]}`)
		case "/chats":
			io.WriteString(w, `{"chats":[`+strings.Join(chats, ",")+`]}`)
		case "/chats/ch-1":
			io.WriteString(w, `{"id":"ch-1","title":"第1个","at":"2026-01-02T00:00:00Z","turns":[`+strings.Join(turns, ",")+`]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(far.Close)
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+far.URL+`","chat_token":"`+testChatToken+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接假 Hostower：%d %s", rec.Code, rec.Body)
	}
	// Aleph 自己的会话
	for i := range 20 {
		c := store.Chat{ID: fmt.Sprintf("c_%024x", i), Agent: "hermes", Title: fmt.Sprintf("第%d个", i), Created: 1, Updated: int64(i + 1)}
		for j := range 10 {
			c.Messages = append(c.Messages, store.Message{Role: "assistant", Text: long, State: "completed", At: int64(j + 1)})
		}
		if err := h.chats.Put(c); err != nil {
			t.Fatal(err)
		}
	}

	for _, path := range []string{
		"/api/v1/chats", "/api/v1/chats/c_" + fmt.Sprintf("%024x", 1), "/api/v1/hostower/chats", "/api/v1/hostower/chats/ch-1",
		"/api/v1/media?kind=video", "/api/v1/files?path=/%E8%A7%86%E9%A2%91",
	} {
		plain := h.ask("GET", path, "")
		if plain.Code != http.StatusOK || plain.Header().Get("Content-Encoding") != "" || plain.Body.Len() < 2000 || !json.Valid(plain.Body.Bytes()) {
			t.Fatalf("%s 不压时不对：%d %v %d 字节", path, plain.Code, plain.Header(), plain.Body.Len())
		}
		zip := h.ask("GET", path, "gzip, deflate, br")
		head := zip.Header()
		if zip.Code != http.StatusOK || head.Get("Content-Encoding") != "gzip" || head.Get("Vary") != "Accept-Encoding" ||
			head.Get("Content-Type") != "application/json; charset=utf-8" || head.Get("Cache-Control") != "no-store" {
			t.Errorf("%s 没有压：%d %q", path, zip.Code, head.Get("Content-Encoding"))
			continue
		}
		n := zip.Body.Len()
		if got := unzip(t, zip); strings.TrimSpace(got) != strings.TrimSpace(plain.Body.String()) {
			t.Errorf("%s 解开后和原来不一样", path)
		}
		if n*2 > plain.Body.Len() {
			t.Errorf("%s 压了和没压差不多：%d → %d", path, plain.Body.Len(), n)
		}
		if rec := h.ask("GET", path, "gzip;q=0"); rec.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s 说了不要 gzip 还是压了", path)
		}
	}

	// 很短的压了反而更大；出错的照旧
	for path, code := range map[string]int{
		"/api/v1/files?path=/%E7%A9%BA%E7%9A%84": 200, "/api/v1/media?kind=comic": 200,
		"/api/v1/chats/nope": 404, "/api/v1/hostower/chats/ch-9": 502, "/api/v1/media?kind=x": 400,
		"/api/v1/boot": 200, "/api/v1/auth/sessions": 200,
	} {
		rec := h.ask("GET", path, "gzip")
		if rec.Code != code || rec.Header().Get("Content-Encoding") != "" || !json.Valid(rec.Body.Bytes()) {
			t.Errorf("%s 应该是 %d、不压：%d %q %s", path, code, rec.Code, rec.Header().Get("Content-Encoding"), rec.Body)
		}
	}
}
