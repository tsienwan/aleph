package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"testing"
)

func TestBookExtension(t *testing.T) {
	const endpoint = "/api/v1/books/extension"
	h := newBare(t)
	if h.do("GET", endpoint, "").Code != http.StatusUnauthorized {
		t.Fatal("未登录也能下载书目扩展")
	}
	login(h)
	resp := h.do("GET", endpoint, "")
	data := resp.Body.Bytes()
	if resp.Code != 200 || resp.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("扩展下载失败，状态码 %d", resp.Code)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		r, err := z.Open("book-extension/" + name)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		payload, err := io.ReadAll(r)
		if err != nil || len(payload) == 0 {
			t.Fatalf("空的扩展文件 %q", name)
		}
		return payload
	}
	var manifest struct {
		Permissions []string          `json:"permissions"`
		Hosts       []string          `json:"host_permissions"`
		Scripts     []json.RawMessage `json:"content_scripts"`
		Optional    []string          `json:"optional_permissions"`
	}
	if json.Unmarshal(read("manifest.json"), &manifest) != nil ||
		!slices.Equal(manifest.Permissions, []string{"activeTab", "scripting"}) ||
		len(manifest.Hosts)+len(manifest.Scripts)+len(manifest.Optional) != 0 {
		t.Fatal("扩展只能在用户主动选择的标签页读取书目")
	}
	for _, file := range []string{"popup.html", "popup.js", "popup.css", "_locales/en/messages.json", "_locales/zh_CN/messages.json"} {
		read(file)
	}
}
