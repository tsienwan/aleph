package server

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

// 与文件页走同样的身份校验；切换连接后，旧页面即使知道原路径也不能取用同名文件。
func TestCreatorDriveArchive(t *testing.T) {
	h := newPublicationTest(t)
	token := rand.Text()
	var copies, downloads, refreshed atomic.Int32
	const content = "\x89PNG\r\n\x1a\ntest"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("向错误的网盘身份发起了请求")
			http.Error(w, "", 403)
			return
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v1/fs/list":
			switch q.Get("path") {
			case "/原图":
				if q.Get("refresh") == "1" {
					refreshed.Add(1)
				}
				io.WriteString(w, `{"write":true,"items":[{"name":"山.png","size":12,"mtime":"1970-01-01T00:02:03Z"}]}`)
			case "/归档":
				io.WriteString(w, `{"write":true,"items":[]}`)
			case "/密库":
				io.WriteString(w, `{"vault":{"path":"/密库","lock_after":180},"write":true,"items":[{"name":"山.png","size":12,"mtime":"1970-01-01T00:02:03Z"}]}`)
			default:
				t.Error("不应列出目录", q.Get("path"))
				http.NotFound(w, r)
			}
		case "/d/原图/山.png":
			downloads.Add(1)
			w.Header().Set("Content-Type", "image/png")
			io.WriteString(w, content)
		case "/t/原图/山.png":
			w.Header().Set("Content-Type", "image/png")
			io.WriteString(w, "thumb")
		case "/api/v1/fs/upload":
			b, err := io.ReadAll(r.Body)
			if r.Method != "PUT" || q.Get("dir") != "/归档" || q.Get("name") != "海.png" || q.Has("overwrite") || string(b) != content || err != nil {
				t.Error("归档目标、文件内容或覆盖策略错误")
			}
			if copies.Add(1) > 1 {
				http.Error(w, "", 409)
				return
			}
			io.WriteString(w, "{}")
		default:
			t.Error("不应访问", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	cfg := store.Lumibox{URL: upstream.URL, Token: token}
	if err := h.st.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	id := creatorDriveID(h.st.Lumibox())
	if id == "" {
		t.Fatal("缺少网盘标识")
	}
	ref := &driveMaterial{Drive: id, Path: "/原图/山.png", Mtime: 123}
	copyTo := func(dir, src string, confirm bool, want int) {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"ver": h.draft.Ver, "confirm": confirm, "drive": id, "dir": dir, "name": "海.png", "size": len(content), "cloud": ref, "source": src, "type": "image/png"})
		folderStatus(t, h.harness, "POST", h.base+"/archive", string(data), want)
	}
	read := func(route, file string, code int) string {
		t.Helper()
		q := url.Values{"path": {file}, "drive": {id}, "size": {"12"}, "mtime": {"123"}, "v": {"12-123"}}
		return folderStatus(t, h.harness, "GET", "/api/v1/files/"+route+"?"+q.Encode(), "", code)
	}
	copyTo("/归档", "", false, 400)
	copyTo("/归档", "foreign", true, 400)
	ref.Mtime = 122
	copyTo("/归档", "", true, 409)
	ref.Mtime = 123
	ref.Path = "/密库/山.png"
	copyTo("/归档", "", true, 403)
	read("thumb", ref.Path, 403)
	ref.Path = "/原图/山.png"
	if copies.Load() != 0 || downloads.Load() != 0 {
		t.Fatal("未核对就传输了素材")
	}
	if read("thumb", ref.Path, 200) != "thumb" || downloads.Load() != 0 {
		t.Fatal("查看缩略图读取了原文件")
	}
	if read("raw", ref.Path, 200) != content {
		t.Fatal("预览原图有误")
	}
	copyTo("/归档", "", true, 204)
	if copies.Load() != 1 || refreshed.Load() < 3 {
		t.Fatal("没有在完整传输前重新核对网盘版本")
	}
	copyTo("/归档", "", true, 502)
	if err := h.st.Update(func(s *store.State) { s.Lumibox.Hidden = []string{"/原图"} }); err != nil {
		t.Fatal(err)
	}
	read("raw", ref.Path, 409)
	read("thumb", ref.Path, 409)
	copyTo("/归档", "", true, 409)
	cfg.Token = rand.Text()
	if err := h.st.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	if err := h.st.Update(func(s *store.State) { s.Lumibox.Hidden = nil }); err != nil {
		t.Fatal(err)
	}
	read("raw", ref.Path, 409)
	read("thumb", ref.Path, 409)
	copyTo("/归档", "", true, 409)
	folderStatus(t, h.harness, "GET", "/api/v1/files?drive="+id, "", 409)
	folderStatus(t, h.harness, "POST", "/api/v1/files/mkdir?drive="+id, `{"path":"/归档","name":"作品"}`, 409)
	if copies.Load() != 2 || downloads.Load() != 3 {
		t.Fatal("素材访问次数不对")
	}
}

func TestCreatorDriveRejectMixedInputs(t *testing.T) {
	h := newPublicationTest(t)
	if err := h.st.SetLumibox(store.Lumibox{URL: "https://example.com", Token: rand.Text()}); err != nil {
		t.Fatal(err)
	}
	ref := driveMaterial{Drive: creatorDriveID(h.st.Lumibox()), Path: "/原图/山.png", Mtime: 123}
	for _, tc := range []struct{ provider, path, source string }{
		{"vps", "/原图/山.png", "foreign"},
		{"chrome", "/原图/山.png", ""},
		{"vps", "/原图/山.mov", ""},
		{"vps", "/原图/../山.png", ""},
		{"vps", "https://example.com/山.png", ""},
	} {
		ref.Path = tc.path
		data, _ := json.Marshal(map[string]any{"provider": tc.provider, "post": testPost(), "ver": h.draft.Ver, "confirm": true, "sources": []string{tc.source}, "cloud": []driveMaterial{ref}})
		folderStatus(t, h.harness, "POST", h.base+"/publication", string(data), 400)
	}
}
