package main

import (
	"testing"

	"github.com/tsienwan/aleph/internal/publisher"
)

// 核验卡片里的标题、输入行和操作区可能由独立组件绘制。中心是空白，
// 登录页仍在后面，不能把内层样式类当成独立窗口，也不能误填后面的登录框。
const splitSMSCard = `(qr.click(),check.className="wide",
    check.replaceChildren(codeCard.content.cloneNode(true)),
    check.style.cssText="position:absolute;left:198px;top:160px;width:724px;height:480px",
    check.firstElementChild.textContent="接收短信验证码",
    destination.innerHTML="<span>验证码已发送至: </span><strong>000******00</strong>",
    otp.form.style.cssText="position:absolute;top:140px;left:182px;width:360px;height:52px;margin:0",
    otp.form.className="verify-modal-input",
    otp.style.cssText="width:200px;height:32px;flex:none",
    otp.nextElementSibling.textContent="49s后重新发送",
    check.lastElementChild.textContent="无法收到验证码？选择其他验证方式",
    check.lastElementChild.style.cssText="position:absolute;top:430px;width:100%",
    check.querySelector("footer").style.cssText="position:absolute;top:366px;left:182px;width:360px;margin:0",
    check.insertAdjacentHTML("beforeend",'<div id="space" class="verify-modal-spacer" style="position:absolute;top:212px;left:0;width:724px;height:100px"></div>'),true)`

func TestChromiumDouyinSMSCard(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(splitSMSCard)
	r := f.view()
	if r.ChallengeSMS == nil || r.Challenge == nil || r.SMS != nil || r.Phone != nil || r.Account != "" {
		t.Fatal("完整的短信卡片应直接提供填入入口，不能沿用底层登录框")
	}
	r = tapVerification(t, f, 480, 327)
	f.assertJS("document.activeElement===otp")
	if r.ChallengeSMS == nil || r.InputUnavailable || r.InputTap || r.Challenge == nil || r.Challenge.W != 724.0/viewW || r.Detail == "" {
		t.Fatalf("点按后，等待点按 %t，无法输入 %t，已取景 %t", r.InputTap, r.InputUnavailable, r.Challenge != nil)
	}
	id := r.ChallengeSMS.ID
	f.assertJS("(otp.nextElementSibling.textContent='8s后重新发送',true)")
	if again := f.view(); again.ChallengeSMS == nil || again.ChallengeSMS.ID != id {
		t.Fatal("倒计时不应打断核验输入")
	}
	if f.do("fill", &publisher.LoginFill{Kind: "sms", ID: id, Digits: "001234"}).State != "filled" {
		t.Fatal("核验框无法填入")
	}
	f.assertJS("otp.value==='001234' && !sms.value && !actions")
}

func TestChromiumDouyinSMSComponents(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	for _, tc := range []struct{ name, change string }{
		{"数字框在聚焦时隐藏独立占位文字", "otp.removeAttribute('maxlength'),otp.inputMode='numeric',otp.placeholder='',otp.insertAdjacentHTML('afterend','<span>请输入验证码</span>'),otp.onfocus=()=>otp.nextElementSibling.style.display='none'"},
		{"输入区是不可编辑的分组", "otp.form.contentEditable='false'"},
		{"遮罩与卡片是同级元素", `mask.style.position="static",mask.insertAdjacentHTML("afterbegin",'<div class="overlay-mask" style="position:absolute;inset:0"></div>')`},
		{"全屏应用容器同时包裹底层登录和前景核验", `mask.style.position="static",check.style.position="fixed",
			window.app=document.createElement("div"),app.style.cssText="position:fixed;inset:0",
			app.append(...document.body.children),document.body.append(app)`},
		{"分离的输入组件", `window.control=otp,window.host=document.createElement('div'),control.replaceWith(host),
			host.attachShadow({mode:'open'}).append(control),control.style.cssText='width:200px;height:32px;box-sizing:border-box'`},
		{"收件提示中有排版符号", `destination.innerHTML='<b>验证码已发送至：</b><span>000&#8206;******&#8207;00</span>'`},
		{"重发与图标遮挡部分输入行", `otp.form.insertAdjacentHTML("beforeend",
			'<button style="position:absolute;left:10px;top:0;width:65px;height:52px;margin:0"></button>'+
			'<button style="position:absolute;left:105px;top:0;width:104px;height:52px;margin:0">重新发送</button>')`},
	} {
		f.assertJS(splitSMSCard)
		f.assertJS("(" + tc.change + ",true)")
		r := tapVerification(t, f, 470, 326)
		field := r.ChallengeSMS
		if field == nil || r.Challenge == nil || field.X*viewW > 470 || (field.X+field.W)*viewW < 470 || r.InputTap || r.InputUnavailable {
			t.Fatalf("%s：未找到点中的核验框", tc.name)
		}
		if tc.name == "重发与图标遮挡部分输入行" && (field.X*viewW < 455 || (field.X+field.W)*viewW > 485) {
			t.Fatal("输入热区不能盖住图标或重发按钮")
		}
		if f.do("fill", &publisher.LoginFill{Kind: "sms", ID: field.ID, Digits: "001234"}).State != "filled" {
			t.Fatalf("%s：不能填入", tc.name)
		}
		f.assertJS("((document.querySelector('#otp')||control).value==='001234' && !sms.value && !actions)")
	}
}

func TestChromiumDouyinSMSCardGuards(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	for _, tc := range []struct{ name, change string }{
		{"对话框内没有收件人", "otp.form.setAttribute('role','dialog')"},
		{"发布编辑器区域", "otp.form.contentEditable='true'"},
		{"内容预览", "check.classList.add('preview')"},
		{"同页其他表单", "otp.setAttribute('form','different'),check.insertAdjacentHTML('beforeend','<form id=different></form>')"},
		{"开放组件还有另一个输入框", "check.append(document.createElement('span')),check.lastElementChild.attachShadow({mode:'open'}).append(document.createElement('input'))"},
		{"有第二个收件人", "destination.innerHTML+=' 和 000******11'"},
		{"密码框", "otp.type='password'"},
		{"被按钮遮住", `otp.form.insertAdjacentHTML('beforeend','<button style="position:absolute;inset:0;width:100%;height:100%;margin:0">重新发送</button>')`},
	} {
		f.assertJS(splitSMSCard)
		r := tapVerification(t, f, 480, 327)
		if r.ChallengeSMS == nil {
			t.Fatalf("%s：初始状态异常", tc.name)
		}
		f.assertJS("(" + tc.change + ",true)")
		if f.do("fill", &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}).State != "field_changed" {
			t.Fatalf("%s：复用了已失效的输入标记", tc.name)
		}
		f.assertJS("!otp.value && !sms.value && !actions")
	}
}

// 只有固定提示类别可以离开浏览器。不能因核验失败把掩码、输入标记或表单内容带回页面。
func TestChromiumDouyinSMSRefusal(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	for _, tc := range []struct{ reason, change string }{
		{"recipient", "destination.textContent='验证码已发送至您的手机'"},
		{"ambiguous", "check.insertAdjacentHTML('beforeend','<input style=\"position:absolute;bottom:0;left:0\">')"},
		{"focus", "otp.placeholder='',otp.onfocus=()=>otp.blur()"},
		{"focus", "otp.onfocus=()=>otp.blur()"},
		{"card", "otp.form.setAttribute('role','dialog')"},
		{"field", "otp.type='password'"},
		{"field", "otp.form.action='https://example.com/'"},
		{"hint", "otp.placeholder='账户密码'"},
		{"covered", "otp.readOnly=true"},
		{"context", "otp.form.insertAdjacentHTML('beforebegin','<article style=\"position:static\"></article>'),otp.form.previousElementSibling.append(otp.form)"},
	} {
		f.assertJS(splitSMSCard)
		f.assertJS("(" + tc.change + ",true)")
		r := tapVerification(t, f, 480, 327)
		if r.InputIssue != tc.reason || !r.InputUnavailable || r.InputTap || r.ChallengeSMS != nil || r.SMS != nil || r.Phone != nil {
			t.Fatalf("未正确区分验证码框不可用的情况 %s，等待点按 %t，不可用 %t，可填入 %t", tc.reason, r.InputTap, r.InputUnavailable, r.ChallengeSMS != nil)
		}
		f.assertJS("!otp.value && !sms.value && !actions")
	}
	f.assertJS(splitSMSCard)
	if r := f.view(); r.ChallengeSMS == nil || r.InputIssue != "" || r.InputUnavailable {
		t.Fatal("新窗口不能沿用上一步的提示")
	}
}

func TestChromiumDouyinSMSSlot(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(splitSMSCard)
	f.assertJS(`(window.shell=document.createElement('div'), check.replaceWith(shell),
		shell.style.cssText="position:fixed;inset:160px 198px",
		shell.attachShadow({mode:"open"}).append(codeCard.content.cloneNode(true)),
		window.field=shell.shadowRoot.querySelector("input"),
		field.style.cssText="position:absolute;left:190px;top:140px;width:220px;height:44px",
		shell.shadowRoot.append(document.createElement('slot')), true)`)
	r := tapVerification(t, f, 480, 327)
	if r.ChallengeSMS == nil {
		t.Fatal("开放组件内未识别核验框")
	}
	f.assertJS(`(shell.insertAdjacentHTML("beforeend",'<input style="display:block;width:180px;height:40px">'),true)`)
	if f.do("fill", &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}).State != "field_changed" || f.view().ChallengeSMS != nil {
		t.Fatal("插槽中还有可见控件时不能沿用核验标记")
	}
	f.assertJS("!field.value&&!sms.value&&!actions")
}

// 弹窗的插槽来自组件外部。收件提示和控件必须按实际投影位置一起核对。
func TestChromiumDouyinSMSDialogSlot(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(splitSMSCard)
	f.assertJS(`(window.shell=document.createElement('div'),check.replaceWith(shell),
		shell.attachShadow({mode:"open"}).innerHTML='<section role="dialog" style="position:fixed;inset:160px 198px"><slot></slot></section>',
		window.sheet=shell.shadowRoot.firstChild,
		sheet.prepend(codeCard.content.cloneNode(true)),window.field=sheet.querySelector("input"),
		field.style.cssText="position:absolute;left:190px;top:140px;width:220px;height:44px",true)`)
	for _, extra := range []string{"<input>", "<textarea></textarea>", "<div contenteditable></div>", "<span>000******11</span>", "000******11"} {
		r := tapVerification(t, f, 480, 327)
		if r.ChallengeSMS == nil {
			t.Fatal("未找到组件内唯一的短信框")
		}
		f.assertJS(`(shell.innerHTML='` + extra + `',true)`)
		if f.do("fill", &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}).State != "field_changed" || f.view().ChallengeSMS != nil {
			t.Fatal("未核对投射进弹窗的其他控件或收件提示", extra)
		}
		f.assertJS("!field.value&&!sms.value&&!actions&&(shell.replaceChildren(),true)")
	}
	f.assertJS(`(shell.append(sheet.querySelector("#destination"),field),true)`)
	r := tapVerification(t, f, 480, 327)
	if r.ChallengeSMS == nil || f.do("fill", &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}).State != "filled" {
		t.Fatal("插槽内的唯一收件提示和短信框应能正常使用")
	}
	f.assertJS("field.value==='001234'&&!sms.value&&!actions")
}
