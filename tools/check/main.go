// check 是提交前的一键检查：go run ./tools/check
//
// 依次做：gofmt、go vet、go test、仓库卫生（不能有本机路径和真实的 IP）、前端构建（含词典检查）。
// 任何一步不过就以非零状态退出。-web=false 跳过前端构建。
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

func main() {
	web := flag.Bool("web", true, "构建前端（npm run build，里面会先检查词典）")
	flag.Parse()

	failed := false
	step := func(name string, fn func() error) {
		fmt.Printf("== %s\n", name)
		if err := fn(); err != nil {
			fmt.Printf("✗ %s：%v\n", name, err)
			failed = true
			return
		}
		fmt.Printf("✓ %s\n", name)
	}

	step("gofmt", func() error {
		out, err := exec.Command("gofmt", "-l", "cmd", "internal", "tools", "web").CombinedOutput()
		if err != nil {
			return fmt.Errorf("%v\n%s", err, out)
		}
		if s := strings.TrimSpace(string(out)); s != "" {
			return fmt.Errorf("这些文件没有排版，运行 gofmt -w：\n%s", s)
		}
		return nil
	})
	step("go vet", func() error { return run("", "go", "vet", "./...") })
	step("go test", func() error { return run("", "go", "test", "./...") })
	step("仓库卫生", hygiene)
	if *web {
		npm := "npm"
		if runtime.GOOS == "windows" {
			npm = "npm.cmd"
		}
		step("前端构建", func() error { return run("web", npm, "run", "build") })
	}
	if failed {
		fmt.Println("检查没有通过。")
		os.Exit(1)
	}
	fmt.Println("全部通过。")
}

func run(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// 不检查的目录：依赖、构建产物、数据，以及不进仓库的设计稿（见 .gitignore）。
var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "dist": true, "bin": true, "data": true,
	"design": true,
}

var textExt = map[string]bool{
	".go": true, ".ts": true, ".tsx": true, ".js": true, ".mjs": true, ".css": true, ".html": true,
	".md": true, ".txt": true, ".log": true, ".json": true, ".py": true, ".ps1": true, ".sh": true,
	".yml": true, ".yaml": true, ".toml": true, ".webmanifest": true, ".svg": true,
}

var (
	// 本机的绝对路径：Windows 的盘符路径、macOS 和 Linux 的家目录
	localPath = regexp.MustCompile(`(?i)\b[A-Z]:(\\\\|\\|/)+(Users|Documents and Settings|P4|Downloads|workspace)\b|/(Users|home)/[a-z][\w.-]*/`)
	ipv4      = regexp.MustCompile(`\b(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\b`)
)

// 示例里允许的地址：文档保留段、回环、未指定、链路本地、组播。
var allowedNets = func() []*net.IPNet {
	var out []*net.IPNet
	for _, c := range []string{"192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24", "127.0.0.0/8",
		"0.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4", "255.255.255.255/32"} {
		_, n, _ := net.ParseCIDR(c)
		out = append(out, n)
	}
	return out
}()

func allowedIP(ip net.IP) bool {
	for _, n := range allowedNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// 目录扫描会跳过构建物和数据。再检查 Git 清单，避免把强制加入的产物一起发布。
func forbiddenFile(name string) bool {
	if name == "web/dist/.gitkeep" {
		return false
	}
	for _, prefix := range []string{"web/dist/", "web/node_modules/", "design/", "data/", "bin/"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func hygiene() error {
	var bad []string
	if _, err := os.Stat(".git"); err == nil {
		data, err := exec.Command("git", "ls-files", "-z").Output()
		if err != nil {
			return fmt.Errorf("读取 Git 文件清单：%w", err)
		}
		for _, name := range strings.Split(string(data), "\x00") {
			if forbiddenFile(name) {
				bad = append(bad, "不应提交："+name)
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] || skipDirs[p] {
				return filepath.SkipDir
			}
			return nil
		}
		if !textExt[strings.ToLower(filepath.Ext(p))] || strings.HasSuffix(p, "package-lock.json") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if bytes.IndexByte(b, 0) >= 0 {
			return nil
		}
		sc := bufio.NewScanner(bytes.NewReader(b))
		sc.Buffer(make([]byte, 64<<10), 16<<20)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			if m := localPath.FindString(line); m != "" {
				bad = append(bad, fmt.Sprintf("%s:%d 本机路径 %q", p, n, m))
			}
			for _, m := range ipv4.FindAllStringSubmatchIndex(line, -1) {
				// 版本号（前面是 v 或 /，比如浏览器标识里的 Chrome/140.0.0.0）和更长的点分数字不算
				if m[0] > 0 && strings.ContainsRune("./v", rune(line[m[0]-1])) || m[1] < len(line) && line[m[1]] == '.' {
					continue
				}
				ip := net.ParseIP(line[m[0]:m[1]])
				// 私有地址只用于 Go 测试模拟内网代理。
				if ip != nil && !allowedIP(ip) && !(strings.HasSuffix(p, "_test.go") && ip.IsPrivate()) {
					bad = append(bad, fmt.Sprintf("%s:%d 像是真实的 IP %s（示例请用 192.0.2.0/24 这类保留段）", p, n, ip))
				}
			}
		}
		return sc.Err()
	})
	if err != nil {
		return err
	}
	if len(bad) > 0 {
		if len(bad) > 40 {
			bad = append(bad[:40], fmt.Sprintf("……另有 %d 处", len(bad)-40))
		}
		return fmt.Errorf("\n%s", strings.Join(bad, "\n"))
	}
	return nil
}
