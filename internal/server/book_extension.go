package server

import (
	"archive/zip"
	"bytes"
	"embed"
	"net/http"
	"sync"
)

//go:embed book-extension/manifest.json book-extension/popup.html book-extension/popup.css book-extension/popup.js all:book-extension/_locales
var extensionFiles embed.FS

var bookExtensionZip = sync.OnceValues(func() ([]byte, error) {
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	if err := archive.AddFS(extensionFiles); err != nil {
		return nil, err
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
})

func bookExtension(w http.ResponseWriter, _ *http.Request) {
	data, err := bookExtensionZip()
	if err != nil {
		writeErr(w, 500, "skill_package", "暂时无法生成扩展包，请稍后重试。")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="aleph-book.zip"`)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(data)
}
