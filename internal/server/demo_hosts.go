package server

import (
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/hostower"
)

// 演示模式下的主机和任务：没有连接 Hostower 时用来检查界面。主机名只用角色名。

func demoHosts() []hostower.Host {
	gb := float64(1 << 30)
	return []hostower.Host{
		{Name: "db-1", Up: true, Known: true, OS: "Debian GNU/Linux 12 (bookworm)", Kernel: "6.1.0", Arch: "x86_64", CPU: 8.4, Mem: 71.2, Load1: 0.31, Load5: 0.28, Load15: 0.25, Rx: 42e3, Tx: 18e3, Uptime: 86400 * 41,
			Procs: 142, NCPU: 4, MemTotal: 8 * gb, Disks: []hostower.Disk{{Mount: "/", Used: 63, Size: 80 * gb}, {Mount: "/var/lib/data", Used: 88, Size: 500 * gb}}},
		{Name: "edge-1", Up: false, Disks: []hostower.Disk{}},
		{Name: "web-1", Up: true, Known: true, OS: "Ubuntu 24.04.1 LTS", Kernel: "6.8.0", Arch: "x86_64", CPU: 37.5, Mem: 54.8, Swap: 3, Load1: 1.42, Load5: 1.1, Load15: 0.9, Rx: 2.4e6, Tx: 6.1e6, Temp: 52, Uptime: 86400*12 + 3600*5,
			Procs: 211, NCPU: 2, MemTotal: 4 * gb, TrafficUsed: 612 * gb, TrafficLimit: 1000 * gb, Containers: 6,
			Disks: []hostower.Disk{{Mount: "/", Used: 41, Size: 60 * gb}}},
	}
}

func demoClassify(hosts []string, command string) map[string]any {
	level, meaning := "L0", "只读，提交后立即执行"
	if strings.ContainsAny(command, ">|") || strings.Contains(command, "restart") || strings.Contains(command, "rm ") {
		level, meaning = "L1", "要人在网页上批准后才执行；主机的档位是“自动”或“完全放开”时按策略直接执行"
	}
	targets := []Target{}
	for _, h := range hosts {
		targets = append(targets, Target{Host: h, Command: command, Level: level})
	}
	return map[string]any{"level": level, "meaning": meaning, "targets": targets}
}

func demoTasks() []HostTask {
	at := func(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }
	zero, one := 0, 1
	return []HostTask{
		{ID: "demo-3", State: "pending", Level: "L1", Intent: "重启 web 服务，让新配置生效", CreatedAt: at(4 * time.Minute), ExpiresAt: time.Now().Add(26 * time.Minute).UTC().Format(time.RFC3339),
			Targets: []Target{{Host: "web-1", Command: "systemctl restart web", Level: "L1", State: "pending", Reasons: []string{"L1 重启服务"}}}},
		{ID: "demo-2", State: "done", Level: "L0", Intent: "看一下磁盘还剩多少", CreatedAt: at(3 * time.Hour), ApprovedBy: "自动（只读）",
			Targets: []Target{
				{Host: "db-1", Command: "df -h /var/lib/data", Level: "L0", State: "done", ExitCode: &zero, Output: "Filesystem  Size  Used Avail Use% Mounted on\n/dev/vdb    500G  440G   60G  88% /var/lib/data\n"},
				{Host: "web-1", Command: "df -h /var/lib/data", Level: "L0", State: "failed", ExitCode: &one, Output: "df: /var/lib/data: No such file or directory\n"},
			}},
		{ID: "demo-1", State: "denied", Level: "L2", Intent: "清理旧的容器镜像", CreatedAt: at(26 * time.Hour), DeniedBy: "owner", DenyReason: "先确认哪些镜像还在用",
			Targets: []Target{{Host: "web-1", Command: "docker image prune -a -f", Level: "L2", State: "denied"}}},
	}
}
