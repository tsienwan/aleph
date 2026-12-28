package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

var localTopic = regexp.MustCompile(`^c_[0-9a-f]{24}$`)

// 没有留下原连接的会话必须先读远端详情，继续聊过也不能把它当成已核对。
const unverifiedTarget = "unverified:"

// 只认 Aleph 自己生成的根编号；不能让请求或导入的记录指定任意远端会话。
// 地址与发消息时使用的一样，包含反代路径。Host 只是用户设置的合并显示别名，不是路由。
func hermesChatTarget(h store.Hermes, ch store.Chat) string {
	if h.URL == "" || ch.Agent != "hermes" || !localTopic.MatchString(ch.ID) || ch.Session != "aleph-"+ch.ID ||
		ch.Bot != nil && !store.OkProfile(ch.Bot.Profile) {
		return ""
	}
	sum := sha256.Sum256([]byte(h.URL + "\x00" + ch.Bot.ID() + "\x00" + ch.Session))
	return hex.EncodeToString(sum[:])
}

func (c *chat) changedHermes(ch store.Chat) bool {
	return ch.Agent == "hermes" && ch.HermesTarget != "" && ch.HermesTarget != hermesChatTarget(c.o.Store.Hermes(), ch)
}

func chatTargetChanged(w http.ResponseWriter) {
	writeErr(w, http.StatusConflict, "chat_delete_target", "无法核对原会话，请连回原来的 Hermes 并刷新。")
}

// blockDeleting 在同一话题的发送、接着发、发布草稿和删除入口共用，调用方拿着 c.mu。
func (c *chat) blockDeleting(w http.ResponseWriter, id string) bool {
	if !c.deleting[id] {
		return false
	}
	writeErr(w, http.StatusConflict, "chat_deleting", "正在删除这个话题，请稍等。")
	return true
}

// removeHermes 先让远端确认，再删除本地记录和附件。进入和返回时都拿着 c.mu，
// 等网络时放开它，避免一个没有响应的服务卡住所有会话。
func (c *chat) removeHermes(w http.ResponseWriter, r *http.Request, ch store.Chat) bool {
	h := c.o.Store.Hermes()
	if h.URL == "" {
		writeErr(w, http.StatusConflict, "hermes_not_connected", "还没有连接 Hermes。")
		return false
	}
	target := hermesChatTarget(h, ch)
	want := target
	if ch.HermesTarget == "" {
		want = unverifiedTarget + target
	}
	if target == "" || r.URL.Query().Get("hermes") != want || ch.HermesTarget != "" && ch.HermesTarget != target {
		chatTargetChanged(w)
		return false
	}
	c.deleting[ch.ID] = true
	c.mu.Unlock()
	if ch.ProductionTarget != "" {
		if verified, ok := c.productionConn(r.Context(), ch.Agent, ch.Bot.ID(), ch.ProductionTarget); !ok || verified != h {
			c.mu.Lock()
			delete(c.deleting, ch.ID)
			targetInvalid(w)
			return false
		}
	}
	err := hermes.NewBot(h.URL, h.Key, ch.Bot.ID()).DeleteSession(r.Context(), ch.Session, ch.HermesTarget == "")
	c.mu.Lock()
	delete(c.deleting, ch.ID)
	if err != nil {
		var he *hermes.Error
		if errors.As(err, &he) && he.Status == http.StatusConflict && he.Code == "session_active_turn" {
			writeErr(w, http.StatusConflict, "chat_running", "这个会话还在回答，先停下再删。")
		} else {
			writeErr(w, http.StatusBadGateway, "chat_delete_failed", "Hermes 没有确认删除。本地记录已保留，请重试。")
		}
		return false
	}
	return true
}
