package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

// Chromium 的调试通道仅在父子进程之间，通过两个继承的匿名管道收发，不开调试端口。
// 每个浏览器只控制一个标签页，按顺序发命令。后台持续读事件，防止长上传堵住管道。
type chrome struct {
	proc                    *exec.Cmd
	input, output           *os.File
	replies                 chan response
	done                    chan struct{}
	session                 string
	worldFrame, worldLoader string
	worldID                 int
	seq                     int
	last                    time.Time
	verifyingSince          time.Time
	verification            *verificationFrame
	verificationTap         *verificationPoint
	broken                  bool
}

type response struct {
	Method  string `json:"method"`
	Session string `json:"sessionId"`
	Params  struct {
		Type string `json:"type"`
	} `json:"params"`
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

var errBrowser = errors.New("浏览器没有完成操作")
var errPage = errors.New("页面已经变化")

func launch(binary, profile string) (*chrome, error) {
	receive, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer receive.Close()
	read, send, err := os.Pipe()
	if err != nil {
		write.Close()
		return nil, err
	}
	defer send.Close()
	// 扫码登录需要正常的图形浏览器。每个浏览器使用独立的容器内显示器。
	env, closeDisplay, err := startDisplay()
	if err != nil {
		read.Close()
		write.Close()
		return nil, err
	}
	args := []string{"--remote-debugging-pipe", "--user-data-dir=" + profile,
		"--window-size=1120,800", "--no-first-run", "--no-default-browser-check", "--disable-sync", "--disable-background-networking",
		"--disable-gpu", "--disable-extensions", "--disable-component-update", "--disable-breakpad", "--no-pings", "--lang=zh-CN", "about:blank"}
	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.ExtraFiles = []*os.File{receive, send}
	c := &chrome{proc: cmd, input: write, output: read, replies: make(chan response, 8), done: make(chan struct{})}
	if err = cmd.Start(); err != nil {
		read.Close()
		write.Close()
		closeDisplay()
		return nil, err
	}
	go func() {
		_ = cmd.Wait()
		closeDisplay()
		close(c.done)
	}()
	go c.readLoop()
	if err = c.attach(); err != nil {
		c.stop()
		return nil, err
	}
	return c, nil
}

func (c *chrome) readLoop() {
	defer close(c.replies)
	s := bufio.NewScanner(c.output)
	s.Buffer(make([]byte, 32<<10), 4<<20)
	s.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		for i, b := range data {
			if b == 0 {
				return i + 1, data[:i], nil
			}
		}
		return 0, nil, nil
	})
	for s.Scan() {
		var r response
		if json.Unmarshal(s.Bytes(), &r) != nil || (r.ID == 0 && (r.Method != "Page.javascriptDialogOpening" || r.Params.Type != "beforeunload")) {
			continue
		}
		select {
		case c.replies <- r:
		case <-c.done:
			return
		}
	}
}

func (c *chrome) send(session, method string, params any, deadline time.Time) error {
	c.seq++
	m := map[string]any{"id": c.seq, "method": method}
	if session != "" && method != "Browser.close" {
		m["sessionId"] = session
	}
	if params != nil {
		m["params"] = params
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_ = c.input.SetWriteDeadline(deadline)
	if _, err = c.input.Write(append(data, 0)); err != nil {
		return errBrowser
	}
	return nil
}

func (c *chrome) call(method string, params any, result any) error {
	return c.callIn(c.session, method, params, result)
}

func (c *chrome) callIn(session, method string, params any, result any) (err error) {
	// 操作由窗口串行执行。超时或断管后，释放临时对象和解绑子页不能再各等一次。
	if c.broken {
		return errBrowser
	}
	defer func() {
		if err == errBrowser {
			c.broken = true
		}
	}()
	deadline := time.Now().Add(6 * time.Second)
	if err := c.send(session, method, params, deadline); err != nil {
		return err
	}
	id := c.seq
	timeout := time.NewTimer(time.Until(deadline))
	defer timeout.Stop()
	for {
		select {
		case rep, ok := <-c.replies:
			if !ok {
				return errBrowser
			}
			// 只在明确返回固定创作页时处理当前标签的离开提示。不能替用户确认页面弹窗或平台核验。
			// 不嵌套等待第二条命令，否则会把先到达的导航响应读掉。
			if rep.ID == 0 && method == "Page.navigate" && rep.Session == c.session && rep.Method == "Page.javascriptDialogOpening" && rep.Params.Type == "beforeunload" {
				if err := c.send(session, "Page.handleJavaScriptDialog", map[string]bool{"accept": true}, deadline); err != nil {
					return err
				}
				continue
			}
			if rep.ID != id {
				continue
			}
			if rep.Session != session || rep.Error != nil {
				return errPage
			}
			if result != nil {
				return json.Unmarshal(rep.Result, result)
			}
			return nil
		case <-timeout.C:
			return errBrowser
		case <-c.done:
			return errBrowser
		}
	}
}
func (c *chrome) stop() {
	if c == nil {
		return
	}
	// 关闭管道会让 Chromium 正常退出并落盘登录状态。
	c.input.Close()
	select {
	case <-c.done:
	case <-time.After(3 * time.Second):
		_ = c.proc.Process.Kill()
		<-c.done
	}
	c.output.Close()
}

const viewW = 1120
const viewH = 800

func (c *chrome) attach() error {
	var target struct {
		ID string `json:"targetId"`
	}
	if err := c.call("Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		return err
	}
	var out struct {
		ID string `json:"sessionId"`
	}
	if err := c.call("Target.attachToTarget", map[string]any{"targetId": target.ID, "flatten": true}, &out); err != nil {
		return err
	}
	c.session = out.ID
	if err := c.call("Browser.setDownloadBehavior", map[string]string{"behavior": "deny"}, nil); err != nil {
		return err
	}
	if err := c.call("Page.enable", nil, nil); err != nil {
		return err
	}
	return c.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": viewW, "height": viewH, "deviceScaleFactor": 1, "mobile": false}, nil)
}

// 销毁调用产生的远端对象。切页导致上下文失效时不重放原操作。
func (c *chrome) release() {
	_ = c.call("Runtime.releaseObjectGroup", map[string]string{"objectGroup": "creator"}, nil)
}

func readPacket(r io.Reader, v any) error {
	dec := json.NewDecoder(io.LimitReader(r, 65536))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
