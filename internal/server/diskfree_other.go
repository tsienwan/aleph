//go:build !linux && !darwin && !windows

package server

// freeSpace 在别的平台上不统计剩余空间。
func freeSpace(string) (int64, bool) { return 0, false }
