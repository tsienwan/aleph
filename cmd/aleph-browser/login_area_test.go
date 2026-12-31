package main

import (
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/publisher"
)

// 模拟区号叠在手机号上、菜单越过登录框、右侧有嵌入式发送按钮的布局。
const loginAreaPage = `<!doctype html><meta charset="utf-8">
<style>
*{box-sizing:border-box}
body{margin:0;background:#eee;font:16px sans-serif;color:#202020}
.sso-login-wrapper{position:absolute;left:736px;top:223px;width:320px;height:374px;background:white;padding:32px}
h2{font-size:20px;margin:0 0 25px}
input,button{border:1px solid #ccc;border-radius:6px;width:100%;height:48px;font-size:16px}
input{padding:8px 12px}
#phone{padding-left:94px}
.row{position:relative;margin-bottom:18px}
[role=list]{position:absolute;left:1px;top:1px;width:85px;height:46px;display:flex;align-items:center}
#prefix{height:32px;width:84px;border:0;padding-left:12px}
[role=list] span{position:absolute;right:8px;font-size:12px;pointer-events:none}
#send{position:absolute;right:0;width:105px;border:0;background:transparent;color:#555}
#submit{background:#d33;color:white;border:0;border-radius:24px;margin-top:52px}
.virtual-fixed{position:absolute;left:769px;top:363px;width:84px;max-height:264px;overflow-y:auto;background:#fff;box-shadow:0 3px 10px #0002}
.virtual-fixed div{height:38px;line-height:38px;padding-left:10px;font-size:14px}
</style>
<div class="login-container"><div class="sso-login-wrapper">
<h2>短信登录</h2>
<div class="row"><input id="phone" placeholder="手机号" maxlength="15">
<div role="list"><input id="prefix" type="text" value="+86" readonly><span>⌄</span></div></div>
<div class="row"><input id="sms" placeholder="验证码" maxlength="6"><button id="send">发送验证码</button></div>
<button id="submit">登录</button></div></div>
<div class="virtual-fixed" id="regions" hidden></div>
<script>
let selected='+86', picks=0, actions=0
function render(filter=''){
  regions.replaceChildren()
  for(let n=40;n<82;n++){
    if(!String(n).startsWith(filter)) continue
    const option=document.createElement('div')
    option.innerText='+'+n
    option.onclick=()=>{picks++;selected=option.innerText;closeMenu()}
    regions.append(option)
  }
}
function closeMenu(){regions.hidden=true;prefix.readOnly=true;prefix.value=selected}
document.addEventListener('click',e=>{
  if(!regions.hidden && !e.target.closest('[role=list],#regions'))closeMenu()
})
prefix.onclick=()=>{
  if(!regions.hidden)return closeMenu()
  prefix.readOnly=false;prefix.value='';prefix.focus()
  render();regions.hidden=false;regions.scrollTop=0
}
prefix.oninput=()=>render(prefix.value)
send.onclick=submit.onclick=()=>actions++
</script>`

func (f *loginFixture) gesture(d *publisher.DialControl, x, y, toY float64) string {
	f.t.Helper()
	if d == nil {
		f.t.Fatal("区号控件不可用")
	}
	touch := publisher.Touch{X: x / viewW, Y: y / viewH, ToX: x / viewW, ToY: toY / viewH, Dial: d.ID}
	return f.w.do(publisher.Command{Platform: f.platform, Action: "touch", Touch: &touch}).State
}

// 滚轮事件由渲染进程异步处理，等到列表实际移动再核对选项。
func (f *loginFixture) waitForScroll(offset int) {
	f.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		var out struct{ Result struct{ Value int } }
		if err := f.w.browser.call("Runtime.evaluate", map[string]any{"expression": "regions.scrollTop", "returnByValue": true}, &out); err != nil {
			f.t.Fatal(err)
		}
		if out.Result.Value == offset {
			return
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("区号列表滚动到了 %d，预期 %d", out.Result.Value, offset)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestChromiumLoginDial(t *testing.T) {
	f := openLogin(t, "xiaohongshu", loginAreaPage)
	first := f.view()
	if first.Dial == nil || first.Dial.Menu != nil || first.Dial.Search || first.Phone == nil || first.SMS == nil ||
		first.Phone.X < first.Dial.X+first.Dial.W || (first.SMS.X+first.SMS.W)*viewW > 920 {
		t.Fatal("输入框挡住了区号或发送按钮")
	}
	if f.gesture(first.Dial, 805, 330, 330) != "loading" {
		t.Fatal("区号未展开")
	}
	current := f.view()
	if current.Dial == nil || current.Dial.Menu == nil || !current.Dial.Search || current.Phone != nil || current.SMS != nil ||
		current.Panel == nil || current.Panel.Y+current.Panel.H < current.Dial.Menu.Y+current.Dial.Menu.H || current.Detail == "" {
		t.Fatal("菜单被截断或仍被输入热区覆盖")
	}
	if f.gesture(first.Dial, 805, 381, 381) != "field_changed" {
		t.Fatal("展开前的坐标不能用于选项")
	}
	current = f.view()
	if f.gesture(current.Dial, 805, 565, 413) != "loading" {
		t.Fatal("滑动失败")
	}
	f.waitForScroll(152)
	f.assertJS("picks===0 && actions===0")
	next := f.view()
	if next.Dial == nil || next.Dial.Menu == nil || next.Dial.ID == current.Dial.ID {
		t.Fatal("滚动后必须重新核对选项")
	}
	if f.gesture(next.Dial, 805, 608, 608) != "loading" {
		t.Fatal("无法点选超出原面板的区号")
	}
	f.assertJS("selected==='+50' && regions.hidden && picks===1 && actions===0")
	after := f.view()
	if after.Phone == nil || after.SMS == nil || after.Dial == nil || after.Dial.Menu != nil || after.Panel == nil || *after.Panel != *first.Panel {
		t.Fatal("选择后未恢复短信登录表单")
	}
	if f.gesture(after.Dial, 805, 330, 330) != "loading" {
		t.Fatal("再次展开失败")
	}
	menu := f.view().Dial
	if menu == nil || !menu.Search {
		t.Fatal("区号筛选不可用")
	}
	search := &publisher.LoginFill{Kind: "dial", ID: menu.ID, Digits: "65"}
	if f.do("fill", search).State != "filled" || f.do("fill", search).State != "field_changed" {
		t.Fatal("筛选应只执行一次")
	}
	f.assertJS("!regions.hidden && regions.innerText.trim()==='+65' && !phone.value && !sms.value && picks===1 && actions===0")
	filtered := f.view()
	if filtered.Dial == nil || filtered.Dial.Menu == nil || filtered.Dial.Menu.H*viewH > 40 || f.gesture(filtered.Dial, 805, 382, 382) != "loading" {
		t.Fatal("筛选后未按当前列表选区号")
	}
	f.assertJS("selected==='+65' && picks===2 && actions===0")
	if f.gesture(f.view().Dial, 805, 330, 330) != "loading" {
		t.Fatal("无法再次打开列表")
	}
	menu = f.view().Dial
	if menu == nil || !menu.Search {
		t.Fatal("再次展开后无法筛选")
	}
	search.ID = menu.ID
	search.Digits = "9999"
	if f.do("fill", search).State != "filled" || f.gesture(f.view().Dial, 840, 330, 330) != "loading" {
		t.Fatal("空结果无法退出")
	}
	f.assertJS("regions.hidden && prefix.value==='+65' && picks===2 && actions===0")
	if f.view().Phone == nil {
		t.Fatal("关闭列表后手机号输入框未恢复")
	}
}

func TestChromiumLoginDialIsolation(t *testing.T) {
	f := openLogin(t, "xiaohongshu", loginAreaPage)
	r := f.view()
	if r.Dial == nil || r.Phone == nil {
		t.Fatal("未识别短信表单")
	}
	if f.do("fill", &publisher.LoginFill{Kind: "dial", ID: r.Dial.ID, Digits: "1"}).State != "field_changed" {
		t.Fatal("关闭列表后不能筛选")
	}
	if f.gesture(f.view().Dial, 805, 330, 330) != "loading" {
		t.Fatal("列表未打开")
	}
	if f.do("fill", &publisher.LoginFill{Kind: "phone", ID: r.Phone.ID, Digits: "123"}).State != "field_changed" {
		t.Fatal("列表打开时不能向下方的手机号框输入")
	}
	if f.gesture(f.view().Dial, 950, 391, 391) != "field_changed" {
		t.Fatal("越出列表的点击不应到达发送按钮")
	}
	d := f.view().Dial
	if d == nil || d.Menu == nil {
		t.Fatal("列表应仍在显示")
	}
	f.assertJS("(render('65'),true)")
	if f.gesture(d, 805, 381, 381) != "field_changed" {
		t.Fatal("列表改变后不能误点")
	}
	f.assertJS("!phone.value && !sms.value && picks===0 && actions===0")
	f.assertJS("(regions.style.top='348px',regions.firstChild.style.cssText='height:22px;line-height:22px',true)")
	short := f.view().Dial
	if short == nil || short.Menu == nil || short.Menu.H*viewH > 23 {
		t.Fatal("筛选后紧贴区号框的单行列表必须仍能点选")
	}
	f.assertJS("(prefix.type='password',true)")
	password := f.view()
	if password.Dial != nil || password.Phone != nil || password.SMS != nil ||
		f.do("fill", &publisher.LoginFill{Kind: "dial", ID: short.ID, Digits: "65"}).State != "field_changed" {
		t.Fatal("密码框不可作为区号搜索框")
	}
}

// 模拟创作首页中的双栏布局，区号列表独立挂在表单外，空结果仍可编辑。
const loginColumnsPage = `<!doctype html><meta charset="utf-8">
<style>
*{box-sizing:border-box}
body{margin:0;background:#efefef;color:#202020;font:16px sans-serif}
article{position:absolute;background:white;left:440px;top:274px;width:680px;height:376px}
#qr{position:fixed;left:478px;top:302px;text-align:center;width:260px}
#qr div{width:178px;height:178px;margin:23px auto;background:repeating-conic-gradient(#222 0 25%,#eee 0 50%) 0 0/16px 16px}
#form{position:fixed;left:843px;top:302px;width:253px;height:318px}
nav{display:flex;justify-content:space-evenly;height:54px}
nav span{line-height:24px;cursor:pointer}
.row{height:44px;border-radius:8px;margin-bottom:26px;background:#f5f6f7;padding:11px 12px;display:flex;align-items:center}
input{height:22px;width:100%;font-size:14px;background:transparent;border:none;padding:0}
#prefix{width:26px;flex:none}
#arrow{width:12px;margin-right:18px}
#sms{width:146px}
[hidden]{display:none}
button{border:none;padding:0;background:transparent;cursor:pointer;height:44px}
#submit{width:100%;color:white;background:#da375a;border-radius:8px}
#regions{position:fixed;top:404px;left:843px;width:224px;max-height:232px;padding:12px;overflow-y:auto;background:white;box-shadow:0 4px 20px #0002}
ul{list-style:none;margin:0;padding:0}
li,#empty{height:40px;line-height:40px;padding:0 8px}
li span{float:right}
</style>
<article>
<div id="qr"><span>扫码登录</span><div></div>请用手机扫码</div>
<div id="form">
<nav><span id="bySMS">验证码登录</span><span id="byPassword">密码登录</span></nav>
<div class="row"><input role="combobox" id="prefix" value="+86"><span id="arrow">⌄</span>
<input id="phone" type="tel" placeholder="请输入手机号"></div>
<div class="row"><input id="sms" type="tel" placeholder="请输入验证码"><button id="send">发送验证码</button>
<input hidden id="secret" type="password" placeholder="请输入密码"></div>
<button id="submit">登录</button></div>
</article>
<div id="regions" hidden><ul id="items"></ul><div id="empty" hidden>无匹配结果</div></div>
<script>
let selected='+86',picks=0,actions=0
function render(filter=''){
  items.replaceChildren()
  for (const n of [86,852,853,886,355,213,93,54,965,265,65]){
    if(!String(n).includes(filter))continue
    const row=document.createElement('li')
    row.textContent='地区 '+(items.childElementCount+1)
    const code=document.createElement('span')
    code.textContent='+'+n
    row.append(code)
    row.onclick=()=>{picks++;selected=code.innerText;closeMenu()}
    items.append(row)
  }
  empty.hidden=!!items.childElementCount
}
function closeMenu(){regions.hidden=true;prefix.value=selected;prefix.blur()}
prefix.onclick=arrow.onclick=()=>{
  if(!regions.hidden)return closeMenu()
  render();regions.hidden=false;regions.scrollTop=0;prefix.focus()
}
prefix.oninput=()=>render(prefix.value)
byPassword.onclick=()=>{sms.hidden=send.hidden=true;secret.hidden=false}
bySMS.onclick=()=>{sms.hidden=send.hidden=false;secret.hidden=true}
send.onclick=submit.onclick=()=>actions++
</script>`

func TestChromiumDouyinLogin(t *testing.T) {
	f := openLogin(t, "douyin", loginColumnsPage)
	r := f.view()
	if r.Dial == nil || r.Dial.Search || r.Phone == nil || r.SMS == nil || r.Panel == nil ||
		r.QR == nil || r.QR.X+r.QR.W >= r.Panel.X || r.Detail == "" || r.QRDetail == "" {
		t.Fatal("未正确识别独立的扫码和短信登录区")
	}
	if f.gesture(r.Dial, 874, 378, 378) != "loading" {
		t.Fatal("无法展开区号")
	}
	list := f.view()
	if list.Dial == nil || !list.Dial.Search || list.Dial.Menu == nil || list.SMS != nil || list.Phone != nil ||
		list.Detail == "" || list.QRDetail == "" || list.Panel.Y+list.Panel.H < list.Dial.Menu.Y+list.Dial.Menu.H {
		t.Fatal("区号列表应完整可选，两栏应仍然清晰")
	}
	if f.gesture(list.Dial, 890, 580, 455) != "loading" {
		t.Fatal("无法在列表中滚动")
	}
	f.waitForScroll(125)
	f.assertJS("!picks && !actions")
	search := func(digits string) publisher.Reply {
		t.Helper()
		d := f.view().Dial
		if d == nil || !d.Search || f.do("fill", &publisher.LoginFill{Kind: "dial", ID: d.ID, Digits: digits}).State != "filled" {
			t.Fatal("区号搜索失败")
		}
		return f.view()
	}
	empty := search("9999")
	if empty.Dial == nil || !empty.Dial.Search || empty.Dial.Menu != nil || empty.Phone != nil || empty.SMS != nil {
		t.Fatal("空列表仍应保留搜索且不能输入手机号和短信码")
	}
	filtered := search("65")
	f.assertJS("!regions.hidden && items.childElementCount===3 && !picks && !actions")
	if f.gesture(filtered.Dial, 1012, 517, 517) != "loading" {
		t.Fatal("无法点选筛选后的区号")
	}
	f.assertJS("selected==='+65' && picks===1 && regions.hidden && !actions")
	after := f.view()
	if after.Dial == nil || after.Dial.Search || after.Phone == nil || after.SMS == nil {
		t.Fatal("选择后没有恢复输入框")
	}
	if f.do("fill", &publisher.LoginFill{Kind: "phone", ID: after.Phone.ID, Digits: "01234567890"}).State != "filled" {
		t.Fatal("不能填入手机号")
	}
	sms := f.view().SMS
	if sms == nil || f.do("fill", &publisher.LoginFill{Kind: "sms", ID: sms.ID, Digits: "000123"}).State != "filled" {
		t.Fatal("不能填入短信码")
	}
	f.assertJS("phone.value==='01234567890' && sms.value==='000123' && getComputedStyle(sms).webkitTextSecurity==='disc' && !actions")
	before := f.view()
	f.assertJS("(byPassword.click(),true)")
	if before.SMS == nil || f.do("fill", &publisher.LoginFill{Kind: "sms", ID: before.SMS.ID, Digits: "1234"}).State != "field_changed" {
		t.Fatal("切到密码登录后不应接收旧输入")
	}
	password := f.view()
	if password.QR == nil || password.Phone != nil || password.Dial != nil || password.SMS != nil ||
		password.SMSPhone == nil || password.PasswordPhone == nil || password.Password == nil {
		t.Fatal("切换到密码登录应使用独立的输入框，并保留扫码和切回短信的入口")
	}
	f.assertJS("!secret.value && !actions")
	f.assertJS("(bySMS.click(),document.querySelector('#qr').remove(),true)")
	unverified := f.view()
	if unverified.Phone != nil || unverified.SMS != nil || unverified.Dial != nil {
		t.Fatal("不得把没有扫码入口的普通表单当成创作平台的登录页")
	}
}

func TestChromiumDouyinSwitchPhone(t *testing.T) {
	f := openLogin(t, "douyin", loginColumnsPage+`
<script>
byPassword.click()
let switches=0, edits=0, unsafe=0
bySMS.onclick=()=>{
  switches++
  // 切换动画中验证码框先出现，手机号框稍后才可见。
  setTimeout(()=>{
    sms.hidden=send.hidden=false
    secret.hidden=phone.hidden=true
    setTimeout(()=>{phone.hidden=false},100)
  },70)
}
document.oninput=e=>{
  if(!secret.hidden||phone.hidden||e.target!==phone) unsafe++
  edits++
}
</script>`)
	entry := f.view().SMSPhone
	if entry == nil || !sameField(entry, f.view().SMSPhone) {
		t.Fatal("手机号入口应在轮询期间保持稳定")
	}
	do := func(kind string) string {
		return f.do("fill", &publisher.LoginFill{Kind: kind, ID: entry.ID, Digits: "001234"}).State
	}
	if do("phone") != "field_changed" {
		t.Fatal("不能向密码表单直接填手机号")
	}
	f.assertJS("!switches && !edits && !phone.value && !secret.value")
	entry = f.view().SMSPhone
	if entry == nil || do("sms_phone") != "filled" || do("sms_phone") != "field_changed" {
		t.Fatal("应当只在成功切换到短信表单后填写一次号码")
	}
	f.assertJS("switches===1 && edits===1 && !unsafe && !actions && !secret.value && !sms.value && phone.value==='001234'")
	r := f.view()
	if r.Phone == nil || r.SMS == nil || r.Dial == nil || r.SMSPhone != nil {
		t.Fatal("切换后应恢复普通短信登录")
	}
	f.assertJS("(byPassword.click(),true)")
	entry = f.view().SMSPhone
	if entry == nil {
		t.Fatal("切换回来应提供新入口")
	}
	f.assertJS("(bySMS.replaceWith(bySMS.cloneNode(true)),true)")
	if do("sms_phone") != "field_changed" {
		t.Fatal("不可使用已更换标签的旧标记")
	}
	f.assertJS("!unsafe && !actions && switches===1 && edits===1")
}

func TestChromiumDouyinSwitchPhoneGuards(t *testing.T) {
	f := openLogin(t, "douyin", loginColumnsPage+`
<script>
byPassword.click()
let edits=0, switches=0
document.oninput=()=>edits++
const switchMode=()=>{switches++;sms.hidden=send.hidden=false;secret.hidden=true}
bySMS.onclick=switchMode
</script>`)
	if f.view().SMSPhone == nil {
		t.Fatal("缺少切换入口")
	}
	// 标签被挡住、表单有歧义或输入不可用时，不显示可输入热区。
	for _, tc := range []struct{ setup, undo string }{
		{"bySMS.setAttribute('aria-disabled','true')", "bySMS.removeAttribute('aria-disabled')"},
		{"phone.readOnly=true", "phone.readOnly=false"},
		{"secret.disabled=true", "secret.disabled=false"},
		{"document.body.append(bySMS.cloneNode(true))", "document.body.lastChild.remove()"},
		{"bySMS.parentNode.appendChild(document.createElement('div')).style.cssText='position:absolute;inset:0'", "bySMS.nextElementSibling.nextElementSibling.remove()"},
		{"document.body.insertAdjacentHTML('beforeend','<form id=outside action=\"https://example.com/\"></form>'),phone.setAttribute('form','outside')", "phone.removeAttribute('form'),outside.remove()"},
	} {
		f.assertJS("(" + tc.setup + ",true)")
		if r := f.view(); r.SMSPhone != nil || r.Phone != nil || r.SMS != nil {
			t.Fatalf("不应允许填入：%s", tc.setup)
		}
		f.assertJS("(" + tc.undo + ",true)")
	}
	// 已经点过“切换并填入”也不能在超时、跳转或弹出其他窗口后继续填。
	for _, change := range []string{
		"switches++",
		"switchMode();phone.readOnly=true",
		"switchMode();location.hash='changed'",
		"switchMode();document.body.insertAdjacentHTML('beforeend','<div role=dialog>安全验证</div>')",
	} {
		f.assertJS("(byPassword.click(),phone.readOnly=false,bySMS.onclick=()=>{" + change + "},true)")
		entry := f.view().SMSPhone
		if entry == nil {
			t.Fatal("测试前缺少入口")
		}
		fill := &publisher.LoginFill{Kind: "sms_phone", ID: entry.ID, Digits: "00123"}
		if f.do("fill", fill).State != "field_changed" || f.do("fill", fill).State != "field_changed" {
			t.Fatalf("页面改变后应停止：%s", change)
		}
		f.assertJS("!edits && !actions && !secret.value && !sms.value && !phone.value")
	}
	f.assertJS("switches===4")
}

// 模拟创作页请求打开外部应用。原生确认框不会出现在截图里，却会拦截后续点击。
func TestChromiumWebOnlyLogin(t *testing.T) {
	f := openLogin(t, "douyin", loginColumnsPage+`
<iframe name="app" hidden></iframe>
<a target="app" href="aleph-test-app://example.com/open" style="position:fixed;left:20px;top:20px;width:160px;height:48px">用应用打开</a>`)
	r := f.view()
	if r.Dial == nil {
		t.Fatal("未识别区号")
	}
	tap := &publisher.Touch{X: 50.0 / viewW, Y: 40.0 / viewH, ToX: 50.0 / viewW, ToY: 40.0 / viewH}
	if f.w.do(publisher.Command{Platform: f.platform, Action: "touch", Touch: tap}).State != "loading" {
		t.Fatal("未点击模拟的外部应用入口")
	}
	time.Sleep(350 * time.Millisecond)
	if f.gesture(f.view().Dial, 874, 378, 378) != "loading" {
		t.Fatal("无法操作原站表单")
	}
	f.assertJS("!regions.hidden && !actions")
}
