package server

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/tsienwan/aleph/internal/store"
	"github.com/tsienwan/aleph/internal/update"
)

// 检查更新和升级：看状态、选自动还是手动、马上检查、马上升级。逻辑和签名校验在 internal/update。

type updates struct {
	o Options
	u *update.Updater
}

type updateReply struct {
	update.Status
	Auto bool `json:"auto"`
}

func (p *updates) write(w http.ResponseWriter, status int) {
	writeJSON(w, status, updateReply{p.u.Status(), p.o.Store.Get().Update.Auto})
}

func (p *updates) fail(w http.ResponseWriter, status int, err error) {
	var n *update.Note
	if errors.As(err, &n) {
		writeErr(w, status, n.Code, n.Message)
		return
	}
	writeErr(w, status, "update_failed", "升级没有成功。")
}

func (p *updates) get(w http.ResponseWriter, r *http.Request) { p.write(w, http.StatusOK) }

func (p *updates) set(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Auto bool `json:"auto"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if st := p.u.Status(); in.Auto && !st.CanApply {
		p.fail(w, http.StatusConflict, st.Reason)
		return
	}
	if err := p.o.Store.Update(func(s *store.State) { s.Update.Auto = in.Auto }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "设置没有保存成功。")
		return
	}
	p.write(w, http.StatusOK)
}

func (p *updates) check(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := p.u.Check(ctx); err != nil {
		p.fail(w, http.StatusBadGateway, err)
		return
	}
	p.write(w, http.StatusOK)
}

func (p *updates) apply(w http.ResponseWriter, r *http.Request) {
	if st := p.u.Status(); !st.CanApply {
		p.fail(w, http.StatusConflict, st.Reason)
		return
	}
	if err := p.u.Start(15 * time.Minute); err != nil {
		p.fail(w, http.StatusConflict, err)
		return
	}
	p.write(w, http.StatusAccepted)
}

// quietAfter 是多久没有请求才算没人在用。
const quietAfter = 10 * time.Minute

// activity 记着有没有人在用：正在处理几个请求（视频、上传、事件流都算），最近一个是什么时候结束的。
type activity struct {
	now  atomic.Int64
	last atomic.Int64
}

func (a *activity) watch(next http.Handler) http.Handler {
	a.last.Store(time.Now().Unix())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.now.Add(1)
		defer func() {
			a.last.Store(time.Now().Unix())
			a.now.Add(-1)
		}()
		next.ServeHTTP(w, r)
	})
}

func (a *activity) quiet() bool {
	return a.now.Load() == 0 && time.Since(time.Unix(a.last.Load(), 0)) > quietAfter
}

// idle 报告没有 Agent 正在回答。
func (c *chat) idle() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, x := range c.runs {
		if !x.done() {
			return false
		}
	}
	return len(c.fetching) == 0
}

// idle 报告没有视频在转换。
func (r *remuxer) idle() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, j := range r.jobs {
		if j.State == "waiting" || j.State == "running" {
			return false
		}
	}
	return true
}
