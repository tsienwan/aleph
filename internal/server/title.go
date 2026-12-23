package server

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/codex"
	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/openclaw"
	"github.com/tsienwan/aleph/internal/store"
)

// 会话标题：新会话先用第一条消息当标题；第一轮回答完以后，让同一个 Agent 另外起一个短标题
// （单独的一问一答，不进这个会话的上下文：Hermes、OpenClaw 用另一个会话编号，Codex 用不保存的一次性会话）。
// 你改过的标题不会再被自动起的盖掉。

// noTitles 为真时不自动起标题（测试里关掉，免得假的 Agent 多收到一问）。
var noTitles atomic.Bool

const (
	titleMax     = 40 // 标题最多多少字
	titleTimeout = 2 * time.Minute
)

// titlePrompt 是让 Agent 起标题的话。对话内容截短，免得太长。
func titlePrompt(user, answer string) string {
	return fmt.Sprintf("给下面这段对话起一个简短的标题：不超过 16 个字（英文不超过 6 个词），用对话所用的语言，说清要做的事。"+
		"不要引号、句号、表情和任何解释，不要调用任何工具，只输出标题本身。\n\n用户：%s\n\n回答：%s",
		clip(user, 600), clip(answer, 1200))
}

// cleanTitle 从 Agent 的回答里取出标题：第一行非空的字，去掉引号、开头的“标题：”和结尾的标点。
func cleanTitle(s string) string {
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimLeft(line, "#*-> ")
		for _, p := range []string{"标题：", "标题:", "Title:", "title:"} {
			line = strings.TrimSpace(strings.TrimPrefix(line, p))
		}
		// 引号和结尾的标点可能套着好几层（“标题”。），反复去到不变为止
		for prev := ""; prev != line; {
			prev = line
			line = strings.Trim(line, "\"'“”‘’「」『』《》`*_ ")
			line = strings.TrimRight(line, "。．.！!？?；;，,、 ")
		}
		line = strings.Join(strings.Fields(line), " ")
		if line != "" {
			return clip(line, titleMax)
		}
	}
	return ""
}

// maybeTitle 在第一轮回答完以后起标题。在 wrapUp 里调用。
func (c *chat) maybeTitle(chatID string, v RunView) {
	if noTitles.Load() || v.State != "completed" || strings.TrimSpace(v.Text) == "" {
		return
	}
	ch, ok := c.o.Chats.Get(chatID)
	if !ok || ch.TitleBy != "" {
		return
	}
	answers, user := 0, ""
	for _, m := range ch.Messages {
		if m.Role == "assistant" {
			answers++
		}
		if m.Role == "user" && user == "" {
			user = m.Text
		}
	}
	if answers != 1 || user == "" {
		return
	}
	go c.autoTitle(ch, user, v.Text)
}

func (c *chat) autoTitle(ch store.Chat, user, answer string) {
	ctx, cancel := context.WithTimeout(context.Background(), titleTimeout)
	defer cancel()
	raw, err := c.askTitle(ctx, ch, titlePrompt(user, answer))
	title := cleanTitle(raw)
	if err != nil || title == "" {
		if err != nil {
			log.Printf("给会话 %s 起标题失败：%v", ch.ID, err)
		}
		return
	}
	if _, err := c.o.Chats.SetTitle(ch.ID, title, "auto"); err != nil && err != store.ErrNoChat {
		log.Printf("记不下会话 %s 的标题：%v", ch.ID, err)
	}
}

// askTitle 用会话自己的 Agent 问一次，返回它的回答。
func (c *chat) askTitle(ctx context.Context, ch store.Chat, prompt string) (string, error) {
	session := "aleph-title-" + ch.ID
	switch ch.Agent {
	case "openclaw":
		oc, ok := c.claw()
		if !ok {
			return "", nil
		}
		var b strings.Builder
		err := oc.Chat(ctx, openclaw.Turn{Text: prompt, User: session, Model: ch.Model.Model}, func(kind, s string) {
			if kind != "think" {
				b.WriteString(s)
			}
		})
		return b.String(), err
	case "codex":
		cx, ok := c.codexCl()
		if !ok {
			return "", nil
		}
		var out, failed string
		err := cx.Run(ctx, codex.Turn{Text: prompt, Ephemeral: true}, func(e codex.Event) {
			if e.Type == "item.completed" && e.Item != nil && e.Item.Type == "agent_message" {
				out = e.Item.Text
			}
			if e.Type == "turn.failed" && e.Error != nil {
				failed = e.Error.Message
			}
		})
		if err == nil && failed != "" {
			err = fmt.Errorf("%s", failed)
		}
		return out, err
	default:
		cl, ok := c.clientOf(ch.Bot)
		if !ok {
			return "", nil
		}
		id, err := cl.Start(ctx, hermes.Turn{Text: prompt, Session: session, Provider: ch.Model.Provider, Model: ch.Model.Model, Effort: "none"}, randomID("t_"))
		if err != nil {
			return "", err
		}
		for {
			st, err := cl.Get(ctx, id)
			switch {
			case err != nil:
				return "", err
			case st.Status == "completed":
				return st.Output, nil
			case st.Status == "failed" || st.Status == "cancelled" || st.Status == "interrupted":
				return "", fmt.Errorf("Hermes 没答完：%s", st.Error)
			}
			select {
			case <-ctx.Done():
				cl.Stop(context.Background(), id)
				return "", ctx.Err()
			case <-time.After(1500 * time.Millisecond):
			}
		}
	}
}

// rename 是你手动改标题。
func (c *chat) rename(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title string `json:"title"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	title := strings.Join(strings.Fields(in.Title), " ")
	if title == "" || utf8.RuneCountInString(title) > 80 {
		writeErr(w, http.StatusBadRequest, "bad_title", "标题不能为空，也不能超过 80 个字。")
		return
	}
	if _, err := c.o.Chats.SetTitle(r.PathValue("id"), title, "user"); err == store.ErrNoChat {
		writeErr(w, http.StatusNotFound, "chat_not_found", "没有这个会话。")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"title": title, "title_by": "user"})
}
