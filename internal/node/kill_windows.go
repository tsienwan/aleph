package node

import (
	"os/exec"
	"strconv"
)

// platformArgs：不读用户配置时 Windows 上要指明用哪种沙箱，否则 Codex 连只读的命令都跑不了。
var platformArgs = []string{"-c", `windows.sandbox="unelevated"`}

func prepare(cmd *exec.Cmd) {}

// killTree 停下 Codex 和它开的所有子进程（Windows 上只杀父进程会留下子进程）。
func killTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run(); err != nil {
		return cmd.Process.Kill()
	}
	return nil
}
