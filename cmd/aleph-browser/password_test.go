package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/publisher"
)

// 用运行时生成的模拟密码核对 Web Crypto 和标准库互通，不把输入写到日志。
func passwordFill(t *testing.T, field *publisher.PasswordField, value string) *publisher.LoginFill {
	t.Helper()
	if field == nil {
		t.Fatal("未取得已核验密码框")
	}
	der, err := base64.StdEncoding.DecodeString(field.PublicKey)
	if err != nil {
		t.Fatal("临时公钥格式不对")
	}
	key, err := x509.ParsePKIXPublicKey(der)
	pub, ok := key.(*rsa.PublicKey)
	if err != nil || !ok || pub.N.BitLen() != 2048 || pub.E != 65537 {
		t.Fatal("临时公钥参数不对")
	}
	sealed, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, []byte(value), []byte("aleph/douyin/password/"+field.ID))
	if err != nil {
		t.Fatal("无法生成测试密文")
	}
	return &publisher.LoginFill{Kind: "password", ID: field.ID, Sealed: base64.StdEncoding.EncodeToString(sealed)}
}

const passwordLoginPage = loginColumnsPage + `<script>
byPassword.click()
let passwordEdits=0,phoneEdits=0
secret.oninput=()=>passwordEdits++
phone.oninput=()=>phoneEdits++
</script>`

func TestChromiumDouyinPassword(t *testing.T) {
	f := openLogin(t, "douyin", passwordLoginPage)
	r := f.view()
	if r.Password == nil || r.PasswordPhone == nil || r.SMSPhone == nil || r.SMS != nil || r.Phone != nil ||
		r.Password.ID == r.PasswordPhone.ID || r.PasswordPhone.ID == r.SMSPhone.ID || r.Password.ID == r.SMSPhone.ID ||
		r.Password.Y < r.PasswordPhone.Y+r.PasswordPhone.H {
		t.Fatal("密码、手机号和切换入口应有独立有效的标记")
	}
	n := f.view()
	if !samePassword(n.Password, r.Password) || !sameField(n.PasswordPhone, r.PasswordPhone) {
		t.Fatal("轮询不应改变同一表单的输入标记")
	}
	number := &publisher.LoginFill{Kind: "password_phone", ID: r.PasswordPhone.ID, Digits: "00012345678"}
	if f.do("fill", number).State != "filled" || f.do("fill", number).State != "field_changed" {
		t.Fatal("密码页应当只填入一次手机号")
	}
	f.assertJS("phone.value==='00012345678' && phoneEdits===1 && !secret.hidden && !secret.value && !actions")
	value := " 空格与符号!'+/\\🍋 " + rand.Text() + " "
	field := f.view().Password
	if field == nil || samePassword(field, r.Password) {
		t.Fatal("填写号码后应重新核验密码框")
	}
	in := passwordFill(t, field, value)
	rep := f.do("fill", in)
	if rep.State != "filled" || f.do("fill", in).State != "field_changed" {
		t.Fatal("应只填入一次密码")
	}
	f.assertJS("secret.value===" + strconv.Quote(value) + " && getComputedStyle(secret).webkitTextSecurity==='disc' && passwordEdits===1 && !actions && !sms.value")
	next := f.view()
	if next.Password == nil || next.Password.PublicKey == field.PublicKey || next.Password.ID == field.ID {
		t.Fatal("消费后必须更换密钥和标记")
	}
	for _, reply := range []publisher.Reply{rep, next} {
		body, _ := json.Marshal(reply)
		if strings.Contains(string(body), value) || strings.Contains(string(body), in.Sealed) {
			t.Fatal("响应不应回显密码或密文")
		}
	}
	f.assertJS("(secret.type='text',true)")
	f.assertJS("!secret.value && passwordEdits===2 && !actions")
	if n := f.view(); n.Password != nil || n.PasswordPhone != nil {
		t.Fatal("密码切换成明文时不能再提供填写入口")
	}
	f.assertJS("(secret.type='password',true)")
	second := passwordFill(t, f.view().Password, rand.Text())
	if f.do("fill", second).State != "filled" {
		t.Fatal("恢复密码框后应能重新输入")
	}
	f.assertJS("(bySMS.click(),!secret.value&&!actions)")
	n = f.view()
	if n.Password != nil || n.PasswordPhone != nil || n.SMS == nil || n.Phone == nil {
		t.Fatal("切换到短信页后不能遗留密码入口")
	}
}

func TestChromiumDouyinPasswordLifetime(t *testing.T) {
	f := openLogin(t, "douyin", passwordLoginPage)
	enter := func() {
		t.Helper()
		if f.do("fill", passwordFill(t, f.view().Password, rand.Text())).State != "filled" {
			t.Fatal("未能填写临时密码")
		}
		f.assertJS("!!secret.value && !actions")
	}
	f.assertJS("(phone.value='00001',true)")
	enter()
	f.assertJS(`(() => {
		const r=secret.getBoundingClientRect()
		const eye=document.createElement("span")
		secret.parentElement.append(eye)
		eye.onpointerup=()=>{secret.type="text"}
		eye.dispatchEvent(new PointerEvent("pointerup",{bubbles:true,clientX:r.right,clientY:r.top-5}))
		return secret.type==="password" && !!secret.value
	})()`)
	n := f.view().PasswordPhone
	if n == nil || f.do("fill", &publisher.LoginFill{Kind: "password_phone", ID: n.ID, Digits: "00002"}).State != "filled" {
		t.Fatal("未能更换手机号")
	}
	f.assertJS("!secret.value && phone.value==='00002' && !actions")
	enter()
	f.assertJS("(history.pushState(null,'','#new'),true)")
	f.assertJS("!secret.value && !actions")
	enter()
	f.assertJS("(window.oldInput=secret,document.getElementById('form').remove(),true)")
	f.assertJS("!window.oldInput.value && !actions")
}

func TestChromiumDouyinPasswordGuards(t *testing.T) {
	f := openLogin(t, "douyin", passwordLoginPage)
	for _, c := range []struct{ name, setup, undo string }{
		{"遮挡", "document.body.insertAdjacentHTML('beforeend','<div style=\"position:fixed;inset:0\"></div>')", "document.body.lastChild.remove()"},
		{"弹窗", "document.body.insertAdjacentHTML('beforeend','<div role=dialog>安全验证</div>')", "document.body.lastChild.remove()"},
		{"登录方式", "bySMS.click()", "byPassword.click()"},
		{"地址", "location.hash='other'", "history.replaceState(null,'',location.pathname)"},
		{"禁用", "secret.disabled=true", "secret.disabled=false"},
		{"显示密码", "secret.type='text'", "secret.type='password'"},
		{"表单变化", "secret.replaceWith(secret.cloneNode(true))", "true"},
		{"其他表单", "document.body.insertAdjacentHTML('beforeend','<form id=outside method=post action=\"https://example.com/\"></form>'),secret.setAttribute('form','outside'),phone.setAttribute('form','outside')", "secret.removeAttribute('form'),phone.removeAttribute('form'),outside.remove()"},
		{"网址提交密码", "document.body.insertAdjacentHTML('beforeend','<form id=urlform method=get></form>'),secret.name='password',secret.setAttribute('form','urlform'),phone.setAttribute('form','urlform')", "secret.removeAttribute('name'),secret.removeAttribute('form'),phone.removeAttribute('form'),urlform.remove()"},
	} {
		in := passwordFill(t, f.view().Password, rand.Text())
		f.assertJS("(" + c.setup + ",true)")
		if f.do("fill", in).State != "field_changed" {
			t.Fatalf("%s 后不应写入密码", c.name)
		}
		f.assertJS("(" + c.undo + ",!secret.value && !phone.value && !actions)")
		if f.do("fill", in).State != "field_changed" {
			t.Fatal("失败后不能复用密文")
		}
	}
	for _, s := range []string{"", rand.Text() + "\r", rand.Text() + "\n", rand.Text() + "\x00", string([]byte{0xff, 0xfe})} {
		if f.do("fill", passwordFill(t, f.view().Password, s)).State != "field_changed" {
			t.Fatal("不可用的密码不能被截断或变形后写入")
		}
	}
	field := f.view().Password
	wrong := *field
	wrong.ID = strings.Repeat("b", 32)
	in := passwordFill(t, &wrong, rand.Text())
	in.ID = field.ID
	if f.do("fill", in).State != "field_changed" {
		t.Fatal("密文必须绑定当前密码框")
	}
	f.assertJS("!secret.value && !phone.value && !actions")
}
