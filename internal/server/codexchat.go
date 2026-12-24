package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/codex"
	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

// Codex 经 Aleph 节点（cmd/aleph-node）接进来：节点装在有 Codex 的机器上，工作目录和沙箱在节点上定，
// Aleph 只能发消息、停下。Codex 的非交互模式没有审批，沙箱不允许的操作直接失败；
// 会话的 Session 在第一轮之后换成 Codex 的会话编号，后面的消息接着这个会话。

var codexThread = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (c *chat) codexCl() (*codex.Client, bool) {
	h := c.o.Store.Codex()
	return codex.New(h.URL, h.Key), h.URL != ""
}

// codexView 是设置页看到的样子；连着时顺便读一下节点（版本、沙箱、工作目录名）。
func (c *chat) codexView(ctx context.Context, h store.AgentConn) map[string]any {
	v := map[string]any{"connected": h.URL != "", "url": h.URL}
	if h.URL != "" {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		if in, err := codex.New(h.URL, h.Key).Info(ctx); err == nil {
			v["node"] = in
		} else {
			v["error"] = err.Error()
		}
	}
	return map[string]any{"codex": v}
}

func (c *chat) getCodex(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, c.codexView(r.Context(), c.o.Store.Codex()))
}

func (c *chat) connectCodex(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL string `json:"url"`
		Key string `json:"key"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	base, err := hermes.CleanURL(in.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "hermes_bad_url", strings.ReplaceAll(err.Error(), "hermes.example.com", "node.example.com"))
		return
	}
	cur := c.o.Store.Codex()
	key := strings.TrimSpace(in.Key)
	if key == "" {
		if cur.URL != base {
			writeErr(w, http.StatusBadRequest, "codex_key_required", "地址变了，需要重新填写节点的访问密钥。")
			return
		}
		key = cur.Key
	}
	if len(key) > 512 {
		writeErr(w, http.StatusBadRequest, "bad_token", "令牌太长了。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if _, err := codex.New(base, key).Info(ctx); err != nil {
		chatFail(w, err)
		return
	}
	next := store.AgentConn{URL: base, Key: key}
	if err := c.o.Store.SetCodex(next); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, c.codexView(r.Context(), next))
}

func (c *chat) disconnectCodex(w http.ResponseWriter, r *http.Request) {
	if err := c.o.Store.SetCodex(store.AgentConn{}); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"codex": map[string]any{"connected": false, "url": ""}})
}

// followCodex 跑 Codex 的一轮：把 Codex 的事件换成和 Hermes 一样的几种（说的话、思考、工具），连接结束就是这一轮结束。
func (c *chat) followCodex(ctx context.Context, cx *codex.Client, ru *run, t hermes.Turn, ch store.Chat) {
	turn := codex.Turn{Text: t.Text}
	if codexThread.MatchString(ch.Session) {
		turn.Thread = ch.Session
	}
	for _, im := range t.Images {
		turn.Images = append(turn.Images, codex.Image{Type: im.Type, Data: im.Data})
	}
	thread := ""
	ended, failed := false, ""
	err := cx.Run(ctx, turn, func(e codex.Event) {
		switch e.Type {
		case "thread.started":
			if codexThread.MatchString(e.ThreadID) {
				thread = e.ThreadID
			}
		case "item.started", "item.updated", "item.completed":
			if e.Item != nil {
				codexItem(ru, e.Type == "item.completed", e.Item)
			}
		case "turn.completed":
			ended = true
		case "turn.failed":
			ended, failed = true, "Codex 没能完成这一轮。"
			if e.Error != nil && e.Error.Message != "" {
				failed = e.Error.Message
			}
		case "error":
			if e.Message != "" {
				failed = e.Message
			}
		}
	})
	stopped := ru.isStopping()
	ru.update(func(v *RunView) {
		switch {
		case stopped:
			v.State = "cancelled"
		case failed != "":
			v.State, v.Error = "failed", clip(failed, 500)
		case err != nil && ctx.Err() == context.DeadlineExceeded:
			v.State, v.Error = "failed", "回答太久了，Aleph 不再等它。"
		case err != nil:
			v.State, v.Error = "failed", clip(err.Error(), 500)
		case !ended:
			v.State, v.Error = "failed", "Codex 节点没说完就断开了。"
		default:
			v.State = "completed"
		}
		for i := range v.Tools {
			v.Tools[i].Done = true
		}
	})
	ru.cancel()
	// 记下 Codex 的会话编号，下一条消息接着这个会话
	if thread != "" && thread != ch.Session {
		if _, err := c.o.Chats.Edit(ch.ID, func(ch *store.Chat) error {
			ch.Session = thread
			return nil
		}); err != nil && !errors.Is(err, store.ErrNoChat) {
			log.Printf("记不下会话 %s 的 Codex 编号：%v", ch.ID, err)
		}
	}
	c.wrapUp(ru)
}

// codexItem 把 Codex 的一件事记进这一轮。说的话和想的只在完成时记（Codex 整段给）；命令、改文件、调工具记成工具。
func codexItem(ru *run, done bool, it *codex.Item) {
	switch it.Type {
	case "agent_message":
		if !done || strings.TrimSpace(it.Text) == "" {
			return
		}
		ru.update(func(v *RunView) {
			if v.Text != "" && !strings.HasSuffix(v.Text, "\n\n") {
				v.Text += "\n\n"
			}
			v.Text += it.Text
		})
	case "reasoning":
		if done && it.Text != "" {
			apply(ru, hermes.Event{Type: "reasoning.available", Raw: map[string]any{"text": it.Text}})
		}
	case "command_execution", "file_change", "mcp_tool_call", "web_search":
		name, preview := codexTool(it)
		ru.update(func(v *RunView) {
			i := len(v.Tools) - 1
			for ; i >= 0 && v.Tools[i].ID != it.ID; i-- {
			}
			if i < 0 {
				v.Tools = append(v.Tools, store.ToolUse{ID: it.ID, Tool: name, Preview: clip(preview, maxToolText)})
				i = len(v.Tools) - 1
			}
			if done {
				tu := &v.Tools[i]
				tu.Done = true
				tu.Error = it.Status == "failed" || it.Status == "declined" || (it.ExitCode != nil && *it.ExitCode != 0)
				if it.Output != "" {
					tu.Result = clipTail(it.Output, maxToolText)
				} else if it.Msg != "" {
					tu.Result = clip(it.Msg, maxToolText)
				}
			}
		})
	}
}

func codexTool(it *codex.Item) (name, preview string) {
	switch it.Type {
	case "command_execution":
		return "shell", unwrapShell(it.Command)
	case "file_change":
		var paths []string
		for _, ch := range it.Changes {
			paths = append(paths, ch.Kind+" "+ch.Path)
		}
		return "edit", strings.Join(paths, "\n")
	case "mcp_tool_call":
		args := ""
		if len(it.Args) > 0 && string(it.Args) != "null" {
			var x any
			if json.Unmarshal(it.Args, &x) == nil {
				b, _ := json.Marshal(x)
				args = string(b)
			}
		}
		return clip(it.Server+"."+it.Tool, 80), args
	default:
		return "web_search", it.Query
	}
}

// Codex 报的命令外面包着一层 shell：Windows 上是 "C:\\...\\powershell.exe" -Command "…"（里面的反斜杠还转义过一次），
// 别的系统上是 bash -lc '…'。显示时只留里面真正的命令。
var (
	psWrap = regexp.MustCompile(`(?is)^"?[^"]*?\b(?:powershell|pwsh)(?:\.exe)?"?\s+(?:-NoProfile\s+)?-(?:Command|c)\s+(.+)$`)
	shWrap = regexp.MustCompile(`(?s)^(?:/(?:usr/)?bin/)?(?:bash|zsh|sh)\s+-l?c\s+(.+)$`)
)

func unwrapShell(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	unquote := func(s string) string {
		s = strings.TrimSpace(s)
		if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
			return s[1 : len(s)-1]
		}
		return s
	}
	if m := psWrap.FindStringSubmatch(cmd); m != nil {
		return strings.ReplaceAll(unquote(m[1]), `\\`, `\`)
	}
	if m := shWrap.FindStringSubmatch(cmd); m != nil {
		return unquote(m[1])
	}
	return cmd
}

// clipTail 留最后 n 个字（命令输出的结尾最有用）。
func clipTail(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return "…" + string(r[len(r)-n:])
}
