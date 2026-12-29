package server

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/tsienwan/aleph/internal/publisher"
)

func (c *chat) publishControl(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
		Job    string `json:"job"`
		Ver    string `json:"ver"`
		Result string `json:"result"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	c.draftMu.Lock()
	defer c.draftMu.Unlock()
	id := r.PathValue("id")
	j := c.publications[id]
	if in.Action == "unlock" {
		if j != nil {
			publicationBusy(w)
			return
		}
		d, ok := c.draftToChange(w, r, in.Ver)
		if !ok {
			return
		}
		if d.Status != "submitting" {
			publicationBusy(w)
			return
		}
		d.Status, d.Updated, d.Confirmed, d.Ver = "draft", time.Now().Unix(), 0, randomID("v_")
		d.Delivery = nil
		if err := c.o.Drafts.Put(d); err != nil {
			writeErr(w, 500, "save_failed", "保存失败。")
			return
		}
		writeJSON(w, 200, map[string]any{"draft": d})
		return
	}
	if j == nil || j.id != in.Job || sessionFor(r.Context()) != j.owner {
		publicationBusy(w)
		return
	}
	switch in.Action {
	case "start", "claim":
		if j.started || (j.mode == "chrome") != (in.Action == "claim") {
			publicationBusy(w)
			return
		}
		if j.mode == "chrome" {
			j.started = true
			j.phase = "upload"
			writeJSON(w, 200, map[string]any{"post": j.post, "sources": j.sources})
			return
		}
		for n, src := range j.sources {
			if src == "" && j.material(n) == nil && !j.ready[n] {
				publicationInvalid(w)
				return
			}
		}
		j.started = true
		j.phase = "upload"
		ctx, cancel := context.WithCancel(context.Background())
		j.cancel = cancel
		go c.runPublication(ctx, j, publisher.Socket(c.o.BrowserSocket))
	case "cancel":
		if j.clicked {
			publicationBusy(w)
			return
		}
		if j.cancel != nil {
			if j.stopResult == "" {
				j.stopResult = "cancelled"
			}
			j.cancel()
		} else {
			c.finishPublicationLocked(j, "cancelled")
		}
	case "authorize":
		// 本机扩展只有在素材、账号、正文均已核对，且原来的登录会话仍持有该任务时才可提交。
		if j.mode != "chrome" || !j.started || j.clicked {
			publicationBusy(w)
			return
		}
		j.clicked = true
		j.phase = "receipt"
		// 本机扩展最多等 40 秒回执。标签页被关闭也能及时转入待核对，绝不重发。
		j.receiptTimer = time.AfterFunc(time.Minute, func() { c.expirePublication(j) })
	case "finish":
		if j.mode != "chrome" || !j.started {
			publicationBusy(w)
			return
		}
		if !slices.Contains([]string{"unknown", "success", "changed", "unsupported", "mismatch", "failed", "expired", "media", "toolong", "unsafe", "identity", "ambiguous"}, in.Result) || (in.Result == "success" && !j.clicked) {
			publicationInvalid(w)
			return
		}
		c.finishPublicationLocked(j, in.Result)
	case "progress":
		if j.mode != "chrome" || !j.started || !slices.Contains([]string{"upload", "write", "verify", "receipt"}, in.Result) {
			publicationInvalid(w)
			return
		}
		if j.clicked {
			if in.Result != "verify" && in.Result != "receipt" {
				publicationInvalid(w)
				return
			}
			if in.Result != j.phase {
				window := time.Minute
				if in.Result == "verify" {
					window = 6 * time.Minute
				}
				j.receiptTimer.Reset(window)
			}
		}
		j.phase = in.Result
	default:
		publicationInvalid(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type creatorBrowser interface {
	Call(context.Context, publisher.Command) (publisher.Reply, error)
}

func (c *chat) runPublication(ctx context.Context, j *publication, b creatorBrowser) {
	result := "media"
	defer func() {
		c.draftMu.Lock()
		defer c.draftMu.Unlock()
		c.finishPublicationLocked(j, result)
	}()
	if ctx.Err() != nil || c.copyMaterials(ctx, j) != nil {
		return
	}
	result = c.executePost(ctx, j, b, time.Second)
}

// 提交只有一次机会。等待上传、编辑器稳定和登录核验时可以轮询，
// 但在提交命令发出后（即使浏览器未返回）只能再读回执。
func (c *chat) executePost(ctx context.Context, j *publication, b creatorBrowser, delay time.Duration) string {
	action := "upload"
	since := time.Now()
	var verifyStart time.Time
	reopened := false
	for {
		if ctx.Err() != nil {
			return "cancelled"
		}
		c.draftMu.Lock()
		if c.publications[j.draft] != j || ctx.Err() != nil {
			c.draftMu.Unlock()
			return "cancelled"
		}
		if action == "submit" {
			if j.clicked {
				c.draftMu.Unlock()
				return "unknown"
			}
			j.clicked = true
		}
		if verifyStart.IsZero() {
			j.phase = action
		} else {
			j.phase = "verify"
		}
		c.draftMu.Unlock()
		cmd := publisher.Command{Profile: j.slot, Platform: j.post.Platform, Post: &j.post, Job: j.id, Action: action}
		rep, err := b.Call(ctx, cmd)
		if err != nil {
			return "offline"
		}
		// 慢上传期间会回收闲置进程。仅在尚未交付任何素材、且收到明确关闭状态时重开一次。
		// 固定使用已确认的独立账号，回到上传步骤仍会再次核对身份。
		if action == "upload" && rep.State == "closed" && !reopened {
			reopened = true
			rep, err = b.Call(ctx, publisher.Command{Action: "open", Platform: cmd.Platform, Profile: cmd.Profile})
			if err != nil || rep.State != "loading" {
				return "offline"
			}
			since = time.Now()
		}
		if rep.State == "verify" || rep.State == "login" {
			// 这里的核验发生在页面尚未允许按钮点击时。核验交给用户，绝不解验证码。
			if action == "submit" {
				return "unknown"
			}
			if verifyStart.IsZero() {
				verifyStart = time.Now()
			}
			c.draftMu.Lock()
			j.phase = "verify"
			c.draftMu.Unlock()
			if time.Since(verifyStart) > 5*time.Minute {
				return "expired"
			}
		} else {
			if !verifyStart.IsZero() {
				since = time.Now()
				verifyStart = time.Time{}
			}
			next := action
			switch {
			case action == "submit":
				if rep.State != "clicked" {
					return "unknown"
				}
				next = "receipt"
			case action == "receipt" && rep.State == "success":
				return "success"
			case action == "write" && rep.State == "ready":
				next = "submit"
			case action == "upload" && rep.State == "uploaded":
				next = "write"
			case rep.State == "waiting" || rep.State == "loading" || rep.State == "editing" || rep.State == "identity":
				patience := 45 * time.Second
				if action == "write" {
					patience = 8 * time.Minute
				}
				if action == "receipt" {
					patience = 40 * time.Second
				}
				if rep.State == "identity" {
					patience = 20 * time.Second
				}
				if time.Since(since) > patience {
					if rep.State == "identity" {
						return "identity"
					}
					return "timeout"
				}
			case rep.State == "closed" || rep.State == "offline":
				return "offline"
			case rep.State == "ambiguous" || rep.State == "changed" || rep.State == "unsafe" || rep.State == "mismatch" || rep.State == "toolong" || rep.State == "media" || rep.State == "failed":
				return rep.State
			default:
				return "unsupported"
			}
			if next != action {
				action = next
				since = time.Now()
				continue
			}
		}
		select {
		case <-ctx.Done():
			return "cancelled"
		case <-time.After(delay):
		}
	}
}
