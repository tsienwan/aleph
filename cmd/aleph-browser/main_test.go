package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/publisher"
)

func TestRestrictedMedia(t *testing.T) {
	dir := t.TempDir()
	p := publisher.Post{Platform: "xiaohongshu", Account: "测试用户", Title: "测试", Media: []publisher.Media{{Type: "image/png", Size: 4}}}
	c := publisher.Command{Action: "upload", Platform: p.Platform, Job: "send_123456789012", Post: &p}
	if err := os.Mkdir(filepath.Join(dir, c.Job), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, c.Job, "01.png"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := mediaFiles(dir, c); err != nil {
		t.Fatal(err)
	}
	c.Job = "../files"
	if _, err := mediaFiles(dir, c); err == nil {
		t.Fatal("接受了外部路径")
	}
}

// 在无网络的浏览器镜像内运行。只用本地测试页和临时用户目录，不访问实际平台。
func TestChromiumPipe(t *testing.T) {
	bin := os.Getenv("ALEPH_TEST_CHROMIUM")
	if bin == "" || runtime.GOOS != "linux" {
		t.Skip("需要独立的 Chromium 测试容器")
	}
	home := t.TempDir()
	dir := t.TempDir()
	const platform = "xiaohongshu"
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html;charset=utf-8")
		_, _ = w.Write([]byte(testPage))
	}))
	defer fake.Close()
	saved := publisher.Sites[platform]
	publisher.Sites[platform] = fake.URL + "/publish/publish"
	defer func() { publisher.Sites[platform] = saved }()
	sock := publisher.Socket(filepath.Join(dir, "control.sock"))
	l, err := net.Listen("unix", string(sock))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		serve(ctx, l, map[string]*window{platform: {dir: dir, binary: bin, profile: filepath.Join(home, platform)}}, dir)
		close(stopped)
	}()
	defer func() { cancel(); <-stopped }()
	var post *publisher.Post
	var job, profile string
	var touch *publisher.Touch
	step := func(action string, expected ...string) publisher.Reply {
		t.Helper()
		until := time.Now().Add(6 * time.Second)
		for {
			rep, err := sock.Call(ctx, publisher.Command{Action: action, Platform: platform, Profile: profile, Touch: touch, Job: job, Post: post})
			if err != nil {
				t.Fatal(action, err)
			}
			for _, s := range expected {
				if rep.State == s {
					return rep
				}
			}
			if (rep.State != "loading" && rep.State != "waiting" || time.Now().After(until)) || action == "submit" {
				t.Fatalf("%s 期望 %v，实际 %s", action, expected, rep.State)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	// 登录框内切换方式时地址不变，手机号输入框和登录按钮都会消失。
	login := func() {
		t.Helper()
		step("open", "loading")
		for _, stage := range []string{"手机号", "二维码", "过期刷新", "手机确认"} {
			if screen := step("view", "login"); len(screen.Screen) < 500 {
				t.Fatalf("%s阶段没有登录画面", stage)
			}
			touch = &publisher.Touch{X: 0.05, Y: 0.04, ToX: 0.05, ToY: 0.04}
			step("touch", "loading")
			touch = nil
		}
	}
	login()
	if rep := step("view", "account"); rep.Account != "青山" || rep.Screen != "" {
		t.Fatal("登录后泄露画面或账号不符")
	}
	touch = &publisher.Touch{X: 0.05, Y: 0.04, ToX: 0.05, ToY: 0.04}
	step("touch", "account")
	touch = nil
	// 登录交互后，旧页面设置的离开提示不能卡住用户明确要求的重新打开。
	step("open", "loading")
	step("view", "account")
	// 同一平台换号时不能继承另一个登录目录。切回后也不应丢失之前的登录。
	const second = "acct_1234567890abcdef12345678"
	profile = second
	step("probe", "closed")
	login()
	step("view", "account")
	profile = ""
	step("view", "closed")
	step("open", "loading")
	step("view", "account")
	profile = second
	step("forget", "forgotten")
	if _, e := os.Stat(filepath.Join(home, platform+"-"+second)); !os.IsNotExist(e) {
		t.Fatal("第二个账号未清除")
	}
	profile = ""
	step("view", "account")
	job = "send_123456789012"
	if err = os.Mkdir(filepath.Join(dir, job), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, job, "01.png"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	post = &publisher.Post{Platform: platform, Account: "其他用户", Title: "测试\u00a0标题", Caption: "今天\u200b天气很好。\n\n#测试", Media: []publisher.Media{{Type: "image/png", Size: 4}}}
	step("upload", "changed")
	post.Account = "青山"
	// 这次打开后平台先回到了首页，必须自己回到创作页。
	step("upload", "loading")
	step("upload", "uploaded")
	// 少一份预览时禁止写入或提交。
	post.Media = append(post.Media, post.Media[0])
	step("write", "waiting")
	post.Media = post.Media[:1]
	step("write", "editing")
	original := post.Caption
	post.Caption = "今天天气很好。\n#测试"
	step("write", "mismatch")
	post.Caption = original
	step("write", "ready")
	step("submit", "clicked")
	step("submit", "unsafe")
	step("receipt", "success")
	post = nil
	job = ""
	step("forget", "forgotten")
	step("view", "closed")
	if _, err = os.Stat(filepath.Join(home, platform)); !os.IsNotExist(err) {
		t.Fatal("登录目录仍存在")
	}
}

const testPage = `<!doctype html><meta charset="utf-8"><title>创作页测试</title>
<style>button{height:90px; width:220px} [contenteditable]{min-height:40px}</style>
<div id=login>
<div><button onclick="next(this)">使用二维码登录</button><input placeholder="输入手机号"></div>
<div class=login-box hidden><canvas width=220 height=90 onclick="next(this)"></canvas><p>使用小红书 App 扫码登录</p></div>
<div class=qrcode-container hidden><button onclick="next(this)">点击刷新</button><p>二维码已过期</p></div>
<div class=login-box hidden><button onclick="window.onbeforeunload=()=>true;localStorage.signed='yes';showPage()">确认</button><p>已扫码，请在手机上确认登录</p></div>
</div>
<section hidden><header><div class=user-name>青山</div></header>
<div class=qrcode-container><canvas></canvas>扫码分享</div>
<div class=preview><div class=login-box>使用小红书 App 扫码登录</div></div>
<input class=upload-input type=file accept="image/png" onchange="if(this.files.length===1)document.querySelector('article').hidden=false">
<article hidden><div class=img-preview-area><div class=pr><div class=upload-item>图片</div></div></div><input placeholder="填写标题"><div contenteditable=true role=textbox></div>
<button onclick="document.querySelector('output').textContent='发布成功'">发布</button>
<output role=status></output></article></section>
<script>
function next(el){const panel=el.parentElement;panel.hidden=true;panel.nextElementSibling.hidden=false}
function showPage(){document.getElementById("login").remove();document.querySelector("section").hidden=false}
if(localStorage.signed==="yes"){showPage();
if(!sessionStorage.jumped){sessionStorage.jumped="1";history.replaceState(null,"","/new/home")}}</script>`

func TestBadControlPacket(t *testing.T) {
	var cmd publisher.Command
	if err := readPacket(strings.NewReader(`{"action":"open","url":"https://example.com/"}`), &cmd); err == nil {
		t.Fatal("接受了任意地址")
	}
	if err := json.Unmarshal([]byte(`{"action":"upload","platform":"xiaohongshu"}`), &cmd); err != nil || cmd.Valid() {
		t.Fatal("未授权上传")
	}
}

func TestSweepInterruptedUploads(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	past := now.Add(-2 * time.Hour)
	area := func(s string) string {
		path := filepath.Join(root, s)
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	age := func(path string) {
		if err := os.Chtimes(path, past, past); err != nil {
			t.Fatal(err)
		}
	}
	write := func(dir, name string, old bool) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("测试"), 0600); err != nil {
			t.Fatal(err)
		}
		if old {
			age(path)
		}
		return path
	}
	expired := area("send_" + strings.Repeat("a", 24))
	write(expired, "01.mp4", true)
	age(expired)
	keep := area("send_" + strings.Repeat("b", 24))
	keepOther := write(keep, "原始文件.jpg", true)
	keepNew := write(keep, "03.jpg", false)
	old := write(keep, "01.png", true)
	age(keep)
	active := area("send_" + strings.Repeat("c", 24))
	keepActive := write(active, "02.webp", true)
	other := area("send_example")
	keepOtherJob := write(other, "01.mov", true)
	age(other)
	if runtime.GOOS != "windows" {
		link := filepath.Join(root, "send_"+strings.Repeat("d", 24))
		if err := os.Symlink(other, link); err != nil {
			t.Fatal(err)
		}
	}
	sweepUploads(root, now)
	for _, p := range []string{expired, old} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("过期的投稿素材仍存在 %s", p)
		}
	}
	for _, p := range []string{keepOther, keepNew, keepActive, keepOtherJob} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("误删了文件 %s: %v", p, err)
		}
	}
}
