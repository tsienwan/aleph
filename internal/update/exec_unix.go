//go:build unix

package update

import (
	"os"
	"syscall"
)

// Exec 把当前进程原地换成 path（进程号不变，容器不会因此停止）。args 是启动参数，第一个是程序名。成功时不返回。
func Exec(path string, args []string) error {
	env := append(os.Environ(), HandoffEnv+"=1")
	return syscall.Exec(path, args, env)
}
