package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/publisher"
)

func TestVerificationOrigins(t *testing.T) {
	for _, site := range verificationOrigins {
		if !strings.HasPrefix(site, "https://") || verificationOrigin(site+"/verify") != site {
			t.Fatal("核验来源必须精确使用 HTTPS")
		}
		for _, other := range []string{site + ".example.com/", site + "@example.com/", site + ":81/", strings.Replace(site, "https:", "http:", 1) + "/", "https://example.com/?next=" + site + "/"} {
			if verificationOrigin(other) != "" {
				t.Fatal("相似地址不是可信来源")
			}
		}
	}
}

func TestVerificationPipeClosed(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	writer.Close()
	c := &chrome{input: writer, session: "main", verification: &verificationFrame{session: "child"}}
	c.inspectVerification(frameBranch{}, &publisher.Reply{})
	if !c.broken || c.seq != 1 || c.verification != nil {
		t.Fatal("断开时应释放子页标记，不能重试断开的通道")
	}
	if err := c.call("Page.getFrameTree", nil, nil); err != errBrowser || c.seq != 1 {
		t.Fatal("不能把断管当作输入框改变")
	}
}

func TestVerificationIssue(t *testing.T) {
	for _, cause := range []string{"focus", "card", "recipient", "ambiguous", "context", "field", "hint", "covered", "frame"} {
		if verificationIssue(cause) != cause {
			t.Fatal("丢失核验原因", cause)
		}
	}
	if verificationIssue("弹窗原文") != "" || verificationIssue("") != "" {
		t.Fatal("不能返回原文或伪造核验原因")
	}
}

func TestChromiumDouyinEmbeddedCode(t *testing.T) {
	for _, separate := range []bool{false, true} {
		name := "不同端口"
		if separate {
			name = "独立进程"
		}
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html;charset=utf-8")
				_, _ = w.Write([]byte(`<!doctype html><style>body{margin:0}
				#popup {position:fixed;top:160px;left:198px;width:724px;height:480px;background:white}
				#otp {position:absolute;top:142px;left:174px;width:210px;height:46px}
				</style><div id="popup">` + douyinCodeCard + `</div><script>
				otp.addEventListener('input',()=>{if(otp.value==='001234' && getComputedStyle(otp).webkitTextSecurity==='disc')parent.postMessage('filled','*')})
				window.onmessage=e=>{
					if (e.data==='hide' || e.data==='show') {
						otp.hidden=e.data==='hide'
						parent.postMessage(e.data,'*')
						return
					}
					destination.textContent='验证码已发送至：000******22';parent.postMessage('different','*')
				}
				window.onload=()=>parent.postMessage('ready','*')
				</script>`))
			}))
			t.Cleanup(srv.Close)
			site := srv.URL
			if separate {
				site = strings.Replace(site, "127.0.0.1", "localhost", 1)
			}
			f := openLogin(t, "douyin", douyinSMSPage)
			f.view()
			if separate {
				// 双栏登录区里的跨站核验页也必须走完整的来源和输入框检查。
				f.assertJS("(document.querySelector('article').append(mask),true)")
			}
			original := verificationOrigins
			defer func() { verificationOrigins = original }()
			f.assertJS(`(mask.innerHTML='<iframe style="position:fixed;inset:0;width:100%;height:100%;border:none" id="codeframe"></iframe>',mask.hidden=false,
				window.onmessage=e=>window.signal=e.data, codeframe.src='` + site + `/verify',true)`)
			waitVerificationSignal(t, f, "ready")
			// 未在清单中的页面可以显示，但不能从任何页面取得输入标记。
			if r := f.view(); r.State != "verify" || r.ChallengeSMS != nil || r.SMS != nil || r.Screen == "" || !r.InputUnavailable || r.InputIssue != "frame" {
				t.Fatal("未经核实的验证来源获得了输入权限")
			}
			verificationOrigins[0] = site
			f.assertJS("(codeframe.contentWindow.postMessage('hide','*'),true)")
			waitVerificationSignal(t, f, "hide")
			if r := f.view(); !r.InputUnavailable || r.InputIssue != "" || r.ChallengeSMS != nil {
				t.Fatal("受信任页面暂时没有输入框，不能误报页面不受支持")
			}
			f.assertJS("(codeframe.contentWindow.postMessage('show','*'),true)")
			waitVerificationSignal(t, f, "show")
			r := waitForCode(t, f)
			if r.Challenge == nil || r.ChallengeSMS.X != 372.0/viewW || r.ChallengeSMS.Y != 302.0/viewH || r.Detail == "" || r.InputIssue != "" {
				t.Fatal("子页热区和核验画面对不上")
			}
			fill := &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}
			if view := f.view(); !sameField(view.ChallengeSMS, r.ChallengeSMS) {
				t.Fatal("相同页面轮询中断输入")
			}
			f.assertJS(`(mask.insertAdjacentHTML("beforeend",'<div style="position:fixed;left:370px;top:300px;width:220px;height:60px"></div>'),true)`)
			if f.do("fill", fill).State != "field_changed" || f.view().ChallengeSMS != nil {
				t.Fatal("不能向已被上层遮住的输入框写入")
			}
			f.assertJS("(mask.lastElementChild.remove(),window.signal==='show')")
			fill.ID = waitForCode(t, f).ChallengeSMS.ID
			f.assertJS("(codeframe.contentWindow.postMessage('replace','*'),true)")
			waitVerificationSignal(t, f, "different")
			if next := waitForCode(t, f); next.ChallengeSMS.ID == fill.ID || f.do("fill", fill).State != "field_changed" {
				t.Fatal("收件人改变后旧标记应失效")
			}
			f.assertJS("window.signal==='different'&&!sms.value&&!actions")
			fill.ID = waitForCode(t, f).ChallengeSMS.ID
			f.assertJS("(codeframe.src=codeframe.src,true)")
			waitVerificationSignal(t, f, "ready")
			if next := waitForCode(t, f); next.ChallengeSMS.ID == fill.ID || f.do("fill", fill).State != "field_changed" {
				t.Fatal("新页面接受了旧标记")
			}
			fill.ID = waitForCode(t, f).ChallengeSMS.ID
			if f.do("fill", fill).State != "filled" || f.do("fill", fill).State != "field_changed" {
				t.Fatal("核验码应且只能填入一次")
			}
			waitVerificationSignal(t, f, "filled")
			f.assertJS("!sms.value&&!actions")
			if r := waitForCode(t, f); r.ChallengeSMS.ID == fill.ID {
				t.Fatal("不应再次签发已用的输入标记")
			}
		})
	}
}

// 不同渲染进程之间的消息可能晚于网络响应，等模拟页面确认已就绪再核对画面。
func waitVerificationSignal(t *testing.T, f *loginFixture, want string) {
	t.Helper()
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); {
		var out struct{ Result struct{ Value string } }
		if err := f.w.browser.call("Runtime.evaluate", map[string]any{"expression": "window.signal", "returnByValue": true}, &out); err != nil {
			t.Fatal(err)
		}
		if out.Result.Value == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("模拟验证页未到达预期步骤", want)
}

func waitForCode(t *testing.T, f *loginFixture) publisher.Reply {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
		r := f.view()
		if r.State == "verify" && r.ChallengeSMS != nil && r.SMS == nil && r.Phone == nil && r.Screen != "" {
			return r
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("未识别前景短信核验框")
	return publisher.Reply{}
}

func TestChromiumDouyinFullScreenCode(t *testing.T) {
	f := openLogin(t, "douyin", douyinSMSPage)
	f.view()
	f.assertJS(`(mask.hidden=false,check.style.cssText="inset:0;width:100%;height:100%",check.replaceChildren(codeCard.content.cloneNode(true)),
  destination.textContent="验证码已发送至：+86 000 **** 0000",otp.placeholder="",otp.autocomplete="one-time-code", true)`)
	r := waitForCode(t, f)
	if r.Challenge != nil || r.Detail != "" {
		t.Fatal("全屏应保留独立的输入位置，无需伪造裁切框")
	}
	if f.do("fill", &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "003210"}).State != "filled" {
		t.Fatal("无法填入全景核验框")
	}
	f.assertJS("otp.value==='003210'&&!sms.value&&!actions")
	// 网页在全屏遮罩下创建两层继承原站来源的空白文档，内层弹窗有边框和偏移。
	f.assertJS(`(mask.innerHTML='<iframe id="first" style="position:absolute;inset:0;width:100%;height:100%;border:none"></iframe>',
 first.contentDocument.body.innerHTML='<iframe id="second" style="position:absolute;left:200px;top:160px;width:724px;height:480px;border:none"></iframe>',
 window.innerDoc=first.contentDocument.querySelector('iframe').contentDocument,
 innerDoc.body.style.cssText='margin:0;text-align:center',
 innerDoc.body.replaceChildren(codeCard.content.cloneNode(true)),
 innerDoc.querySelector('input').style.cssText='position:absolute;left:200px;top:140px;box-sizing:border-box;width:240px;height:44px',
 true)`)
	r = waitForCode(t, f)
	if r.Challenge == nil || r.Challenge.X != 200.0/viewW || r.ChallengeSMS.X != 400.0/viewW || r.ChallengeSMS.Y != 300.0/viewH {
		t.Fatal("嵌套核验框的热区没有换算到完整视口")
	}
	fill := &publisher.LoginFill{Kind: "sms", ID: r.ChallengeSMS.ID, Digits: "001234"}
	f.assertJS(`(first.contentDocument.body.insertAdjacentHTML("beforeend",'<div style="position:absolute;left:390px;top:290px;width:260px;height:80px"></div>'),true)`)
	if f.do("fill", fill).State != "field_changed" || f.view().ChallengeSMS != nil {
		t.Fatal("上层遮挡了输入框仍可填写")
	}
	f.assertJS(`(first.contentDocument.body.lastElementChild.remove(),!innerDoc.querySelector('input').value)`)
	fill.ID = waitForCode(t, f).ChallengeSMS.ID
	if f.do("fill", fill).State != "filled" {
		t.Fatal("未能填入核验框")
	}
	f.assertJS("innerDoc.querySelector('input').value==='001234' && !sms.value && !actions")
}
