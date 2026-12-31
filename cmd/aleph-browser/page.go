package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/publisher"
)

// 只向抖音创作页的顶层隔离世界注入，不进入本机扩展和核验子页。
//
//go:embed password.js
var passwordDriver string

type frameTree struct {
	Tree frameBranch `json:"frameTree"`
}

type frameBranch struct {
	Frame    frameInfo     `json:"frame"`
	Children []frameBranch `json:"childFrames"`
}

type frameInfo struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Loader      string `json:"loaderId"`
	Unreachable string `json:"unreachableUrl"`
	Origin      string `json:"securityOrigin"`
}

var (
	errLoginPage = fmt.Errorf("%w：平台返回登录错误页", errPage)
	errOutside   = fmt.Errorf("%w：离开创作站点", errPage)
	errLoadPage  = fmt.Errorf("%w：浏览器无法加载页面", errPage)
)

// 仅区分错误类型，不能因为认出了地址就向其他站点开放截图、点击或脚本。
// 平台错误页可能带有回跳地址和会话参数，不能把网址或站点的报错传给客户端。
func checkFrame(origin, current, unreachable string) error {
	if unreachable != "" || strings.HasPrefix(current, "chrome-error://") {
		return errLoadPage
	}
	if origin != "" && strings.HasPrefix(current, origin+"/") {
		return nil
	}
	if current == "" || current == "about:blank" {
		return errPage
	}
	if origin == publisher.Origin("xiaohongshu") {
		u, err := url.Parse(current)
		if err == nil && u.Scheme == "https" && u.User == nil && u.Host == "www.xiaohongshu.com" &&
			strings.TrimSuffix(u.EscapedPath(), "/") == "/website-login/error" {
			return errLoginPage
		}
	}
	return errOutside
}

func (c *chrome) frame(origin string) (string, string, error) {
	var tree frameTree
	if err := c.call("Page.getFrameTree", nil, &tree); err != nil {
		return "", "", err
	}
	f := tree.Tree.Frame
	if err := checkFrame(origin, f.URL, f.Unreachable); err != nil {
		return "", "", err
	}
	return f.ID, f.Loader, nil
}

type evaluated struct {
	Result struct {
		ID      string          `json:"objectId"`
		Subtype string          `json:"subtype"`
		Class   string          `json:"className"`
		Value   publisher.Reply `json:"value"`
	} `json:"result"`
	Exception json.RawMessage `json:"exceptionDetails"`
}

func (c *chrome) inspect(cmd publisher.Command, dir string) (publisher.Reply, string, error) {
	empty := publisher.Reply{}
	origin := publisher.Origin(cmd.Platform)
	var tree frameTree
	if err := c.call("Page.getFrameTree", nil, &tree); err != nil {
		return empty, "", err
	}
	top := tree.Tree.Frame
	frame, loader := top.ID, top.Loader
	err := checkFrame(origin, top.URL, top.Unreachable)
	if err != nil {
		return empty, "", err
	}
	// 同一份文档复用隔离世界。账号、素材和单次点击的校验标记不跨导航继承。
	if c.worldID == 0 || c.worldFrame != frame || c.worldLoader != loader {
		c.verificationTap = nil
		c.clearVerification()
		if cmd.Action == "fill" {
			return publisher.Reply{State: "field_changed"}, loader, nil
		}
		var world struct {
			ID int `json:"executionContextId"`
		}
		if err = c.call("Page.createIsolatedWorld", map[string]any{"frameId": frame, "worldName": "aleph-creator"}, &world); err != nil {
			return empty, "", err
		}
		if world.ID <= 0 {
			return empty, "", errPage
		}
		c.worldFrame, c.worldLoader, c.worldID = frame, loader, world.ID
	}
	if cmd.Action == "fill" {
		if c.verification != nil {
			reply, e := c.fillVerification(cmd, dir)
			return reply, loader, e
		}
		// 数字或密文作为参数交给刚才查看页面的隔离世界，不进入源码、网址或日志。
		fn := "function(platform, origin, fill, tap) { return globalThis.alephCreatorStep('fill', platform, origin, null, '', fill, null, tap) }"
		if cmd.Fill.PasswordForm() {
			fn = "function(platform, origin, fill) { return globalThis.alephPassword?.fill(platform, origin, fill) ?? { state: 'field_changed' } }"
		}
		var out evaluated
		err = c.call("Runtime.callFunctionOn", map[string]any{
			"executionContextId": c.worldID, "returnByValue": true,
			"awaitPromise":        cmd.Fill.Kind == "sms_phone" || cmd.Fill.PasswordForm(),
			"functionDeclaration": fn,
			"arguments":           []map[string]any{{"value": cmd.Platform}, {"value": origin}, {"value": cmd.Fill}, {"value": c.verificationTap}},
		}, &out)
		if err != nil {
			return empty, "", err
		}
		if out.Exception != nil || out.Result.Value.State != "filled" {
			return publisher.Reply{State: "field_changed"}, loader, nil
		}
		return publisher.Reply{State: "filled"}, loader, nil
	}
	// 成稿只作为 JSON 参数序列化，不参与脚本或选择器拼接。
	args, err := json.Marshal([]any{cmd.Action, cmd.Platform, origin, cmd.Post, cmd.Job, nil, nil, c.verificationTap})
	if err != nil {
		return empty, "", err
	}
	upload := cmd.Action == "upload"
	var out evaluated
	if upload {
		defer c.release()
	}
	expression := publisher.Driver + "\n; globalThis.alephCreatorStep(..." + string(args) + ")"
	passwordView := cmd.Platform == "douyin" && cmd.Action == "view"
	if passwordView {
		expression = publisher.Driver + "\n;" + passwordDriver + "\n;globalThis.alephPassword.view(..." + string(args) + ")"
	}
	if err = c.call("Runtime.evaluate", map[string]any{"expression": expression, "awaitPromise": passwordView,
		"contextId": c.worldID, "returnByValue": !upload, "objectGroup": "creator", "userGesture": cmd.Action == "submit"}, &out); err != nil {
		c.worldID = 0
		return empty, "", err
	}
	if out.Exception != nil {
		return empty, "", errPage
	}
	if !upload {
		reply := out.Result.Value
		if cmd.Platform == "douyin" && cmd.Action == "view" && reply.State == "verify" && reply.ChallengeSMS == nil {
			c.inspectVerification(tree.Tree, &reply)
			if c.broken {
				return empty, "", errBrowser
			}
		} else if cmd.Action != "probe" || reply.State != "verify" {
			c.clearVerification()
		}
		return reply, loader, nil
	}
	if out.Result.ID == "" {
		return empty, "", errPage
	}
	if out.Result.Subtype != "node" || out.Result.Class != "HTMLInputElement" {
		var state evaluated
		if err = c.call("Runtime.callFunctionOn", map[string]any{"objectId": out.Result.ID, "functionDeclaration": "function(){return {state:this.state}}", "returnByValue": true}, &state); err != nil {
			return empty, "", err
		}
		return state.Result.Value, loader, nil
	}
	paths, err := mediaFiles(dir, cmd)
	if err != nil {
		return publisher.Reply{State: "media"}, loader, nil
	}
	if err = c.call("DOM.setFileInputFiles", map[string]any{"objectId": out.Result.ID, "files": paths}, nil); err != nil {
		// 可能已经交付，禁止重试设置文件。
		if err == errPage {
			return publisher.Reply{State: "media"}, loader, nil
		}
		return empty, "", err
	}
	return publisher.Reply{State: "uploaded"}, loader, nil
}

func mediaFiles(dir string, cmd publisher.Command) ([]string, error) {
	if !cmd.Valid() || cmd.Action != "upload" {
		return nil, errPage
	}
	folder := filepath.Join(dir, cmd.Job)
	st, err := os.Lstat(folder)
	if err != nil || !st.IsDir() {
		return nil, errPage
	}
	files := make([]string, len(cmd.Post.Media))
	for i, m := range cmd.Post.Media {
		name := filepath.Join(folder, publisher.MediaName(i, m.Type))
		st, err := os.Lstat(name)
		if err != nil || !st.Mode().IsRegular() || st.Size() != m.Size {
			return nil, errPage
		}
		files[i] = name
	}
	return files, nil
}

func (c *chrome) touch(t publisher.Touch) error {
	point := func(kind string, x, y float64, pressed bool) error {
		buttons := 0
		if pressed {
			buttons = 1
		}
		return c.call("Input.dispatchMouseEvent", map[string]any{"type": kind, "x": x * viewW, "y": y * viewH, "button": "left", "buttons": buttons, "clickCount": 1}, nil)
	}
	if err := point("mousePressed", t.X, t.Y, true); err != nil {
		return err
	}
	if t.ToX != t.X || t.ToY != t.Y {
		for i := 1; i <= 15; i++ {
			f := float64(i) / 15
			if err := point("mouseMoved", t.X+(t.ToX-t.X)*f, t.Y+(t.ToY-t.Y)*f, true); err != nil {
				return err
			}
			time.Sleep(time.Second / 60)
		}
	}
	return point("mouseReleased", t.ToX, t.ToY, false)
}

func inside(p *publisher.LoginPanel, t publisher.Touch) bool {
	return p != nil && t.X >= p.X && t.X < p.X+p.W && t.Y >= p.Y && t.Y < p.Y+p.H
}

// 区号列表是可滚动的网页控件，按住鼠标拖动会选中文字或误点一项。
// 只在原站同一份列表内把滑动转成滚轮，其他控件（如验证滑块）沿用原来的拖动。
func (c *chrome) dialGesture(d *publisher.DialControl, t publisher.Touch) (publisher.Reply, error) {
	changed := publisher.Reply{State: "field_changed"}
	if d == nil || d.ID != t.Dial {
		return changed, nil
	}
	next := publisher.Reply{State: "loading"}
	inList := inside(d.Menu, t)
	if t.X == t.ToX && t.Y == t.ToY {
		if !inList && !inside(&d.LoginPanel, t) {
			return changed, nil
		}
		if p := d.Dismiss; !inList && p != nil {
			t.X, t.ToX, t.Y, t.ToY = p.X, p.X, p.Y, p.Y
			if !t.Valid() {
				return changed, nil
			}
		}
		if err := c.touch(t); err != nil {
			return publisher.Reply{}, err
		}
		return next, nil
	}
	delta := (t.Y - t.ToY) * viewH
	if !inList || delta == 0 || math.Abs(delta) < math.Abs((t.X-t.ToX)*viewW) {
		return changed, nil
	}
	limit := d.Menu.H * viewH * 0.9
	err := c.call("Input.dispatchMouseEvent", map[string]any{
		"type": "mouseWheel", "x": t.X * viewW, "y": t.Y * viewH,
		"deltaX": 0, "deltaY": max(-limit, min(delta, limit)),
	}, nil)
	if err != nil {
		return publisher.Reply{}, err
	}
	return next, nil
}

func (c *chrome) perform(cmd publisher.Command, dir string) (publisher.Reply, error) {
	if cmd.Action != "view" && cmd.Action != "probe" && cmd.Action != "fill" {
		c.verificationTap = nil
	}
	if cmd.Action == "open" {
		c.clearVerification()
		// 关闭后重进同一个账号时保留尚未完成的核验，不让刷新作废刚收到的验证码。
		if cmd.Platform == "douyin" && c.worldID != 0 && time.Since(c.verifyingSince) < 5*time.Minute {
			probe := cmd
			probe.Action = "probe"
			if r, _, err := c.inspect(probe, dir); err == nil && r.State == "verify" {
				return publisher.Reply{State: "loading"}, nil
			}
		}
		c.verifyingSince = time.Time{}
		err := c.call("Page.navigate", map[string]string{"url": publisher.AccountPage(cmd.Platform)}, nil)
		return publisher.Reply{State: "loading"}, err
	}
	rep, loader, err := c.inspect(cmd, dir)
	if rep.State != "verify" {
		c.verificationTap = nil
	} else if cmd.Action == "view" && rep.ChallengeSMS == nil && c.verificationTap != nil {
		// 截图前后要用同一次点按复查。过早清除会让第二次检查按屏幕中心
		// 重新选框，掩盖失焦或误选。失败的点按在本次读取结束后立即撤销。
		defer func() { c.verificationTap = nil }()
	} else if c.verificationTap != nil && rep.ChallengeSMS != nil {
		c.verificationTap.ID = rep.ChallengeSMS.ID
	}
	if err != nil {
		return publisher.Reply{}, err
	}
	// 只在本人主动重连时允许重新加载过期的核验页。轮询不会刷新原站或延长这个时限。
	if rep.State == "verify" && c.verifyingSince.IsZero() {
		c.verifyingSince = time.Now()
	} else if rep.State == "account" || rep.State == "login" {
		c.verifyingSince = time.Time{}
	}
	if cmd.Action == "upload" && rep.State == "composer" {
		err = c.call("Page.navigate", map[string]string{"url": publisher.Sites[cmd.Platform]}, nil)
		return publisher.Reply{State: "loading"}, err
	}
	if (cmd.Action != "view" && cmd.Action != "touch") || (rep.State != "login" && rep.State != "verify") {
		return rep, nil
	}
	origin := publisher.Origin(cmd.Platform)
	// 只向刚验证过的用户显示登录或额外核验画面，切页后丢弃旧画面和操作。
	if cmd.Action == "touch" {
		if _, id, e := c.frame(origin); e != nil || id != loader {
			return publisher.Reply{}, errPage
		}
		if cmd.Touch.Dial != "" {
			return c.dialGesture(rep.Dial, *cmd.Touch)
		}
		if err = c.touch(*cmd.Touch); err != nil {
			return publisher.Reply{}, err
		}
		if p := cmd.Touch; cmd.Platform == "douyin" && rep.State == "verify" && p.X == p.ToX && p.Y == p.ToY {
			c.verificationTap = &verificationPoint{X: p.X * viewW, Y: p.Y * viewH}
		}
		return publisher.Reply{State: "loading"}, nil
	}
	// 核验窗口和登录两栏不会同时取景。共用一个高清截图预算，超出时仍可放大全景对应的部分。
	pixels := 180000.0
	remaining := 2 << 20
	detail := func(p *publisher.LoginPanel) string {
		if p == nil || p.X < 0 || p.Y < 0 || p.W <= 0 || p.H <= 0 || p.X+p.W > 1 || p.Y+p.H > 1 {
			return ""
		}
		size := p.W * viewW * p.H * viewH
		scale := 2
		// 宽核验卡片优先使用原尺寸的无损图，和双倍图沿用相同的像素上限。
		if rep.State == "verify" && size > pixels {
			scale, size = 1, size/4
		}
		if size > pixels {
			return ""
		}
		pixels -= size
		clip := map[string]any{"x": p.X * viewW, "y": p.Y * viewH, "width": p.W * viewW, "height": p.H * viewH, "scale": scale}
		data, e := c.capture(map[string]any{"format": "png", "fromSurface": true, "clip": clip, "captureBeyondViewport": false})
		if e != nil || len(data) >= remaining {
			return ""
		}
		remaining -= len(data)
		return data
	}
	if rep.State == "verify" {
		rep.Detail = detail(rep.Challenge)
		// 全屏嵌入页只截取可见画面的中央，避免放大有损压缩造成的二维码毛边。
		if cmd.Platform == "douyin" && rep.Challenge == nil {
			rep.CenterDetail = detail(&publisher.LoginPanel{
				X: 0.5 - 128.0/viewW, Y: 0.5 - 128.0/viewH, W: 256.0 / viewW, H: 256.0 / viewH,
			})
		}
	} else {
		rep.Detail = detail(rep.Panel)
		rep.QRDetail = detail(rep.QR)
	}
	// 局部截图会临时改变合成画面的原点。最后取完整视口，让独立进程的
	// 嵌入页也恢复到原来的点击坐标，再检查输入框是否仍与画面对齐。
	screen, err := c.capture(map[string]any{"format": "jpeg", "quality": 90, "fromSurface": true})
	if err != nil {
		return publisher.Reply{}, err
	}
	if len(screen) == 0 || len(screen) >= 2<<20 {
		return publisher.Reply{}, errPage
	}
	if len(screen) >= remaining {
		rep.Detail, rep.CenterDetail, rep.QRDetail = "", "", ""
	}
	check, id, err := c.inspect(cmd, dir)
	if err != nil {
		return publisher.Reply{}, err
	}
	if id != loader || check.State != rep.State {
		return publisher.Reply{}, errPage
	}
	if !sameField(rep.Phone, check.Phone) || !sameField(rep.SMSPhone, check.SMSPhone) ||
		!sameField(rep.PasswordPhone, check.PasswordPhone) || !samePassword(rep.Password, check.Password) ||
		!sameField(rep.SMS, check.SMS) || !sameDial(rep.Dial, check.Dial) ||
		!sameField(rep.ChallengeSMS, check.ChallengeSMS) {
		return publisher.Reply{}, errPage
	}
	// 提示也以截图后的核对结果为准，避免显示聚焦前的错误原因。
	rep.InputUnavailable, rep.InputTap, rep.InputIssue = check.InputUnavailable, check.InputTap, check.InputIssue
	// 页面排版尚未稳定时展示整张已核验的画面，以免手势落到错误的位置。
	if !samePanel(rep.Challenge, check.Challenge) {
		rep.Challenge, rep.ChallengeSMS, rep.Detail, rep.CenterDetail = nil, nil, "", ""
	}
	if rep.Panel != nil && (check.Panel == nil || *check.Panel != *rep.Panel) {
		rep.Panel = nil
		rep.Detail = ""
		rep.Phone, rep.SMSPhone, rep.SMS, rep.Dial = nil, nil, nil, nil
	}
	if rep.Panel == nil || !samePanel(rep.QR, check.QR) {
		rep.QR, rep.QRDetail, rep.SMSPhone = nil, "", nil
		rep.PasswordPhone, rep.Password = nil, nil
	}
	rep.Screen = screen
	rep.Keyboard = (cmd.Platform == "xiaohongshu" || cmd.Platform == "douyin") && rep.State == "login"
	return rep, nil
}

func sameField(a, b *publisher.LoginField) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func samePassword(a, b *publisher.PasswordField) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func samePanel(a, b *publisher.LoginPanel) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func sameDial(a, b *publisher.DialControl) bool {
	return a == b || a != nil && b != nil && a.LoginField == b.LoginField && a.Search == b.Search &&
		samePanel(a.Menu, b.Menu)
}

func (c *chrome) capture(params map[string]any) (string, error) {
	var img struct {
		Data string `json:"data"`
	}
	err := c.call("Page.captureScreenshot", params, &img)
	return img.Data, err
}
