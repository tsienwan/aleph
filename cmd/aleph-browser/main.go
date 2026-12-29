// aleph-browser 是可选的独立创作浏览器。只有挂载同一私有卷的 Aleph 能发起请求。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/tsienwan/aleph/internal/publisher"
)

type window struct {
	mu                   sync.Mutex
	browser              *chrome
	binary, dir, profile string
	active               string
}

func (w *window) closeIfIdle(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.browser != nil && now.Sub(w.browser.last) > 10*time.Minute {
		w.browser.stop()
		w.browser = nil
	}
}

func (w *window) do(cmd publisher.Command) publisher.Reply {
	w.mu.Lock()
	defer w.mu.Unlock()
	failed := publisher.Reply{State: "offline"}
	// 每个平台同时只开一个浏览器。换账号先退出原进程，登录和缓存各用独立目录。
	// 已打开页面上的查看、触摸及投稿必须指向当前账号，不能隐式切换。
	if !cmd.Valid() {
		return failed
	}
	profile := w.profile
	if cmd.Profile != "" {
		profile += "-" + cmd.Profile
	}
	if cmd.Action == "forget" {
		if w.active == cmd.Profile {
			w.browser.stop()
			w.browser = nil
		}
		if err := os.RemoveAll(profile); err != nil {
			return failed
		}
		return publisher.Reply{State: "forgotten"}
	}
	if cmd.Profile != w.active {
		if cmd.Action != "open" {
			return publisher.Reply{State: "closed"}
		}
		w.browser.stop()
		w.browser = nil
		w.active = cmd.Profile
	}
	if w.browser != nil {
		select {
		case <-w.browser.done:
			w.browser.stop()
			w.browser = nil
		default:
		}
	}
	if w.browser == nil {
		if cmd.Action != "open" {
			return publisher.Reply{State: "closed"}
		}
		if err := os.MkdirAll(profile, 0700); err != nil {
			return failed
		}
		b, err := launch(w.binary, profile)
		if err != nil {
			log.Print("启动浏览器失败，请检查可执行文件、目录权限和 Chromium 沙箱环境")
			return failed
		}
		w.browser = b
	}
	w.browser.last = time.Now()
	reply, err := w.browser.perform(cmd, w.dir)
	if err != nil || reply.State == "" {
		if errors.Is(err, errBrowser) {
			w.browser.stop()
			w.browser = nil
		}
		return browserFailure(cmd.Action, err)
	}
	return reply
}

// 登录窗口只报告固定的失败类别。投稿阶段沿用原有的等待和单次提交规则。
func browserFailure(action string, err error) publisher.Reply {
	if action == "view" || action == "touch" || action == "fill" {
		switch err {
		case errLoginPage:
			return publisher.Reply{State: "login_error"}
		case errLoadPage:
			return publisher.Reply{State: "page_unavailable"}
		case errOutside:
			return publisher.Reply{State: "outside"}
		}
	}
	if errors.Is(err, errPage) && action != "submit" {
		return publisher.Reply{State: "loading"}
	}
	return publisher.Reply{State: "offline"}
}

func serve(ctx context.Context, l net.Listener, windows map[string]*window, shared string) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		last := time.Now()
		sweepUploads(shared, last)
		for {
			select {
			case <-ctx.Done():
				_ = l.Close()
				return
			case now := <-t.C:
				if now.Sub(last) >= 15*time.Minute {
					sweepUploads(shared, now)
					last = now
				}
				for _, w := range windows {
					w.closeIfIdle(now)
				}
			}
		}
	}()
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for {
		conn, err := l.Accept()
		if err != nil {
			break
		}
		select {
		case slots <- struct{}{}:
		default:
			conn.Close()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(24 * time.Second))
			var cmd publisher.Command
			if readPacket(conn, &cmd) != nil || !cmd.Valid() || windows[cmd.Platform] == nil {
				return
			}
			_ = json.NewEncoder(conn).Encode(windows[cmd.Platform].do(cmd))
		}()
	}
	wg.Wait()
	for _, w := range windows {
		w.closeIfIdle(time.Now().Add(time.Hour))
	}
}

func main() {
	socket := flag.String("socket", "/run/aleph-browser/control.sock", "仅和 Aleph 共用的 Unix 套接字")
	binary := flag.String("chromium", "chromium", "Chromium 命令")
	dir := flag.String("profiles", "/profile/accounts", "仅浏览器可读的登录目录")
	flag.Parse()
	if !filepath.IsAbs(*dir) || !filepath.IsAbs(*socket) || filepath.Clean(*dir) == "/" || filepath.Dir(*socket) == "/" {
		log.Fatal("请设置专用的登录目录和通信目录")
	}
	shared := filepath.Dir(*socket)
	for _, d := range []string{*dir, shared} {
		if err := os.MkdirAll(d, 0700); err != nil {
			log.Fatal("无法创建工作目录")
		}
		if st, err := os.Stat(d); err != nil || st.Mode().Perm()&0077 != 0 {
			log.Fatal("浏览器工作目录权限应为 0700")
		}
	}
	if st, err := os.Lstat(*socket); err == nil && st.Mode()&os.ModeSocket != 0 {
		if con, e := net.DialTimeout("unix", *socket, time.Second); e == nil {
			_ = con.Close()
			log.Fatal("已有浏览器在使用这个套接字")
		}
		_ = os.Remove(*socket)
	}
	l, err := net.Listen("unix", *socket)
	if err != nil {
		log.Fatal("无法创建浏览器套接字")
	}
	defer l.Close()
	if err = os.Chmod(*socket, 0600); err != nil {
		log.Fatal("无法设置浏览器权限")
	}
	windows := map[string]*window{}
	for p := range publisher.Sites {
		windows[p] = &window{dir: shared, binary: *binary, profile: filepath.Join(*dir, p)}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	serve(ctx, l, windows, shared)
}
