package server

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

type bookPadding struct{}

func (bookPadding) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestBookTempLargeImportAndDownload(t *testing.T) {
	m := setupBookDrive(t)
	h := mockShelf(t)
	// 模拟系统临时盘不可写。图书暂存不能依赖系统临时目录，也不能回退到那里。
	for _, key := range []string{"TMPDIR", "TEMP", "TMP"} {
		t.Setenv(key, filepath.Join(m.dir, "config.json"))
	}
	data, _, _ := kindleFixture(t, 8)
	// 在记录表和第一条记录之间流式填充，跨过常见容器临时盘的 64 MiB 上限。
	const padding = 64 << 20
	be := binary.BigEndian
	first := be.Uint32(data[78:])
	for i := range int(be.Uint16(data[76:])) {
		offset := data[78+i*8:]
		be.PutUint32(offset, be.Uint32(offset)+padding)
	}
	body := io.MultiReader(bytes.NewReader(data[:first]), io.LimitReader(bookPadding{}, padding), bytes.NewReader(data[first:]))
	const origin = "http://127.0.0.1:8660"
	req := httptest.NewRequest("POST", origin+importBase+"/file?drive="+m.drive+"&name=book.azw3", body)
	req.ContentLength = padding + int64(len(data))
	req.AddCookie(m.cookie)
	req.Header.Set("Origin", origin)
	rec := httptest.NewRecorder()
	m.h.ServeHTTP(rec, req)
	var p importPreview
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &p) != nil || p.ID == "" || p.Size != req.ContentLength || p.Pages != 2 {
		t.Fatalf("大文件导入失败 %d %s", rec.Code, rec.Body)
	}
	m.api("DELETE", "/"+p.ID, "", 200, nil)

	verifyNow(h.harness)
	w := h.call(h.selectBook()+"/download", h.body(""), 200)
	var out struct{ File string }
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.File == "" {
		t.Fatal("未生成领取链接")
	}
	if got := h.call(out.File+"/file", "", 200); got.Body.String() != bookSample {
		t.Fatal("下载内容不符")
	}
	for _, dir := range []string{m.dir, h.dir} {
		tmp := filepath.Join(dir, bookTempDir)
		if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
			t.Fatalf("暂存文件未清理或未使用数据卷 %v %v", entries, err)
		}
		if info, err := os.Stat(tmp); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
			t.Fatal("暂存目录权限过宽")
		}
	}
}

func TestBookTempUnavailable(t *testing.T) {
	m := setupBookDrive(t)
	h := mockShelf(t)
	for _, dir := range []string{m.dir, h.dir} {
		if err := os.WriteFile(filepath.Join(dir, bookTempDir), []byte("保留"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	verifyNow(h.harness)
	for _, rec := range []*httptest.ResponseRecorder{
		m.do("POST", importBase+"/file?drive="+m.drive+"&name=test.txt", bookSample),
		h.call(h.selectBook()+"/download", h.body(""), 500),
	} {
		if rec.Code != 500 || !strings.Contains(rec.Body.String(), `"book_storage"`) || strings.Contains(rec.Body.String(), bookTempDir) {
			t.Fatalf("暂存错误分类不符或返回了内部路径 %d %s", rec.Code, rec.Body)
		}
	}
	if h.downloads.Load() != 0 || len(h.s.slots) != 0 {
		t.Fatal("暂存不可用时仍消耗了下载次数或未释放名额")
	}
}

type failedBookDisk struct{ err error }

func (d failedBookDisk) Write([]byte) (int, error) { return 0, d.err }

func TestBookTempDiskFull(t *testing.T) {
	codes := []syscall.Errno{syscall.ENOSPC, syscall.EDQUOT}
	if runtime.GOOS == "windows" {
		codes = append(codes, 39, 112, 1295)
	}
	for _, code := range codes {
		temp := &bookTempWriter{dst: failedBookDisk{&os.PathError{Op: "write", Path: bookTempDir, Err: code}}}
		if _, err := io.Copy(temp, strings.NewReader(bookSample)); err == nil || temp.err == nil {
			t.Fatal("丢失了磁盘错误")
		}
		rec := httptest.NewRecorder()
		writeBookStorageError(rec, temp.err)
		if rec.Code != http.StatusInsufficientStorage || !strings.Contains(rec.Body.String(), `"book_storage_full"`) || strings.Contains(rec.Body.String(), bookTempDir) {
			t.Fatalf("磁盘写满时返回了错误的提示 %d %s", rec.Code, rec.Body)
		}
	}
}
