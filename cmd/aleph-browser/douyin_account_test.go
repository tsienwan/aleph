package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/publisher"
)

// 用模拟创作页复现扫码、短信风控、回首页三个不同阶段。每层都有可能显示昵称。
const douyinHomeCard = `<main class="creator-home-redesign">
  <div class="header-test"><div class="left-test"><div class="name-test">云海游记</div></div>
  <div class="unique_id-test">抖音号：sample_id</div></div>
  <article><span class="user-name">作品的作者</span></article>
</main>`

const douyinCodeCard = `<h2>接收短信验证码</h2>
  <div id="destination">验证码已发送至: 000******00</div>
  <form><input id="otp" maxlength="6" placeholder="请输入验证码"><span>13s后重新发送</span></form>
  <footer><button id="cancel">取消</button><button id="finish">验证</button></footer>
  <div>无法收到验证码？换其他验证方式</div>`

const douyinSMSPage = loginChallengePage + `
<style>
#check.wide{left:198px;width:724px;background:white;border-radius:18px}
.wide form{margin:30px auto;background:#f1f1f2;width:370px;display:flex;align-items:center;padding:10px}
.wide input{height:44px;flex:1;border:0}
#check.wide footer{display:flex;width:408px;margin:136px auto 0}
#check.wide button{background:#efefef;width:184px;height:44px}
#check.wide #finish{background:#ee3150;color:white}
</style>
<template id="codeCard">` + douyinCodeCard + `</template>
<template id="homeCard">` + douyinHomeCard + `</template>
<script>
check.querySelectorAll('button')[1].textContent='扫码验证'
document.querySelector('#confirm').textContent='短信验证码'
document.querySelector('#confirm').onclick=()=>{
  check.className='wide'
  check.replaceChildren(codeCard.content.cloneNode(true))
  document.querySelector('#finish').onclick=()=>{
    actions++
    if(otp.value.length!==6)return
    history.replaceState(null,'','/creator-micro/home')
    document.body.replaceChildren(homeCard.content.cloneNode(true))
  }
}
</script>`

func TestChromiumDouyinVerificationSMS(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	login := f.view()
	if login.SMS == nil {
		t.Fatal("模拟登录页缺少短信登录框")
	}
	f.assertJS("(qr.click(),document.querySelector('#confirm').click(),true)")
	r := f.view()
	if r.State != "verify" || r.ChallengeSMS == nil || r.Challenge == nil || r.Challenge.W != 724.0/viewW ||
		r.Account != "" || r.Phone != nil || r.SMS != nil || r.Dial != nil || r.Keyboard || r.QR != nil {
		t.Fatal("二次核验应只开放前景短信码框")
	}
	if f.do("open", nil).State != "loading" || f.view().ChallengeSMS == nil {
		t.Fatal("重新打开同一个账号不应重置核验页")
	}
	if probe := f.do("probe", nil); probe.State != "verify" || probe.ChallengeSMS != nil || probe.Screen != "" {
		t.Fatal("纯账号检查不应泄露输入标记和画面")
	}
	fill := &publisher.LoginFill{ID: login.SMS.ID, Kind: "sms", Digits: "001234"}
	if f.do("fill", fill).State != "field_changed" {
		t.Fatal("不可使用底层登录框的标记")
	}
	edit := f.view().ChallengeSMS
	if edit == nil || edit.ID == login.SMS.ID {
		t.Fatal("短信核验框和短信登录框必须分开")
	}
	fill.ID = edit.ID
	f.assertJS("(otp.nextElementSibling.textContent='8s后重新发送',true)")
	if same := f.view().ChallengeSMS; same == nil || same.ID != edit.ID {
		t.Fatal("倒计时更新不能打断本人输入")
	}
	if f.do("fill", fill).State != "filled" || f.do("fill", fill).State != "field_changed" {
		t.Fatal("核验码只能填入一次")
	}
	f.assertJS("otp.value==='001234' && !sms.value && !actions && getComputedStyle(otp).webkitTextSecurity==='disc'")
	metadata := f.view()
	metadata.Screen, metadata.Detail = "", ""
	data, err := json.Marshal(metadata)
	if err != nil || strings.Contains(string(data), fill.Digits) || strings.Contains(string(data), "000******00") {
		t.Fatal("不能回传核验码或目标号码")
	}
	f.assertJS("(finish.click(),true)")
	if done := f.do("view", nil); done.State != "account" || done.Account != "云海游记" || done.Screen != "" || done.ChallengeSMS != nil {
		t.Fatalf("应识别新版创作首页，实际为 %s", done.State)
	}
}

func TestChromiumDouyinVerificationChanges(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS("(qr.click(),document.querySelector('#confirm').click(),true)")
	for _, tc := range []struct {
		name, change string
		newField     bool
	}{
		{"换收件人", "destination.textContent='验证码发送至：000******11'", true},
		{"换节点", "otp.replaceWith(otp.cloneNode())", true},
		{"短信倒计时", "otp.nextElementSibling.textContent='59秒后重发',check.lastElementChild.remove(),otp.placeholder='输入6位验证码',destination.textContent='验证码已发送至手机 000****0000'", true},
		{"密码", "otp.type='password'", false},
		{"只读", "otp.readOnly=true", false},
		{"禁用", "otp.disabled=true", false},
		{"遮挡", "otp.style.pointerEvents='none'", false},
		{"歧义", "otp.after(otp.cloneNode())", false},
		{"站外表单", "otp.form.action='https://example.com/'", false},
		{"不是验证码", "otp.placeholder='其他数字'", false},
		{"不是短信验证", "destination.remove()", false},
		{"内容预览", "check.classList.add('preview')", false},
	} {
		f.assertJS("(check.className='wide',check.replaceChildren(codeCard.content.cloneNode(true)),true)")
		before := f.view().ChallengeSMS
		if before == nil {
			t.Fatalf("%s：未找到核验码输入框", tc.name)
		}
		f.assertJS("(" + tc.change + ", true)")
		if f.do("fill", &publisher.LoginFill{ID: before.ID, Kind: "sms", Digits: "001234"}).State != "field_changed" {
			t.Fatalf("%s：旧标记还能写入", tc.name)
		}
		after := f.do("view", nil)
		if (after.ChallengeSMS != nil) != tc.newField || after.ChallengeSMS != nil && after.ChallengeSMS.ID == before.ID {
			t.Fatalf("%s：错误开放或复用了核验码输入框", tc.name)
		}
		f.assertJS("!otp.value && !sms.value && !actions")
	}
	f.assertJS(`(mask.style.position='absolute',check.style.position='absolute',check.className='wide',
		check.replaceChildren(codeCard.content.cloneNode(true)),
		check.insertAdjacentHTML('beforeend','<span style="position:fixed;left:550px;top:390px;width:20px;height:20px"></span>'),true)`)
	if r := f.do("view", nil); r.ChallengeSMS != nil {
		t.Fatal("页面中的悬浮按钮不能让普通内容获得核验码输入能力")
	}
}

func TestChromiumDouyinVerificationEmbedded(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	// 同源嵌入页需重新换算坐标，并确认上层页面也没有遮住输入框。
	f.assertJS(`(mask.innerHTML='<iframe id="check" class="wide"></iframe>',mask.hidden=false,
		check.onload=()=>{
		  const body=check.contentDocument.body
		  body.style.cssText='margin:0;text-align:center;height:100%;padding:1px;box-sizing:border-box'
		  body.replaceChildren(codeCard.content.cloneNode(true))
		},check.src='/sms',true)`)
	r := f.view()
	for end := time.Now().Add(3 * time.Second); r.ChallengeSMS == nil && time.Now().Before(end); {
		time.Sleep(60 * time.Millisecond)
		r = f.view()
	}
	if r.State != "verify" || r.ChallengeSMS == nil || r.Challenge == nil || r.ChallengeSMS.X <= r.Challenge.X ||
		r.ChallengeSMS.Y <= r.Challenge.Y {
		t.Fatal("同源弹窗应按虚拟桌面换算输入位置")
	}
	fill := &publisher.LoginFill{ID: r.ChallengeSMS.ID, Kind: "sms", Digits: "001234"}
	if f.do("fill", fill).State != "filled" {
		t.Fatal("已核验的同源短信框无法输入")
	}
	f.assertJS("check.contentDocument.querySelector('input').value==='001234' && !sms.value && !actions")
	// 站点给嵌入页加了边距，输入框贴在卡片上边缘时，触摸热区也不能跑出卡片。
	f.assertJS(`(check.style.padding='8px 20px',
		check.contentDocument.querySelector('input').style.cssText='position:absolute;top:0;left:32px;width:200px;height:20px',true)`)
	if r := f.view(); r.Challenge == nil || r.ChallengeSMS == nil || r.ChallengeSMS.X != (198.0+20+32)/viewW ||
		r.ChallengeSMS.Y != (160.0+8)/viewH || r.ChallengeSMS.Y < r.Challenge.Y {
		t.Fatalf("贴边输入框应按内边距校正并限制在卡片内，卡片 %v，输入框 %v", r.Challenge, r.ChallengeSMS)
	}
	f.assertJS(`(check.contentDocument.querySelector('input').style.width='100%',true)`)
	if f.view().ChallengeSMS != nil {
		t.Fatal("输入框越过核验卡片时不得开放输入")
	}
	f.assertJS(`(mask.style.position='absolute',check.style.position='absolute',check.contentDocument.querySelector('input').style.width='200px',true)`)
	if f.view().ChallengeSMS != nil {
		t.Fatal("普通同源嵌入页不能当作核验弹层")
	}
	f.assertJS(`(mask.style.position='',true)`)
	f.assertJS(`(mask.innerHTML='<iframe id="check" class="wide" sandbox></iframe>',check.srcdoc=codeCard.innerHTML,true)`)
	if r := f.view(); r.State != "verify" || r.ChallengeSMS != nil || r.SMS != nil || r.Screen == "" {
		t.Fatal("不能向不透明的嵌入页开放输入")
	}
}

func TestChromiumDouyinVerificationRenewal(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS("(qr.click(),document.querySelector('#confirm').click(),true)")
	if f.view().ChallengeSMS == nil {
		t.Fatal("未到达模拟核验页")
	}
	f.w.browser.verifyingSince = time.Now().Add(-6 * time.Minute)
	if f.view().ChallengeSMS == nil {
		t.Fatal("不能自动中断本人仍在操作的核验页")
	}
	if f.do("open", nil).State != "loading" {
		t.Fatal("过期后应允许本人重新加载")
	}
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); {
		if r := f.view(); r.State == "login" && r.QR != nil && r.ChallengeSMS == nil {
			return
		}
		time.Sleep(60 * time.Millisecond)
	}
	t.Fatal("主动重连仍停在过期的核验页")
}

func TestChromiumDouyinHomeIdentity(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(`(history.replaceState(null,'','/creator-micro/home'),document.body.replaceChildren(homeCard.content.cloneNode(true)),true)`)
	expect := func(state, account string) {
		t.Helper()
		r := f.do("probe", nil)
		if r.State != state || r.Account != account || r.Screen != "" {
			t.Fatalf("预期 %s 实际 %s", state, r.State)
		}
	}
	expect("account", "云海游记")
	f.assertJS(`(document.querySelector('.left-test').append(document.querySelector('.unique_id-test')),true)`)
	expect("account", "云海游记")
	f.assertJS(`(document.querySelector('.header-test').append(document.querySelector('.unique_id-test').cloneNode(true)),true)`)
	expect("identity", "")
	f.assertJS(`(document.querySelector('.header-test > .unique_id-test').remove(),true)`)
	f.assertJS(`(document.querySelector('main').insertAdjacentHTML('beforeend','<span class="user-name">无关昵称</span>'),document.querySelector('.unique_id-test').hidden=true,true)`)
	expect("identity", "")
	f.assertJS(`(document.querySelector('.unique_id-test').hidden=false,document.querySelector('.unique_id-test').textContent='其他编号',true)`)
	expect("identity", "")
	f.assertJS(`(document.querySelector('.unique_id-test').textContent='抖音号：sample_id',document.querySelector('.header-test').after(document.querySelector('.header-test').cloneNode(true)),true)`)
	expect("ambiguous", "")
	f.assertJS(`(document.querySelector('.header-test').remove(),document.querySelector('.user-name:last-child').remove(),document.querySelector('main').classList.add('preview'),true)`)
	expect("identity", "")
	f.assertJS(`(document.querySelector('main').classList.remove('preview'),document.body.insertAdjacentHTML('beforeend','<div role="dialog">待核验</div>'),true)`)
	expect("identity", "")
	f.assertJS(`(document.querySelector('[role=dialog]').remove(),history.replaceState(null,'','/creator-micro/content/upload'),document.querySelectorAll('.user-name').forEach(n=>n.remove()),true)`)
	expect("identity", "")
	// 已经在首页见过同名账号，仍不能凭头像在投稿页交付素材。
	f.assertJS(`(document.body.innerHTML='<header><img alt="头像"></header><input type="file" accept="image/*">',true)`)
	post := &publisher.Post{Platform: f.platform, Account: "云海游记", Title: "测试", Media: []publisher.Media{{Type: "image/png", Size: 4}}}
	if r := f.w.do(publisher.Command{Platform: f.platform, Job: "send_123456789012", Post: post, Action: "upload"}); r.State != "identity" {
		t.Fatalf("只有头像时不可复用之前的身份，实际为 %s", r.State)
	}
}
