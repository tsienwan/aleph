package main

import (
	"crypto/rand"
	"encoding/json"
	"strings"

	"github.com/tsienwan/aleph/internal/publisher"
)

// 只接受平台的专用身份核验来源。始终以 Chromium 实际加载的文档为准，
// 不接受网页声明的 src、顶层的重定向、任意子域或配置中传来的网址。
var verificationOrigins = [...]string{"https://verify.zijieapi.com", "https://auth.zijieapi.com"}

func verificationOrigin(raw string) string {
	for _, origin := range verificationOrigins {
		if strings.HasPrefix(raw, origin+"/") {
			return origin
		}
	}
	return ""
}

type verificationFrame struct {
	frame, loader, origin, session string
	world                          int
	viewport                       verificationViewport
	field                          publisher.LoginField
}

// 点按只为寻找当前文档里被用户选中的控件提供位置，不是填写权限。
// 不记录按键、文字，也不把这个位置写进账号配置。
type verificationPoint struct {
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	ID string  `json:"id,omitempty"`
}

type verificationViewport struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Width   float64 `json:"width"`
	Height  float64 `json:"height"`
	Session string  `json:"session"`
}

func (tree *frameBranch) find(id string) *frameInfo {
	if tree.Frame.ID == id {
		return &tree.Frame
	}
	for i := range tree.Children {
		if f := tree.Children[i].find(id); f != nil {
			return f
		}
	}
	return nil
}

func (c *chrome) clearVerification() {
	v := c.verification
	c.verification = nil
	if v != nil && v.session != c.session {
		_ = c.callIn("", "Target.detachFromTarget", map[string]string{"sessionId": v.session}, nil)
	}
}

// 从顶层隔离世界正在命中的那一个框架取得浏览器内部编号。禁止遍历页面中
// 所有输入框去试填，也不能拿另一个标签页、后台框架或登录页的标记代替。
func (c *chrome) verificationOwner() (string, verificationViewport) {
	var owner evaluated
	var viewport struct {
		Result struct{ Value verificationViewport }
	}
	var node struct{ Node struct{ FrameID string } }
	defer c.release()
	if c.call("Runtime.evaluate", map[string]any{"contextId": c.worldID, "expression": "globalThis.alephSMSOwner?.frame", "objectGroup": "creator"}, &owner) != nil ||
		owner.Result.Class != "HTMLIFrameElement" || owner.Result.ID == "" ||
		c.call("DOM.describeNode", map[string]any{"objectId": owner.Result.ID, "depth": 0}, &node) != nil || node.Node.FrameID == "" ||
		c.call("Runtime.evaluate", map[string]any{"contextId": c.worldID, "expression": "globalThis.alephSMSOwner.viewport", "returnByValue": true}, &viewport) != nil {
		return "", verificationViewport{}
	}
	p := viewport.Result.Value
	// 贴边 iframe 可能按 100% 内容宽度排版，外面还有浏览器的两像素默认边框。
	// 子页内实际可填写的区域仍须完全位于可见视口。
	if p.Width != viewW || p.Height != viewH || p.X < -2 || p.Y < -2 || p.W < 200 || p.H < 160 || p.X+p.W > viewW+2 || p.Y+p.H > viewH+2 {
		return "", verificationViewport{}
	}
	return node.Node.FrameID, p
}

// 不同站点可能由 Chromium 放在独立进程中。只连接已经由上层 DOM 确认、
// 并且当前地址属于核验来源的 iframe。该通道没有导航、点击或投稿能力。
func (c *chrome) verificationWorld(tree frameBranch, id string) *verificationFrame {
	if v := c.verification; v != nil && v.frame != id {
		c.verificationTap = nil
		c.clearVerification()
	}
	info := tree.find(id)
	session := c.session
	if info == nil {
		if v := c.verification; v != nil {
			session = v.session
		} else {
			// 独立进程的子页首次发现前不一定有可查询的 target。仅请求 iframe
			// 的目录，只能连接和前景所有者编号完全一致的那一项。
			var targets struct {
				TargetInfos []struct{ TargetID, Type, URL string }
			}
			filter := []map[string]any{{"type": "iframe"}, {"exclude": true}}
			if c.callIn("", "Target.getTargets", map[string]any{"filter": filter}, &targets) != nil {
				return nil
			}
			found := false
			for _, target := range targets.TargetInfos {
				if target.Type == "iframe" && target.TargetID == id && verificationOrigin(target.URL) != "" {
					found = true
					break
				}
			}
			if !found {
				return nil
			}
			var attached struct{ SessionID string }
			if c.callIn("", "Target.attachToTarget", map[string]any{"targetId": id, "flatten": true}, &attached) != nil || attached.SessionID == "" {
				return nil
			}
			session = attached.SessionID
			c.verification = &verificationFrame{frame: id, session: session}
		}
		var sub frameTree
		if session == c.session || c.callIn(session, "Page.getFrameTree", nil, &sub) != nil || sub.Tree.Frame.ID != id {
			return nil
		}
		info = &sub.Tree.Frame
	}
	origin := verificationOrigin(info.URL)
	if origin == "" || origin != info.Origin || info.Unreachable != "" || info.Loader == "" {
		return nil
	}
	if v := c.verification; v != nil {
		if v.session != session {
			return nil
		}
		if v.loader == info.Loader && v.origin == origin {
			return v
		}
		if v.loader != "" {
			c.verificationTap = nil
		}
	}
	var world struct{ ExecutionContextID int }
	if c.callIn(session, "Page.createIsolatedWorld", map[string]string{"frameId": id, "worldName": "aleph-sms"}, &world) != nil || world.ExecutionContextID <= 0 {
		return nil
	}
	v := &verificationFrame{frame: id, loader: info.Loader, origin: origin, session: session, world: world.ExecutionContextID}
	v.viewport.Session = rand.Text()
	c.verification = v
	return v
}

// 页面只允许返回固定的核验失败类别。没有明确原因时保留通用提示。
func verificationIssue(issue string) string {
	switch issue {
	case "focus", "card", "recipient", "ambiguous", "context", "field", "hint", "covered", "frame":
		return issue
	}
	return ""
}

func (c *chrome) inspectVerification(tree frameBranch, reply *publisher.Reply) {
	id, viewport := c.verificationOwner()
	if id == "" {
		reply.InputIssue = verificationIssue(reply.InputIssue)
		c.clearVerification()
		return
	}
	reply.InputUnavailable = true
	reply.InputIssue = ""
	reply.InputTap = false
	v := c.verificationWorld(tree, id)
	if v == nil {
		reply.InputIssue = "frame"
		c.clearVerification()
		return
	}
	viewport.Session = v.viewport.Session
	v.viewport = viewport
	args, _ := json.Marshal([]any{"view", "douyin", v.origin, nil, "", nil, viewport, c.verificationTap})
	var out evaluated
	if c.callIn(v.session, "Runtime.evaluate", map[string]any{
		"contextId": v.world, "expression": publisher.Driver + "\n;globalThis.alephCreatorStep(..." + string(args) + ")", "returnByValue": true,
	}, &out) != nil || out.Exception != nil || out.Result.Value.State != "verify" {
		c.clearVerification()
		return
	}
	f := out.Result.Value.ChallengeSMS
	if f == nil || !c.verificationVisible(f) {
		switch {
		case f != nil:
			reply.InputIssue = "covered"
		case out.Result.Value.InputTap:
			reply.InputUnavailable = false
			reply.InputTap = true
			// 只返回已确认的核验卡片范围，让小屏设备也能点中框，不提前签发输入标记。
			reply.Challenge = out.Result.Value.Challenge
		default:
			reply.InputIssue = verificationIssue(out.Result.Value.InputIssue)
		}
		// 验证方式切换或输入框被遮挡时，撤销输入标记。只复用文档和隔离世界。
		if v.field.ID != "" {
			v.viewport.Session = rand.Text()
			v.field = publisher.LoginField{}
		}
		return
	}
	v.field = *f
	reply.InputUnavailable = false
	reply.InputTap = false
	reply.ChallengeSMS = f
	reply.Challenge = out.Result.Value.Challenge
}

// 输入框在子页中可见还不够，还须核对父页面没有遮住相同的点击位置。
func (c *chrome) verificationVisible(f *publisher.LoginField) bool {
	var out struct{ Result struct{ Value bool } }
	return c.call("Runtime.callFunctionOn", map[string]any{
		"executionContextId": c.worldID, "returnByValue": true,
		"functionDeclaration": "function(x,y,w){const o=globalThis.alephSMSOwner;return !!o && o.frame.isConnected && [0.1,0.5,0.9].every(k=>o.hit(x+w*k,y))}",
		"arguments":           []map[string]any{{"value": f.X * viewW}, {"value": (f.Y + f.H/2) * viewH}, {"value": f.W * viewW}},
	}, &out) == nil && out.Result.Value
}

func (c *chrome) fillVerification(cmd publisher.Command, dir string) (publisher.Reply, error) {
	defer c.clearVerification()
	changed := publisher.Reply{State: "field_changed"}
	v := c.verification
	previous := v.field
	if cmd.Platform != "douyin" || cmd.Fill.Kind != "sms" || previous.ID == "" || previous.ID != cmd.Fill.ID {
		return changed, nil
	}
	// 再查一遍上层文档、前景框架、子页和控件。填入时在同一隔离世界内
	// 最后一次核对节点和收件人，数字不进脚本、不进系统剪贴板、不发送按键。
	now, _, err := c.inspect(publisher.Command{Platform: cmd.Platform, Action: "view"}, dir)
	if err != nil {
		return changed, err
	}
	if c.verification != v || !sameField(&previous, now.ChallengeSMS) {
		return changed, nil
	}
	var out evaluated
	if err := c.callIn(v.session, "Runtime.callFunctionOn", map[string]any{
		"executionContextId": v.world, "returnByValue": true,
		"functionDeclaration": "function(origin,fill,viewport,tap){ return globalThis.alephCreatorStep('fill','douyin',origin,null,'',fill,viewport,tap) }",
		"arguments":           []map[string]any{{"value": v.origin}, {"value": cmd.Fill}, {"value": v.viewport}, {"value": c.verificationTap}},
	}, &out); err != nil {
		return changed, err
	}
	if out.Exception != nil || out.Result.Value.State != "filled" {
		return changed, nil
	}
	return publisher.Reply{State: "filled"}, nil
}
