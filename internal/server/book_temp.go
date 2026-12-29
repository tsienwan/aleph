package server

import (
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

const bookTempDir = "book-tmp"

// 整本书可能超过容器的临时盘容量。只在本实例的数据卷内暂存，不使用书名或来源信息。
// 写入前就解除目录项，Windows 则由系统在最后一个句柄关闭时删除，进程异常退出也能清理。
func newBookTemp(dataDir string) (*os.File, error) {
	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.Mkdir(bookTempDir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := root.Lstat(bookTempDir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, os.ErrPermission
	}
	name := filepath.Join(bookTempDir, rand.Text())
	flags := os.O_CREATE | os.O_EXCL | os.O_RDWR
	if runtime.GOOS == "windows" {
		const deleteOnClose = 0x04000000 // FILE_FLAG_DELETE_ON_CLOSE
		flags |= deleteOnClose
	}
	f, err := root.OpenFile(name, flags, 0o600)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" {
		if err := root.Remove(name); err != nil {
			f.Close()
			return nil, err
		}
	}
	return f, nil
}

// io.Copy 也会返回来源读取失败。单独记录本地写入错误，避免将磁盘写满误报成上传中断。
type bookTempWriter struct {
	dst io.Writer
	err error
}

func (w *bookTempWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	w.err = err
	return n, err
}

func writeBookStorageError(w http.ResponseWriter, err error) {
	full := errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
	if runtime.GOOS == "windows" {
		// ERROR_HANDLE_DISK_FULL、ERROR_DISK_FULL、ERROR_DISK_QUOTA_EXCEEDED。
		full = full || errors.Is(err, syscall.Errno(39)) || errors.Is(err, syscall.Errno(112)) || errors.Is(err, syscall.Errno(1295))
	}
	if full {
		writeErr(w, http.StatusInsufficientStorage, "book_storage_full", "Aleph 数据目录的可用空间不足，无法暂存图书。")
		return
	}
	writeErr(w, http.StatusInternalServerError, "book_storage", "无法暂存图书，请检查 Aleph 数据目录的写入权限。")
}
