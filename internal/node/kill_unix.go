//go:build !windows

package node

import (
	"os/exec"
	"syscall"
)

var platformArgs []string

// prepare 让 Codex 自成一个进程组，停的时候连它开的子进程一起停。
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func killTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		return cmd.Process.Kill()
	}
	return nil
}
