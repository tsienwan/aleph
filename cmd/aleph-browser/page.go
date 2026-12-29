package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/publisher"
)

type frameTree struct {
	Tree struct {
		Frame struct {
			ID          string `json:"id"`
			URL         string `json:"url"`
			Loader      string `json:"loaderId"`
			Unreachable string `json:"unreachableUrl"`
		} `json:"frame"`
	} `json:"frameTree"`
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
	frame, loader, err := c.frame(origin)
	if err != nil {
		return empty, "", err
	}
	// 同一份文档复用隔离世界。账号、素材和单次点击的校验标记不跨导航继承。
	if c.worldID == 0 || c.worldFrame != frame || c.worldLoader != loader {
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
	// 成稿只作为 JSON 参数序列化，不参与脚本或选择器拼接。
	args, err := json.Marshal([]any{cmd.Action, cmd.Platform, origin, cmd.Post, cmd.Job})
	if err != nil {
		return empty, "", err
	}
	upload := cmd.Action == "upload"
	var out evaluated
	if upload {
		defer c.release()
	}
	if err = c.call("Runtime.evaluate", map[string]any{"expression": publisher.Driver + "\n; globalThis.alephCreatorStep(..." + string(args) + ")",
		"contextId": c.worldID, "returnByValue": !upload, "objectGroup": "creator", "userGesture": cmd.Action == "submit"}, &out); err != nil {
		c.worldID = 0
		return empty, "", err
	}
	if out.Exception != nil {
		return empty, "", errPage
	}
	if !upload {
		return out.Result.Value, loader, nil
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

func (c *chrome) perform(cmd publisher.Command, dir string) (publisher.Reply, error) {
	if cmd.Action == "open" {
		err := c.call("Page.navigate", map[string]string{"url": publisher.Sites[cmd.Platform]}, nil)
		return publisher.Reply{State: "loading"}, err
	}
	rep, loader, err := c.inspect(cmd, dir)
	if err != nil {
		return publisher.Reply{}, err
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
		if err = c.touch(*cmd.Touch); err != nil {
			return publisher.Reply{}, err
		}
		return publisher.Reply{State: "loading"}, nil
	}
	var screen struct {
		Data string `json:"data"`
	}
	if err = c.call("Page.captureScreenshot", map[string]any{"format": "jpeg", "quality": 86, "fromSurface": true}, &screen); err != nil {
		return publisher.Reply{}, err
	}
	check, id, err := c.inspect(cmd, dir)
	if err != nil {
		return publisher.Reply{}, err
	}
	if id != loader || check.State != rep.State {
		return publisher.Reply{}, errPage
	}
	if len(screen.Data) == 0 || len(screen.Data) >= 2<<20 {
		return publisher.Reply{}, errPage
	}
	// 页面排版尚未稳定时展示整张已核验的画面，以免手势落到错误的位置。
	if rep.Panel != nil && (check.Panel == nil || *check.Panel != *rep.Panel) {
		rep.Panel = nil
	}
	rep.Screen = screen.Data
	return rep, nil
}
