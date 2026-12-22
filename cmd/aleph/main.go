// Aleph：个人入口应用的程序入口。
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/tsienwan/aleph/internal/server"
	"github.com/tsienwan/aleph/internal/store"
	"github.com/tsienwan/aleph/web"
)

// healthcheck 访问本机的 /healthz，正常返回 0，否则返回 1。
func healthcheck(addr string) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 1
	}
	c := &http.Client{Timeout: 2 * time.Second}
	res, err := c.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return 1
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

// version 在构建时用 -ldflags "-X main.version=…" 注入。
var version = "dev"

func main() {
	addr := flag.String("addr", "127.0.0.1:8660", "监听地址")
	check := flag.Bool("check", false, "访问本机的健康检查接口后退出（给容器的健康检查用）")
	demo := flag.Bool("demo", false, "返回演示数据，用来在没有连接任何服务时检查界面")
	data := flag.String("data", "data", "数据目录（保存连接设置）")
	public := flag.String("public-url", "", "对外访问 Aleph 的地址，例如 https://aleph.example.com（反向代理上的地址）。不给时只能用本机回环地址访问")
	remuxGB := flag.Int("remux-cache-gb", 20, "浏览器放不了的视频由 ffmpeg 转成 mp4，转好的文件最多占多少 GB（0 表示不转换）")
	reset := flag.Bool("reset-login", false, "清掉密码、动态码、Passkey 和所有会话，然后重新做首次设置（忘了密码或丢了验证器时用）")
	flag.Parse()

	if *check {
		os.Exit(healthcheck(*addr))
	}

	var publicURL *url.URL
	if *public != "" {
		u, err := url.Parse(*public)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || strings.Trim(u.Path, "/") != "" {
			log.Fatal("-public-url 要写成 https://aleph.example.com 这样，不带路径")
		}
		if u.Scheme != "https" {
			log.Print("注意：-public-url 不是 https，密码和会话会在明文连接上传输，Passkey 也用不了")
		}
		publicURL = u
	}
	// 加密用的口令从环境变量读，不放在命令行里（命令行会出现在进程列表里）。
	st, err := store.Open(*data, os.Getenv("ALEPH_KEY"))
	if err != nil {
		log.Fatal(err)
	}
	chats, err := store.OpenChats(*data)
	if err != nil {
		log.Fatal(err)
	}
	drafts, err := store.OpenDrafts(*data)
	if err != nil {
		log.Fatal(err)
	}
	infos, err := store.OpenInfos(*data)
	if err != nil {
		log.Fatal(err)
	}
	var remux server.RemuxOptions
	if *remuxGB > 0 {
		remux = server.RemuxOptions{Dir: filepath.Join(*data, "remux"), MaxBytes: int64(*remuxGB) << 30}
	}
	if *reset {
		if err := st.Update(func(s *store.State) { s.Auth = store.Auth{} }); err != nil {
			log.Fatal(err)
		}
		log.Print("登录已经重置")
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           server.New(server.Options{Version: version, Static: web.FS(), Demo: *demo, Store: st, Chats: chats, Drafts: drafts, Infos: infos, Remux: remux, PublicURL: publicURL}),
		ReadHeaderTimeout: 10 * time.Second,
		// 不设读写的总时限：视频、上传和事件流都可能持续很久。只限制空闲的长连接留多久。
		IdleTimeout: 2 * time.Minute,
	}

	// 容器停止时发的是 SIGTERM（docker stop），按 Ctrl+C 是 SIGINT，两种都要好好收尾。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Shutdown 一开始 ListenAndServe 就会返回，所以要等这里收完尾再退出，正在进行的请求才有机会做完。
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shut); err != nil {
			log.Printf("没能在 5 秒内关掉所有连接：%v", err)
		}
	}()

	log.Printf("Aleph %s 正在监听 http://%s", version, *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-closed
	log.Print("Aleph 已经停止")
}
