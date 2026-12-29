package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/publisher"
)

func TestLoginFrameScope(t *testing.T) {
	red := publisher.Origin("xiaohongshu")
	const failed = "https://www.xiaohongshu.com/website-login/error"
	if err := checkFrame(red, red+"/login", ""); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ origin, url, unreachable, want string }{
		{red, failed + "?from=login#fragment", "", "login_error"},
		{red, failed + "/", "", "login_error"},
		{red, "about:blank", "", "loading"},
		{red, "chrome-error://chromewebdata/", "", "page_unavailable"},
		{red, red + "/login", red + "/login", "page_unavailable"},
		{red, "https://www.xiaohongshu.com/website-login/error/other", "", "outside"},
		{red, "https://example.com/?next=" + failed, "", "outside"},
		{red, red + ".example.com/login", "", "outside"},
		{publisher.Origin("douyin"), failed, "", "outside"},
	} {
		err := checkFrame(tc.origin, tc.url, tc.unreachable)
		for _, action := range []string{"view", "touch"} {
			if got := browserFailure(action, err); got != (publisher.Reply{State: tc.want}) {
				t.Errorf("%s 应只返回 %s，得到 %s", action, tc.want, got.State)
			}
		}
		if browserFailure("submit", err).State != "offline" {
			t.Fatal("切页后不能重试提交")
		}
	}
}

func TestDisplayIsolation(t *testing.T) {
	if os.Getenv("ALEPH_TEST_CHROMIUM") == "" || runtime.GOOS != "linux" {
		t.Skip("需要独立的 Chromium 测试容器")
	}
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	func() {
		first, stop, err := startDisplay()
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		second, stop, err := startDisplay()
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		if first[0] == second[0] || first[1] == second[1] {
			t.Fatal("显示器或认证文件未隔离")
		}
		for _, env := range [][]string{first, second} {
			path := strings.TrimPrefix(env[1], "XAUTHORITY=")
			if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0600 || filepath.Dir(path) != temp {
				t.Fatal("显示器认证文件未保存在私有临时文件中")
			}
			probe := exec.Command("xdpyinfo")
			probe.Env = append(os.Environ(), env...)
			if probe.Run() != nil {
				t.Fatal("无法连接自己的显示器")
			}
		}
		probe := exec.Command("xdpyinfo")
		probe.Env = append(os.Environ(), first[0], second[1])
		if probe.Run() == nil {
			t.Fatal("另一个显示器的认证文件不应生效")
		}
	}()
	if files, err := os.ReadDir(temp); err != nil || len(files) != 0 {
		t.Fatal("关闭后还有显示器临时文件")
	}
}

// 模拟切换扫码后进入另一个站点。即使对方同样显示登录框，也不能向它开放画面和操作。
func TestChromiumLoginRedirect(t *testing.T) {
	bin := os.Getenv("ALEPH_TEST_CHROMIUM")
	if bin == "" || runtime.GOOS != "linux" {
		t.Skip("需要独立的 Chromium 测试容器")
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<div class="login-container">登录</div>`))
	}))
	defer other.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><div class="login-container">
<div class="sso-login-wrapper" style="position:absolute;left:754px;top:223px;width:320px;height:374px">
<a href="` + other.URL + `/login" style="display:block;float:right;width:64px;height:64px">扫码登录</a>
</div></div>`))
	}))
	defer page.Close()
	const platform = "xiaohongshu"
	original := publisher.Sites[platform]
	publisher.Sites[platform] = page.URL + "/login"
	defer func() { publisher.Sites[platform] = original }()
	w := window{binary: bin, dir: t.TempDir(), profile: t.TempDir()}
	defer func() { w.browser.stop() }()
	wait := func(state string) publisher.Reply {
		t.Helper()
		until := time.Now().Add(6 * time.Second)
		for {
			rep := w.do(publisher.Command{Platform: platform, Action: "view"})
			if rep.State == state {
				return rep
			}
			if time.Now().After(until) {
				t.Fatalf("期望 %s，实际 %s", state, rep.State)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	open := func() {
		t.Helper()
		if r := w.do(publisher.Command{Platform: platform, Action: "open"}); r.State != "loading" {
			t.Fatal("无法打开登录页")
		}
		rep := wait("login")
		want := publisher.LoginPanel{X: 754.0 / viewW, Y: 223.0 / viewH, W: 320.0 / viewW, H: 374.0 / viewH}
		if rep.Screen == "" || rep.Panel == nil || *rep.Panel != want {
			t.Fatal("登录框取景不符")
		}
	}
	open()
	x, y := 1048.0/viewW, 243.0/viewH
	tap := publisher.Command{Platform: platform, Action: "touch", Touch: &publisher.Touch{X: x, Y: y, ToX: x, ToY: y}}
	if rep := w.do(tap); rep.State != "loading" {
		t.Fatal("切换扫码失败")
	}
	want := publisher.Reply{State: "outside"}
	if wait("outside") != want || w.do(tap) != want {
		t.Fatal("站外页面不能显示和操作")
	}
	open()
}
