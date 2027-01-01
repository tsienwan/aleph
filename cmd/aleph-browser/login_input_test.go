package main

import (
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/publisher"
)

// 只在无外网的测试容器内访问模拟创作页，核对用户看到的输入区域与实际接收数字的节点。
type loginFixture struct {
	t        *testing.T
	w        *window
	platform string
}

func openLogin(t *testing.T, platform, html string) *loginFixture {
	t.Helper()
	bin := os.Getenv("ALEPH_TEST_CHROMIUM")
	if bin == "" || runtime.GOOS != "linux" {
		t.Skip("需要独立的 Chromium 测试容器")
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(html))
	}))
	t.Cleanup(page.Close)
	original := publisher.Sites[platform]
	publisher.Sites[platform] = page.URL + "/login"
	t.Cleanup(func() { publisher.Sites[platform] = original })
	f := &loginFixture{t, &window{binary: bin, dir: t.TempDir(), profile: t.TempDir()}, platform}
	t.Cleanup(func() { f.w.browser.stop() })
	if f.do("open", nil).State != "loading" {
		t.Fatal("打开失败")
	}
	// 地址栏已经是登录页时，文档末尾的核验模板可能还没解析。等目标文档就绪，
	// 不重试后续会点击、填入或改变页面状态的测试操作。
	origin, _ := json.Marshal(page.URL)
	ready := "location.origin === " + string(origin) + " && document.readyState !== 'loading'"
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); {
		var out struct{ Result struct{ Value bool } }
		if err := f.w.browser.call("Runtime.evaluate", map[string]any{"expression": ready, "returnByValue": true}, &out); err == nil && out.Result.Value {
			return f
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("模拟登录页未完成解析")
	return nil
}

func (f *loginFixture) do(action string, fill *publisher.LoginFill) publisher.Reply {
	return f.w.do(publisher.Command{Platform: f.platform, Action: action, Fill: fill})
}

func (f *loginFixture) view() publisher.Reply {
	f.t.Helper()
	end := time.Now().Add(6 * time.Second)
	for {
		rep := f.do("view", nil)
		if rep.State == "login" || rep.State == "verify" {
			return rep
		}
		if time.Now().After(end) {
			f.t.Fatalf("读取登录页失败：%s", rep.State)
		}
		time.Sleep(60 * time.Millisecond)
	}
}

func (f *loginFixture) assertJS(expr string) {
	f.t.Helper()
	var out struct{ Result struct{ Value bool } }
	if err := f.w.browser.call("Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true}, &out); err != nil || !out.Result.Value {
		f.t.Fatal("模拟登录框状态不符")
	}
}

func TestChromiumSMSLogin(t *testing.T) {
	f := openLogin(t, "xiaohongshu", `<!doctype html><meta charset="utf-8"><style>
body{background:navy}.sso-login-wrapper{position:absolute;left:754px;top:223px;width:320px;height:374px;background:white}
input{display:block;height:40px} .line{height:15px;background:repeating-linear-gradient(to right,#000 0px .5px,#fff .5px 1px)}
</style><div class="login-container"><div class="sso-login-wrapper">
<div class="line"></div><h2>短信登录</h2>
<input id="tel" type="tel" placeholder="手机号">
<input id="code" type="text" placeholder="验证码" maxlength="6">
<button>发送验证码</button><button>登录</button>
<input id="secret" type="password" placeholder="验证码"><input hidden style="display:none" placeholder="手机号">
<script>window.clicks=0;window.edits=0;document.onclick=()=>clicks++;document.oninput=()=>edits++;</script>
</div></div>`)
	do, view, assertJS := f.do, f.view, f.assertJS
	// 同屏出现密码输入框时不可推断为短信登录。切回纯短信表单后才开放数字输入。
	password := view()
	if password.Phone != nil || password.SMS != nil || password.Dial != nil || password.Detail == "" {
		t.Fatal("密码表单应该只能查看，不能填入")
	}
	assertJS("(secret.style.display='none',true)")
	rep := view()
	if rep.Phone == nil || rep.SMS == nil || rep.Phone.ID == rep.SMS.ID || rep.Phone.W <= 0 || rep.Phone.Y >= rep.SMS.Y ||
		!sameField(rep.Phone, view().Phone) || rep.Screen == "" {
		t.Fatal("未识别两个独立、稳定的输入框")
	}
	img, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(rep.Detail)))
	if err != nil || img.Bounds().Dx() != 640 || img.Bounds().Dy() != 748 {
		t.Fatalf("双倍分辨率登录框无损截图不符：%v", err)
	}
	black, _, _, _ := img.At(4, 6).RGBA()
	white, _, _, _ := img.At(5, 6).RGBA()
	if black > 0x3000 || white < 0xc000 {
		t.Fatal("半像素细纹丢失，登录框可能仅被放大而没有重新绘制")
	}
	phone := &publisher.LoginFill{Kind: "phone", ID: rep.Phone.ID, Digits: "01234567890"}
	code := &publisher.LoginFill{Kind: "sms", ID: rep.SMS.ID, Digits: "001234"}
	swapped := *code
	swapped.ID = phone.ID
	if do("fill", &swapped).State != "field_changed" {
		t.Fatal("不能交叉使用标记")
	}
	phone.ID = view().Phone.ID
	if r := do("fill", phone); r != (publisher.Reply{State: "filled"}) || do("fill", phone).State != "field_changed" {
		t.Fatal("手机号应只能填入一次")
	}
	assertJS("tel.value==='01234567890' && edits===1 && clicks===0 && !code.value")
	assertJS("(tel.disabled=true,true)")
	locked := view()
	if locked.Phone != nil || locked.SMS == nil {
		t.Fatal("手机号锁定后仍应能填写短信码")
	}
	code.ID = locked.SMS.ID
	if do("fill", code).State != "filled" {
		t.Fatal("短信码填入失败")
	}
	assertJS("code.value==='001234' && edits===2 && clicks===0 && getComputedStyle(code).webkitTextSecurity==='disc'")
	assertJS("(tel.disabled=false,true)")
	r := view()
	data, _ := json.Marshal(r)
	if strings.Contains(string(data), phone.Digits) || strings.Contains(string(data), code.Digits) {
		t.Fatal("不能返回输入的数字")
	}
	phone.ID = r.Phone.ID
	assertJS("(tel.replaceWith(tel.cloneNode()),true)")
	if do("fill", phone).State != "field_changed" {
		t.Fatal("不能向替换过的输入框写入")
	}
	phone.ID = view().Phone.ID
	assertJS("(tel.readOnly=true,true)")
	if do("fill", phone).State != "field_changed" || view().Phone != nil {
		t.Fatal("不能使用只读字段")
	}
	assertJS("(tel.readOnly=false,code.type='password',true)")
	if view().SMS != nil {
		t.Fatal("不能把密码框当作短信码")
	}
	assertJS("(code.type='text',tel.after(tel.cloneNode()),true)")
	if view().Phone != nil {
		t.Fatal("不能使用不明确的输入框")
	}
	assertJS("(document.querySelectorAll('#tel')[1].remove(),true)")
	phone.ID = view().Phone.ID
	assertJS("(document.body.insertAdjacentHTML('beforeend','<div class=verify-modal style=height:20px>安全验证</div>'),true)")
	if do("fill", phone).State != "field_changed" || view().State != "verify" {
		t.Fatal("额外验证时不能写入")
	}
	assertJS("clicks===0 && edits===2")
}
