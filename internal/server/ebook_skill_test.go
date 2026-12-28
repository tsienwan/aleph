package server

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"testing"
)

func TestEbookSkillFile(t *testing.T) {
	const endpoint = "/api/v1/settings/skills/ebook-library/file"
	h := newBare(t)
	if rec := h.do("GET", endpoint, ""); rec.Code != http.StatusUnauthorized || rec.Header().Get("Content-Disposition") != "" {
		t.Fatalf("未登录时应拒绝下载，得到 %d", rec.Code)
	}
	login(h)
	rec := h.do("GET", endpoint, "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" ||
		rec.Header().Get("Content-Disposition") != `attachment; filename="ebook-library.zip"` ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("技能包下载响应不正确，状态码 %d", rec.Code)
	}
	data := rec.Body.Bytes()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]byte{
		"ebook-library/SKILL.md":                ebookSkillGuide,
		"ebook-library/references/hermes.md":    ebookSkillHermes,
		"ebook-library/scripts/inspect_book.py": ebookSkillInspect,
	}
	for _, file := range z.File {
		expected, ok := want[file.Name]
		if !ok || !file.Mode().IsRegular() {
			t.Fatalf("技能包含有意外或重复的条目 %q", file.Name)
		}
		rc, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(rc)
		rc.Close()
		if err != nil || len(got) == 0 || !bytes.Equal(got, expected) {
			t.Fatalf("技能包条目 %q 与内置文件不符", file.Name)
		}
		if bytes.Contains(got, []byte("://")) {
			t.Fatalf("技能包条目 %q 含有外部地址", file.Name)
		}
		delete(want, file.Name)
	}
	if len(want) != 0 {
		t.Fatalf("技能包缺少 %d 个文件", len(want))
	}
	if other := h.do("GET", endpoint+"?file=other.txt", ""); !bytes.Equal(data, other.Body.Bytes()) {
		t.Fatal("查询参数不应改变技能包内容")
	}
	// 不能匹配 GET 的请求由统一的 /api/ 兜底路由处理。
	if write := h.do("POST", endpoint, ""); write.Code != http.StatusNotFound {
		t.Fatalf("下载接口不应接受写请求，得到 %d", write.Code)
	}
}
