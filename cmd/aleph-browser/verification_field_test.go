package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/publisher"
)

// 模拟扫码后仍保留底层登录列，核验卡片使用分段文案、独立占位文字和隐藏的统计框。
// 正中是空白，手机号和验证码都不能用底层表单的输入标记。
const layeredCode = `(qr.click(),check.replaceChildren(codeCard.content.cloneNode(true)),
  check.className="wide",check.style.position="absolute",
  check.firstElementChild.innerHTML="<span>接收短信</span> <span>验证码</span>",
  destination.textContent="验证码已发送到您的手机：+86 000 **** 0000",
  otp.placeholder="",otp.style.cssText="position:absolute;left:190px;top:140px;width:220px;height:44px",
  otp.nextElementSibling.textContent="重新获取",
  otp.insertAdjacentHTML("afterend","<span>请输入验证码</span>"),
  check.insertAdjacentHTML("beforeend","<iframe hidden></iframe>"),true)`

func tapVerification(t *testing.T, f *loginFixture, x, y float64) publisher.Reply {
	t.Helper()
	tap := publisher.Touch{X: x / viewW, Y: y / viewH, ToX: x / viewW, ToY: y / viewH}
	if f.w.do(publisher.Command{Platform: "douyin", Action: "touch", Touch: &tap}).State != "loading" {
		t.Fatal("未能点按核验窗口")
	}
	return f.view()
}

func TestChromiumDouyinVerificationTap(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(layeredCode)
	r := f.view()
	if r.State != "verify" || !r.InputTap || r.InputUnavailable || r.ChallengeSMS != nil || r.SMS != nil || r.Phone != nil || r.Screen == "" {
		t.Fatal("尚未点按时不应选中无输入提示的控件")
	}
	f.assertJS("(otp.focus(),true)")
	if f.view().ChallengeSMS != nil {
		t.Fatal("页面自行聚焦不能代替本人点按")
	}
	r = tapVerification(t, f, 480, 327)
	f.assertJS("document.activeElement===otp")
	if r.ChallengeSMS == nil || r.SMS != nil || r.Phone != nil || r.InputUnavailable {
		t.Fatalf("点中短信框后仍未返回可输入区域，核验窗口 %v，不可输入 %v，全景 %v", r.Challenge, r.InputUnavailable, r.CenterDetail != "")
	}
	if next := f.view().ChallengeSMS; next == nil || next.ID != r.ChallengeSMS.ID {
		t.Fatal("只读轮询不应重置正在输入的验证码")
	}
	fill := &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}
	if f.do("fill", fill).State != "filled" || f.do("fill", fill).State != "field_changed" {
		t.Fatal("本人选中的验证码只能填入一次")
	}
	f.assertJS("otp.value==='001234'&&!sms.value&&!actions&&getComputedStyle(otp).webkitTextSecurity==='disc'")
}

func TestChromiumDouyinVerificationSelection(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	for _, tc := range []struct{ name, change string }{
		{"焦点转移", "otp.blur()"},
		{"切换账号", "destination.textContent='验证码已发送至 000****0011'"},
		{"同位置换框", "otp.replaceWith(otp.cloneNode()),otp.focus()"},
		{"页面内容", "mask.className='comment'"},
		{"点后遮挡", "otp.style.visibility='hidden'"},
		{"额外的收件人", "destination.textContent+='、000****0011'"},
		{"额外的输入框", "otp.after(otp.cloneNode())"},
		{"组件内有另一个输入框", "check.append(document.createElement('div')),check.lastElementChild.attachShadow({mode:'open'}).append(document.createElement('input'))"},
		{"密码管理器", "otp.autocomplete='current-password'"},
		{"站外表单", "otp.form.action='https://example.com/'"},
		{"短信以外的数字", "otp.placeholder='支付密码'"},
	} {
		f.assertJS("(mask.className='',true)")
		f.assertJS(layeredCode)
		r := tapVerification(t, f, 480, 327)
		if r.ChallengeSMS == nil {
			t.Fatal("核验输入框未就绪", tc.name)
		}
		f.assertJS("(" + tc.change + ",true)")
		if f.do("fill", &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}).State != "field_changed" {
			t.Fatal("错误地沿用之前的输入标记", tc.name)
		}
		f.assertJS("!otp.value&&!sms.value&&!actions")
	}
}

func TestChromiumDouyinVerificationLayout(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(layeredCode)
	f.assertJS(`(otp.placeholder="请输入短信验证码",check.firstElementChild.textContent="接收短信 验证码",true)`)
	if f.view().ChallengeSMS == nil {
		t.Fatal("分段文案和隐藏框不应阻止识别前景验证码框")
	}
	f.assertJS(`(window.shell=document.createElement('div'),check.replaceWith(shell),
		shell.attachShadow({mode:"open"}).append(document.querySelector('#codeCard').content.cloneNode(true)),
		shell.style.cssText="position:fixed;inset:160px 198px;background:white",
		window.field=shell.shadowRoot.querySelector("input"),
		field.style.cssText="position:absolute;left:190px;top:140px;width:220px;height:44px",true)`)
	r := tapVerification(t, f, 480, 327)
	if r.ChallengeSMS == nil {
		t.Fatal("开放的组件内未找到被点中的验证码框")
	}
	f.assertJS(`(shell.className="preview",true)`)
	if f.do("fill", &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}).State != "field_changed" {
		t.Fatal("组件上层变为内容预览后仍可填写")
	}
	f.assertJS("!field.value&&!sms.value&&!actions")
}

func TestChromiumDouyinVerificationOverlay(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(layeredCode)
	f.assertJS(`(mask.style.position='absolute',true)`)
	if r := tapVerification(t, f, 620, 440); !r.InputTap || r.InputUnavailable || r.ChallengeSMS != nil {
		t.Fatal("点在核验页空白处不应误报验证码框不可用")
	}
	if r := tapVerification(t, f, 480, 327); r.ChallengeSMS == nil {
		t.Fatal("未识别覆盖原扫码入口的全屏核验层")
	}
	f.assertJS(`(mask.style.position='',otp.blur(),true)`)
	// 平台的原生标签覆盖在输入框上，输入框旁还有“信任此设备”的复选框。
	// 卡片靠上，窗口正中是空白。页面聚焦后会把占位文字隐藏。
	f.assertJS(`(check.style.cssText='position:absolute;top:38px;height:320px',
	  otp.parentElement.nextElementSibling.style.marginTop='35px',
	  otp.insertAdjacentHTML('afterend','<label for="otp" style="position:absolute;left:190px;top:140px;width:220px;height:44px;background:white">请输入验证码</label><input type="checkbox" id="trusted">'),
	  otp.onfocus=()=>otp.nextElementSibling.style.visibility='hidden',true)`)
	if r := f.view(); r.ChallengeSMS != nil || r.State != "verify" {
		t.Fatal("偏移的卡片未被点按时不得主动选择控件")
	}
	r := tapVerification(t, f, 480, 200)
	if r.ChallengeSMS == nil || r.Challenge == nil || r.Challenge.Y != 38.0/viewH {
		t.Fatal("未按实际点中的卡片定位")
	}
	f.assertJS("document.activeElement===otp&&!trusted.checked")
	f.assertJS("(otp.replaceWith(otp.cloneNode()),otp.focus(),true)")
	if r := f.view(); r.ChallengeSMS != nil {
		t.Fatal("新节点自行聚焦复用了上一轮点按")
	}
}

// 浏览器默认边框不属于子页的坐标系。验证页可能在独立进程中，
// 取景、点按、重复轮询和填入都必须命中同一个控件。
func TestChromiumDouyinVerificationTapFrame(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html;charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><style>body{margin:0}
			#card{position:fixed;left:198px;top:160px;width:724px;height:480px}
			#otp{position:absolute;left:190px;top:140px;width:220px;height:44px}
			</style><div id="card">` + douyinCodeCard + `<iframe hidden></iframe></div>
			<script>
			otp.placeholder=""
			otp.onclick=()=>parent.postMessage("click","*")
			otp.addEventListener("input",()=>{
				if(otp.value==="001234")parent.postMessage("filled","*")
			})
			window.onload=()=>parent.postMessage("ready","*")
			</script>`))
	}))
	t.Cleanup(srv.Close)
	site := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	original := verificationOrigins
	defer func() { verificationOrigins = original }()
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(`(mask.hidden=false,mask.innerHTML='<iframe id="codeframe" style="position:fixed;inset:0;width:100%;height:100%;border:2px solid"></iframe>',
		 window.onmessage=e=>window.signal=e.data,codeframe.src='` + site + `/verify',true)`)
	waitVerificationSignal(t, f, "ready")
	if r := tapVerification(t, f, 480, 327); !r.InputUnavailable || r.ChallengeSMS != nil || r.InputTap {
		t.Fatal("点按不能给未经核实的子页授权")
	}
	verificationOrigins[0] = site
	f.assertJS(`(window.signal="",true)`)
	if r := f.view(); !r.InputTap || r.ChallengeSMS != nil || r.Challenge == nil || r.Detail == "" || r.InputUnavailable {
		t.Fatal("核验后应先放大卡片，等待本人重新点按")
	}
	// 紧跟局部截图立即点击，不能把裁剪偏移量算进点击位置。
	tap := tapVerification(t, f, 480, 327)
	if tap.ChallengeSMS == nil {
		t.Fatalf("子页点按未选中核验框，等待点按 %v，不可输入 %v", tap.InputTap, tap.InputUnavailable)
	}
	waitVerificationSignal(t, f, "click")
	if tap.ChallengeSMS.X != 390.0/viewW || !sameField(tap.ChallengeSMS, f.view().ChallengeSMS) {
		t.Fatalf("子页核验框位置或标记错误，横坐标 %g", tap.ChallengeSMS.X*viewW)
	}
	f.assertJS(`(window.signal="",codeframe.src=codeframe.src,true)`)
	waitVerificationSignal(t, f, "ready")
	if r := f.view(); !r.InputTap || r.ChallengeSMS != nil {
		t.Fatal("子页换文档后复用了旧坐标")
	}
	r := tapVerification(t, f, 480, 327)
	if r.ChallengeSMS == nil || r.ChallengeSMS.ID == tap.ChallengeSMS.ID ||
		f.do("fill", &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}).State != "filled" {
		t.Fatal("重新点按后未能填入核验码")
	}
	waitVerificationSignal(t, f, "filled")
	f.assertJS("!sms.value&&!actions")
}
