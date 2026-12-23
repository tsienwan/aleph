package server

import "github.com/tsienwan/aleph/internal/hostower"

// 演示模式下的主机：没有连接 Hostower 时用来检查界面。主机名只用角色名。

func demoHosts() []hostower.Host {
	gb := float64(1 << 30)
	return []hostower.Host{
		{Name: "db-1", Up: true, Known: true, OS: "Debian GNU/Linux 12 (bookworm)", Kernel: "6.1.0", Arch: "x86_64", CPU: 8.4, Mem: 71.2, Load1: 0.31, Load5: 0.28, Load15: 0.25, Rx: 42e3, Tx: 18e3, Uptime: 86400 * 41,
			Procs: 142, NCPU: 4, MemTotal: 8 * gb, Disks: []hostower.Disk{{Mount: "/", Used: 63, Size: 80 * gb}, {Mount: "/var/lib/data", Used: 88, Size: 500 * gb}}},
		{Name: "edge-1", Up: false, Disks: []hostower.Disk{}},
		{Name: "web-1", Up: true, Known: true, OS: "Ubuntu 24.04.1 LTS", Kernel: "6.8.0", Arch: "x86_64", CPU: 37.5, Mem: 54.8, Swap: 3, Load1: 1.42, Load5: 1.1, Load15: 0.9, Rx: 2.4e6, Tx: 6.1e6, Temp: 52, Uptime: 86400*12 + 3600*5,
			Procs: 211, NCPU: 2, MemTotal: 4 * gb, TrafficUsed: 612e9, TrafficLimit: 1000e9, Containers: 6,
			Disks: []hostower.Disk{{Mount: "/", Used: 41, Size: 60 * gb}}},
	}
}
