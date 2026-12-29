package main

import (
	"io/fs"
	"os"
	"regexp"
	"time"
)

var uploadDir = regexp.MustCompile(`^send_[a-f0-9]{24}$`)
var uploadFile = regexp.MustCompile(`^0[1-9]\.(?:jpg|png|webp|mp4|mov)$`)

// Aleph 通常在任务结束时删除中转文件。若进程意外退出，仅清理私有中转卷上
// 超过一小时的内部投稿文件，远长于任务的 15 分钟上限。不递归，不碰浏览器账号。
func sweepUploads(shared string, now time.Time) {
	root, err := os.OpenRoot(shared)
	if err != nil {
		return
	}
	defer root.Close()
	before := now.Add(-time.Hour)
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !uploadDir.MatchString(e.Name()) {
			continue
		}
		info, err := root.Lstat(e.Name())
		if err != nil || !info.IsDir() || !info.ModTime().Before(before) {
			continue
		}
		job, err := root.OpenRoot(e.Name())
		if err != nil {
			continue
		}
		files, err := fs.ReadDir(job.FS(), ".")
		if err == nil {
			for _, f := range files {
				if !uploadFile.MatchString(f.Name()) {
					continue
				}
				if st, err := job.Lstat(f.Name()); err == nil && st.Mode().IsRegular() && st.ModTime().Before(before) {
					_ = job.Remove(f.Name())
				}
			}
		}
		job.Close()
		_ = root.Remove(e.Name()) // 只移除空目录，保留不属于本任务的内容。
	}
}
