// aleph-node 是 Aleph 的节点：装在有 Codex 的机器上，让 Aleph 的 Agent 页能和这台机器上的 Codex 对话。
//
//	aleph-node -workdir /srv/projects -sandbox read-only
//
// 第一次运行时生成访问密钥，写在 -key-file 指的文件里；把它和节点的地址一起填进 Aleph 的“设置 → Codex”。
// 节点只用 HTTP 监听，默认只听本机；要从别的机器访问，请放在 https 反向代理后面，或者只在内网（WireGuard 等）里开放。
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/node"
)

var version = "dev"

func main() {
	addr := flag.String("addr", "127.0.0.1:7690", "监听地址")
	workdir := flag.String("workdir", "", "Codex 的工作目录（必填）")
	sandbox := flag.String("sandbox", "read-only", "沙箱：read-only（只读）或 workspace-write（只能改工作目录）")
	codex := flag.String("codex", "codex", "codex 可执行文件")
	model := flag.String("model", "", "用哪个模型；不填用 Codex 的默认")
	keyFile := flag.String("key-file", "", "访问密钥文件；不存在时生成（默认放在用户配置目录的 aleph-node/key）")
	maxRuns := flag.Int("max-runs", 2, "同时跑几轮")
	showVersion := flag.Bool("version", false, "显示版本")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	if *workdir == "" {
		log.Fatal("要用 -workdir 指定 Codex 的工作目录")
	}
	dir, err := filepath.Abs(*workdir)
	if err != nil {
		log.Fatal(err)
	}
	bin, err := exec.LookPath(*codex)
	if err != nil {
		log.Fatalf("找不到 Codex（%s）：先安装 Codex CLI 并登录，或者用 -codex 指定位置", *codex)
	}
	if *keyFile == "" {
		cfg, err := os.UserConfigDir()
		if err != nil {
			log.Fatal(err)
		}
		*keyFile = filepath.Join(cfg, "aleph-node", "key")
	}
	key, err := loadKey(*keyFile)
	if err != nil {
		log.Fatal(err)
	}
	// 开过的会话记在密钥文件旁边，节点重启以后还能接着
	state := filepath.Join(filepath.Dir(*keyFile), "threads.json")
	n, err := node.New(node.Config{Codex: bin, Workdir: dir, Sandbox: *sandbox, Model: *model, Key: key, MaxRuns: *maxRuns, State: state})
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: *addr, Handler: n.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(c)
	}()
	log.Printf("Aleph 节点在 http://%s 上等 Aleph 来连；Codex 的工作目录 %s，沙箱 %s", *addr, dir, *sandbox)
	log.Printf("访问密钥在 %s，把它填进 Aleph 的“设置 → Codex”", *keyFile)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// loadKey 读密钥文件；没有就生成一个写进去（只有自己能读）。
func loadKey(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		return strings.TrimSpace(string(b)), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("读密钥文件：%w", err)
	}
	raw := make([]byte, 32)
	rand.Read(raw)
	key := "anode_" + base64.RawURLEncoding.EncodeToString(raw)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(key+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("写密钥文件：%w", err)
	}
	return key, nil
}
