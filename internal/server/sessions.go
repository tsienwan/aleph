package server

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 登录过的设备：设置页列出还有效的会话，可以单个退出，或者退出除了这台以外的所有设备。
// 退出别的设备要先当场输过动态码（au.fresh）：否则偷到会话的人可以反过来把所有者踢下线，
// 而所有者重新登录后，他又能再踢一次。退出这台设备就是“退出登录”，不用动态码。

type sessionView struct {
	ID       string `json:"id"`
	Device   string `json:"device,omitempty"` // 认不出时为空，界面写“未知设备”
	Method   string `json:"method,omitempty"` // password | passkey | bill；迁移来的旧会话为空
	Created  int64  `json:"created_at,omitempty"`
	LastUsed int64  `json:"last_used,omitempty"`
	Current  bool   `json:"current,omitempty"` // 就是发这个请求的设备
}

// lastSeen 是一个会话最近有动静的时间：用过就是用的时间，否则是登录的时间。
func lastSeen(s store.Session) int64 { return max(s.LastUsed, s.Created) }

// forget 丢掉内存里和一个会话有关的记录（刚验证过动态码、最近使用的写盘时间）。
func (a *authn) forget(hash string) {
	a.mu.Lock()
	delete(a.stepUp, hash)
	delete(a.touched, hash)
	a.mu.Unlock()
	if a.onForget != nil {
		a.onForget(hash)
	}
}

func (a *authn) sessions(w http.ResponseWriter, r *http.Request) {
	me, now := sessionHash(r), time.Now().Unix()
	out := []sessionView{}
	for _, s := range a.o.Store.Get().Auth.Sessions {
		if s.Expires <= now {
			continue
		}
		out = append(out, sessionView{ID: s.ID, Device: s.Device, Method: s.Method, Created: s.Created, LastUsed: lastSeen(s), Current: s.Hash == me})
	}
	// 这台设备排第一，其余按最近用过的在前。
	slices.SortStableFunc(out, func(x, y sessionView) int {
		if x.Current != y.Current {
			if x.Current {
				return -1
			}
			return 1
		}
		return cmp.Compare(y.LastUsed, x.LastUsed)
	})
	writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
}

// revoke 退出 keep 返回 false 的会话，它们收的通知也一起停（丢了的手机不能退出以后还弹出会话内容），返回退出了几个。
// 有的订阅对不上还在的会话：登录到期以后没再打开过，或者是以前的版本留下的。others 是退出其他所有设备，这样的一律去掉；
// 只退一台时，去掉和它名字一样的。宁可多去掉，那台设备重新打开通知就行。
func (a *authn) revoke(others bool, keep func(store.Session) bool) (int, error) {
	var gone []store.Session
	err := a.o.Store.Update(func(st *store.State) {
		gone = nil
		left := map[string]bool{}
		st.Auth.Sessions = slices.DeleteFunc(st.Auth.Sessions, func(s store.Session) bool {
			if keep(s) {
				left[s.ID] = true
				return false
			}
			gone = append(gone, s)
			return true
		})
		st.Push.Subs = slices.DeleteFunc(st.Push.Subs, func(p store.PushSub) bool {
			return !left[p.Session] && (others || slices.ContainsFunc(gone, func(s store.Session) bool {
				// 记账登录不能订阅推送，其自定义设备名也不能用来匹配旧订阅。
				return s.ID == p.Session || s.Method != "bill" && s.Device == p.Name
			}))
		})
	})
	if err != nil {
		return 0, err
	}
	for _, s := range gone {
		a.forget(s.Hash)
	}
	return len(gone), nil
}

// sessionRevoke 退出另一台设备。这台设备请用“退出登录”。
func (a *authn) sessionRevoke(w http.ResponseWriter, r *http.Request) {
	id, me := r.PathValue("id"), sessionHash(r)
	n, err := a.revoke(false, func(s store.Session) bool { return s.ID != id || s.Hash == me })
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	if n == 0 {
		writeErr(w, http.StatusNotFound, "no_session", "没有这个登录，可能已经退出或过期了。")
		return
	}
	a.sessions(w, r)
}

// sessionsRevokeOthers 退出除了这台以外的所有设备。
func (a *authn) sessionsRevokeOthers(w http.ResponseWriter, r *http.Request) {
	me := sessionHash(r)
	if _, err := a.revoke(true, func(s store.Session) bool { return s.Hash == me }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	a.sessions(w, r)
}

// deviceOf 从 User-Agent 归纳出“系统 · 浏览器”，只留这么点，不存完整的 User-Agent。认不出的部分省掉。
func deviceOf(ua string) string {
	has := func(xs ...string) bool {
		for _, x := range xs {
			if strings.Contains(ua, x) {
				return true
			}
		}
		return false
	}
	os := ""
	switch {
	case has("iPhone"):
		os = "iPhone"
	case has("iPad"):
		os = "iPad"
	case has("Android"):
		os = "Android"
	case has("Windows"):
		os = "Windows"
	case has("CrOS"):
		os = "ChromeOS"
	case has("Macintosh", "Mac OS X"):
		os = "Mac"
	case has("Linux"):
		os = "Linux"
	}
	browser := ""
	switch {
	case has("Edg/", "EdgiOS/", "EdgA/"):
		browser = "Edge"
	case has("OPR/"):
		browser = "Opera"
	case has("Firefox/", "FxiOS/"):
		browser = "Firefox"
	case has("SamsungBrowser/"):
		browser = "Samsung Internet"
	case has("Chrome/", "CriOS/"):
		browser = "Chrome"
	case has("Safari/"):
		browser = "Safari"
	}
	switch {
	case os != "" && browser != "":
		return os + " · " + browser
	case os != "":
		return os
	}
	return browser
}
