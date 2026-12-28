package server

import "syscall"

// 让后台转换在 CPU 紧张时给页面请求让路，容器不允许调整优先级时仍有线程上限。
func backgroundVideo(pid int) {
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, pid, 10)
}
