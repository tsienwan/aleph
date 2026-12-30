package main

import (
	"encoding/base64"
	"image/png"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/publisher"
)

// 模拟扫码后原登录两栏仍在，平台把核验选项叠在正中。弹窗内的昵称不能用于关联账号。
const loginChallengePage = loginColumnsPage + `
<style>
#mask{position:fixed;inset:0;background:#0008}
#check{position:fixed;left:380px;top:160px;width:360px;height:480px;background:#f6f6f8;text-align:center;border:none}
#check .user-name{padding:48px 0}
#check button{display:block;margin:12px auto;width:320px;height:74px;background:white;font-size:18px}
</style>
<div id="mask" hidden>
  <div id="check">
    <div class="user-info"><div class="user-name">待核验的昵称</div></div>
    <button>风险验证</button><button>短信验证码</button><button id="confirm">抖音验证</button>
  </div>
</div>
<script>
document.querySelector('#qr').onclick=()=>mask.hidden=false
document.querySelector('#confirm').onclick=()=>{
  history.replaceState(null,'','/creator-micro/home')
  document.body.innerHTML='<header><span class="user-name">云海游记</span></header>'
}
</script>`

func TestChromiumDouyinChallenge(t *testing.T) {
	f := openLogin(t, "douyin", loginChallengePage)
	login := f.view()
	if login.State != "login" || login.Phone == nil || login.QR == nil {
		t.Fatal("隐藏的核验选项不应影响扫码和手机登录")
	}
	f.assertJS("(document.querySelector('#qr').click(),true)")
	if r := f.do("probe", nil); r.State != "verify" || r.Account != "" || r.Screen != "" {
		t.Fatalf("扫码后应等待本人核验，实际为 %s", r.State)
	}
	if f.do("fill", &publisher.LoginFill{Kind: "phone", ID: login.Phone.ID, Digits: "123"}).State != "field_changed" {
		t.Fatal("不得向核验画面后方的表单填入")
	}
	r := f.view()
	if r.State != "verify" || r.Screen == "" || r.Panel != nil || r.QR != nil || r.QRDetail != "" ||
		r.Phone != nil || r.SMS != nil || r.Keyboard || r.Dial != nil || r.Account != "" {
		t.Fatal("核验时只能显示当前核验画面")
	}
	expected := publisher.LoginPanel{X: 380.0 / viewW, Y: 160.0 / viewH, W: 360.0 / viewW, H: 480.0 / viewH}
	if !samePanel(r.Challenge, &expected) || r.Detail == "" {
		t.Fatal("应完整显示身份核验卡片，不能只显示扫码区或单个选项")
	}
	f.assertJS("!phone.value && !actions")
	// 真实手势仍相对整个视口，点第三个选项后由模拟平台进入创作首页。
	tap := publisher.Touch{X: 0.5, Y: 0.62, ToX: 0.5, ToY: 0.62}
	if f.w.do(publisher.Command{Platform: "douyin", Action: "touch", Touch: &tap}).State != "loading" {
		t.Fatal("核验选项不可点击")
	}
	if done := f.do("view", nil); done.State != "account" || done.Account != "云海游记" || done.Screen != "" {
		t.Fatalf("验证完成后应只返回创作页的账号，实际为 %s", done.State)
	}
}

func TestChromiumDouyinVerificationFrame(t *testing.T) {
	f := openLogin(t, "douyin", loginChallengePage)
	if f.view().QR == nil {
		t.Fatal("未出现扫码入口")
	}
	// 沙箱嵌入页没有同源访问权限，也没有可识别的类名、网址或标题。
	f.assertJS(`(mask.innerHTML='<iframe id="check" sandbox srcdoc="<p>请选择一种方式</p>"></iframe>',mask.hidden=false,true)`)
	r := f.view()
	if r.State != "verify" || r.QR != nil || r.Panel != nil || r.Challenge == nil || r.Challenge.W != 360.0/viewW || r.Detail == "" {
		t.Fatal("独立核验页应按可见外框取景")
	}
	f.assertJS("(qr.style.left='0px',true)")
	if offset := f.view(); offset.State != "verify" || !samePanel(offset.Challenge, r.Challenge) || offset.Detail == "" {
		t.Fatal("扫码标题只被外层遮罩覆盖时仍应按嵌入页取景")
	}
	f.assertJS("(qr.style.left='',true)")
	f.assertJS("(check.style.cssText='inset:0;width:100%;height:100%',true)")
	r = f.view()
	if r.State != "verify" || r.Screen == "" || r.Detail != "" || r.Panel != nil || r.Challenge != nil || r.QR != nil {
		t.Fatal("无法定位内部卡片时应显示完整视口")
	}
	img, err := png.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(r.CenterDetail)))
	if err != nil || img.Width != 512 || img.Height != 512 {
		t.Fatal("全屏核验页应有可供本人放大的无损中央图")
	}
	f.assertJS("(mask.hidden=true,true)")
	if again := f.view(); again.State != "login" || again.QR == nil || again.Challenge != nil || again.Phone == nil || again.CenterDetail != "" {
		t.Fatal("取消核验后应恢复当前登录方式")
	}
}

func TestChromiumDouyinChallengeAfterRedirect(t *testing.T) {
	f := openLogin(t, "douyin", loginChallengePage)
	f.view()
	// 有的平台先切换地址和卸载登录表单，核验卡片还没有关闭。
	f.assertJS(`(history.replaceState(null,'','/creator-micro/home'),document.querySelector('article').remove(),mask.hidden=false,true)`)
	if state := f.do("probe", nil).State; state != "verify" {
		t.Fatalf("切换地址不能把核验窗口内的昵称识别为登录成功，实际为 %s", state)
	}
	f.assertJS("(check.querySelectorAll('button')[1].textContent='短信验证',true)")
	if state := f.do("probe", nil).State; state != "verify" {
		t.Fatalf("短信验证的简写也应识别为核验选项，实际为 %s", state)
	}
	post := &publisher.Post{Platform: f.platform, Account: "待核验的昵称", Title: "测试", Media: []publisher.Media{{Type: "image/png", Size: 4}}}
	for _, action := range []string{"upload", "write", "submit", "receipt"} {
		r := f.w.do(publisher.Command{Platform: f.platform, Job: "send_123456789012", Post: post, Action: action})
		if r.State != "verify" || r.Account != "" || r.Screen != "" || r.Challenge != nil {
			t.Fatalf("核验期间不应继续投稿或提供画面：%s，实际为 %s", action, r.State)
		}
	}
	// 选择一种方式后可能不再显示核验文案，弹窗里的昵称仍不能作为登录依据。
	f.assertJS(`(check.querySelectorAll('button').forEach(b=>b.style.display='none'),true)`)
	if r := f.do("view", nil); r.State != "identity" || r.Account != "" || r.Screen != "" {
		t.Fatalf("核验中间页不能用弹窗身份关联账号，实际为 %s", r.State)
	}
	f.assertJS(`(check.setAttribute('aria-modal','true'),check.style.left='8px',true)`)
	if r := f.do("probe", nil); r.State != "identity" || r.Account != "" {
		t.Fatalf("偏离视口中心的对话框也不能提供登录身份，实际为 %s", r.State)
	}
	f.assertJS(`(check.removeAttribute('aria-modal'),check.style.left='',check.querySelectorAll('button').forEach(b=>b.style.display=''),true)`)
	// 同样的字出现在作品预览里不能开放截图或远程点击。
	f.assertJS(`(mask.className='preview',mask.setAttribute('role','dialog'),document.body.insertAdjacentHTML('beforeend','<header><span class="user-name">云海游记</span></header>'),true)`)
	if r := f.do("view", nil); r.State != "account" || r.Account != "云海游记" || r.Screen != "" {
		t.Fatal("文稿不应被识别为身份核验")
	}
}
