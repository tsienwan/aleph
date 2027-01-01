package main

import (
	"testing"

	"github.com/tsienwan/aleph/internal/publisher"
)

// 同一张短信卡片既可能挂在页面根部，也可能仍在扫码和表单共用的登录容器里。
const smsInLogin = "(document.querySelector('article').append(mask)," + splitSMSCard + ")"

func TestChromiumDouyinSMSLogin(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(smsInLogin)
	before := f.view()
	if before.ChallengeSMS == nil || before.Challenge == nil || before.InputTap || before.Detail == "" {
		t.Fatal("完整的核验卡片应直接提供可输入的高清预览")
	}
	r := tapVerification(t, f, 452, 325)
	f.assertJS("document.activeElement===otp")
	after := f.view()
	if r.State != "verify" || r.ChallengeSMS == nil || r.Challenge == nil || r.SMS != nil || r.Phone != nil ||
		r.InputUnavailable || r.InputTap || r.InputIssue != "" || !sameField(r.ChallengeSMS, after.ChallengeSMS) {
		t.Fatalf("点按前提示 %t，点中后拒绝 %t，原因 %q，全景 %t，下次又提示点按 %t",
			before.InputTap, r.InputUnavailable, r.InputIssue, r.CenterDetail != "", after.InputTap)
	}
	if f.do("fill", &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}).State != "filled" {
		t.Fatal("应当能填入嵌在登录区域的核验卡片")
	}
	f.assertJS("otp.value==='001234'&&!sms.value&&!phone.value&&!actions")
}

func TestChromiumDouyinSMSLoginTap(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(smsInLogin)
	f.assertJS(`(otp.placeholder="",otp.removeAttribute("maxlength"),
		otp.insertAdjacentHTML("afterend","<span>请输入验证码</span>"),
		otp.onfocus=()=>otp.nextElementSibling.hidden=true,true)`)
	if r := f.view(); !r.InputTap || r.ChallengeSMS != nil || r.SMS != nil {
		t.Fatal("独立的提示文字不能代替本人点按")
	}
	r := tapVerification(t, f, 452, 325)
	if r.ChallengeSMS == nil || r.InputTap || r.InputUnavailable || r.SMS != nil || r.Phone != nil {
		t.Fatalf("点按后隐藏了提示文字，未识别短信框，原因 %q", r.InputIssue)
	}
	f.assertJS("(otp.nextElementSibling.nextElementSibling.textContent='重新发送',true)")
	if !sameField(r.ChallengeSMS, f.view().ChallengeSMS) {
		t.Fatal("倒计时结束不能打断输入")
	}
	code := &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}
	if f.do("fill", code).State != "filled" || f.do("fill", code).State != "field_changed" {
		t.Fatal("验证码只允许填入一次")
	}
	f.assertJS("otp.value==='001234'&&!sms.value&&!phone.value&&!actions")
}

func TestChromiumDouyinSMSLoginDialog(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(smsInLogin)
	// 扫码标题在核验卡片的上方，真正遮住标题的是卡片外的遮罩。
	f.assertJS(`(qr.style.top=form.style.top="100px",check.setAttribute("role","dialog"),
		document.elementFromPoint(608,110)===mask)`)
	if f.view().ChallengeSMS == nil || tapVerification(t, f, 452, 325).ChallengeSMS == nil {
		t.Fatal("外层遮罩不应截断内层对话框的核验")
	}
	f.assertJS(`(check.style.position="fixed",mask.after(check),true)`)
	if f.view().ChallengeSMS != nil || tapVerification(t, f, 452, 325).ChallengeSMS != nil {
		t.Fatal("无关的独立弹窗不属于扫码入口的遮罩")
	}
}

func TestChromiumDouyinSMSLoginFrame(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(`(document.querySelector("article").append(mask),qr.click(),
		qr.style.top=form.style.top="100px",
		mask.innerHTML='<iframe id="codeframe" style="position:fixed;left:198px;top:160px;width:724px;height:480px;border:none"></iframe>',
		window.loadCard=()=>{
			const doc=codeframe.contentDocument
			doc.body.style.margin=0
			doc.body.replaceChildren(codeCard.content.cloneNode(true))
			doc.querySelector("input").style.cssText="position:absolute;left:200px;top:140px;box-sizing:border-box;width:240px;height:44px"
		},loadCard(),
		document.elementFromPoint(608,110)===mask)`)
	r := tapVerification(t, f, 452, 325)
	if r.ChallengeSMS == nil || !sameField(r.ChallengeSMS, f.view().ChallengeSMS) {
		t.Fatal("应能点按遮罩里的核验子页面")
	}
	fill := &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}
	if f.do("fill", fill).State != "filled" || f.do("fill", fill).State != "field_changed" {
		t.Fatal("子页只允许一次填入")
	}
	f.assertJS(`codeframe.contentDocument.querySelector("input").value==="001234"&&!sms.value&&!phone.value&&!actions`)
	f.assertJS(`(mask.after(codeframe),loadCard(),true)`)
	if f.view().ChallengeSMS != nil || tapVerification(t, f, 452, 325).ChallengeSMS != nil {
		t.Fatal("不能放行遮罩外无关的子页面")
	}
}

func TestChromiumDouyinSMSLoginBoundary(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(smsInLogin)
	f.assertJS("((window.host=document.querySelector('article')),true)")
	for _, tc := range []struct{ name, change, restore string }{
		{"文章中的弹窗", "window.story=document.createElement('article'),host.append(story),story.append(mask)", "host.append(mask),story.remove()"},
		{"发布预览", "host.className='preview'", "host.className=''"},
		{"评论区", "host.className='comment'", "host.className=''"},
		{"编辑器", "host.contentEditable='true'", "host.removeAttribute('contenteditable')"},
		{"登录容器夹带编辑区", "host.insertAdjacentHTML('beforeend','<div contenteditable></div>')", "host.lastElementChild.remove()"},
		{"没有扫码入口", "qr.hidden=true", "qr.hidden=false"},
		{"没有登录表单", "byPassword.hidden=true", "byPassword.hidden=false"},
		{"登录栏错位", "qr.style.left='20px'", "qr.style.left=''"},
		{"短信框变密码框", "otp.type='password'", "otp.type='text'"},
		{"登录区出现第二个收件人", "destination.append('、000******01')", "destination.lastChild.remove()"},
	} {
		r := tapVerification(t, f, 452, 325)
		if r.ChallengeSMS == nil {
			t.Fatal("测试前核验框不可用", tc.name)
		}
		f.assertJS("(" + tc.change + ",true)")
		if f.do("fill", &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}).State != "field_changed" {
			t.Fatal("不能沿用旧输入标记", tc.name)
		}
		next := tapVerification(t, f, 452, 325)
		if next.ChallengeSMS != nil || next.SMS != nil || next.Phone != nil {
			t.Fatal("不能从不明确的登录区域取得输入权限", tc.name)
		}
		f.assertJS("!otp.value&&!sms.value&&!phone.value&&!actions&&(" + tc.restore + ",true)")
	}
}

func TestChromiumDouyinSMSLoginChanges(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(smsInLogin)
	// 弹窗后面仍能点到底层短信框。即使原站将焦点交给它也不能给它发输入标记。
	f.assertJS(`(mask.style.clipPath="inset(0 200px 0 0)",true)`)
	bottom := tapVerification(t, f, 950, 449)
	f.assertJS("document.activeElement===sms")
	if bottom.ChallengeSMS != nil || bottom.SMS != nil || bottom.Phone != nil {
		t.Fatal("不得把底层短信登录框当成二次核验框")
	}
	f.assertJS("(mask.style.clipPath='',true)")
	for _, change := range []string{
		"destination.textContent='验证码已发送至：000******11'",
		"form.replaceWith(form.cloneNode(true))",
		"document.body.append(mask)",
	} {
		r := tapVerification(t, f, 452, 325)
		if r.ChallengeSMS == nil {
			t.Fatal("核验未就绪")
		}
		f.assertJS("(" + change + ",true)")
		if f.do("fill", &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}).State != "field_changed" {
			t.Fatal("收件人、登录表单或弹窗挂载位置改变后不能复用原标记", change)
		}
		f.assertJS("!otp.value&&!sms.value&&!phone.value&&!actions")
	}
}
