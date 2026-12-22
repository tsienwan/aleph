//go:build linux || darwin

package server

import "syscall"

// freeSpace 返回 dir 所在磁盘还剩多少可用空间（普通用户能用的那部分）。
func freeSpace(dir string) (int64, bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return 0, false
	}
	return int64(uint64(st.Bavail) * uint64(st.Bsize)), true
}
