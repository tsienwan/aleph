package server

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"net/http"
	"strconv"
	"sync"
)

// 只嵌入发布时审核过的三个文件。目录里临时新增的文件不会进入技能包。
var (
	//go:embed skills/ebook-library/SKILL.md
	ebookSkillGuide []byte
	//go:embed skills/ebook-library/references/hermes.md
	ebookSkillHermes []byte
	//go:embed skills/ebook-library/scripts/inspect_book.py
	ebookSkillInspect []byte
)

// 首次下载时在内存中打包，所有请求共用同一份内容，不读取运行环境和用户设置。
var ebookSkillArchive = sync.OnceValues(func() ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, file := range []struct {
		name string
		data []byte
	}{
		{"SKILL.md", ebookSkillGuide},
		{"references/hermes.md", ebookSkillHermes},
		{"scripts/inspect_book.py", ebookSkillInspect},
	} {
		entry, err := zw.Create("ebook-library/" + file.name)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(file.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
})

func ebookSkillFile(w http.ResponseWriter, _ *http.Request) {
	data, err := ebookSkillArchive()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "skill_package", "暂时无法生成技能包，请稍后重试。")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="ebook-library.zip"`)
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}
