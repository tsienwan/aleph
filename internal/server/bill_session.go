package server

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/store"
)

const (
	billCapturePath = "/api/v1/ledger/capture"
	billHeader      = "X-Aleph-Bill"
	billSessionTTL  = 180 * 24 * time.Hour
	maxBillSessions = 5
)

type billSessionKey struct{}

// 同一实例的备用地址也不共享凭据。非十六进制前缀保证记账摘要永远不等于 Cookie 摘要。
func billScope(r *http.Request) string {
	return "bill:" + hashToken("https://"+strings.ToLower(r.Host)) + ":"
}

func billHex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

type billDevice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Expires  int64  `json:"expires"`
	LastUsed int64  `json:"last_used"`
}

func (a *authn) billSessions(w http.ResponseWriter, r *http.Request) {
	enabled := a.https(r)
	items := []billDevice{}
	// 配额按实例计算，只有当前 HTTPS 地址下的设备才能显示明细。
	total := 0
	now, scope := time.Now().Unix(), billScope(r)
	for _, s := range a.o.Store.Get().Auth.Sessions {
		if s.Method != "bill" || s.Expires <= now {
			continue
		}
		total++
		if enabled && strings.HasPrefix(s.Hash, scope) {
			items = append(items, billDevice{s.ID, s.Device, s.Expires, s.LastUsed})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled, "total": total, "items": items})
}

// pairBill 由登录的网页在刚验证后调用。设备在本地生成随机凭据，只提交摘要。
// 服务端从不回传凭据，凭据也不能用作网页登录。撤销和重置登录沿用原有会话机制。
func (a *authn) pairBill(w http.ResponseWriter, r *http.Request) {
	if !a.https(r) {
		writeErr(w, http.StatusForbidden, "bill_https", "请用公开的 HTTPS 地址打开 Aleph 后再配对。")
		return
	}
	var in struct {
		Name   string `json:"name"`
		Digest string `json:"digest"`
	}
	if !readLedgerJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if !billHex(in.Digest) || in.Name == "" || utf8.RuneCountInString(in.Name) > 32 ||
		strings.IndexFunc(in.Name, func(c rune) bool { return !unicode.IsPrint(c) }) >= 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "请检查记账设备名称和配对信息。")
		return
	}
	full := errors.New("记账设备已满")
	expired := errors.New("登录已失效")
	owner, hash := sessionHash(r), billScope(r)+hashToken(in.Digest)
	var paired store.Session
	err := a.o.Store.UpdateChecked(func(st *store.State) error {
		now := time.Now()
		// 慢请求读完后复核网页会话，避免在退出其他设备后，又从被退出的会话配对。
		list := slices.DeleteFunc(st.Auth.Sessions, func(s store.Session) bool { return s.Expires <= now.Unix() })
		if !slices.ContainsFunc(list, func(s store.Session) bool { return s.Method != "bill" && s.Hash == owner }) {
			return expired
		}
		st.Auth.Sessions = list
		count := 0
		for _, s := range list {
			if s.Method == "bill" {
				if s.Hash == hash {
					paired = s // 配对响应丢失后重试，不能多占名额或延长有效期。
					return nil
				}
				count++
			}
		}
		if count >= maxBillSessions {
			return full
		}
		paired = store.Session{
			ID: store.NewID(), Method: "bill", Device: in.Name, Hash: hash,
			Created: now.Unix(), Expires: now.Add(billSessionTTL).Unix(),
		}
		st.Auth.Sessions = append(list, paired)
		addLogin(&st.Auth, store.Login{At: now.Unix(), OK: true, Device: in.Name, Method: "bill", Session: paired.ID, From: clientAddr(r)})
		return nil
	})
	switch err {
	case nil:
		writeJSON(w, http.StatusOK, map[string]any{"id": paired.ID, "expires": paired.Expires})
	case expired:
		writeErr(w, http.StatusUnauthorized, "unauthorized", "请先登录。")
	case full:
		writeErr(w, http.StatusConflict, "bill_limit", "最多配对 5 台记账设备，请先移除不用的设备。")
	default:
		writeErr(w, http.StatusInternalServerError, "save_failed", "暂时无法保存记账设备。")
	}
}

func (a *authn) billLogin(r *http.Request) (store.Session, bool) {
	keys := r.Header.Values(billHeader)
	if !a.https(r) || r.Method != http.MethodPost || r.URL.EscapedPath() != billCapturePath ||
		r.URL.RawQuery != "" || len(keys) != 1 || !billHex(keys[0]) || len(r.Header.Values("Origin")) != 1 ||
		!strings.EqualFold(r.Header.Get("Origin"), "https://"+r.Host) {
		return store.Session{}, false
	}
	now := time.Now().Unix()
	session, ok := a.o.Store.BillSession(billScope(r)+hashToken(hashToken(keys[0])), now)
	if ok {
		a.touchSession(session.Hash, session.LastUsed, now)
	}
	return session, ok
}

// 写入前再次检查。旧请求即使跨过了撤销和重新配对，也不能借用新会话。
func (a *authn) billSessionActive(session store.Session) bool {
	s, ok := a.o.Store.BillSession(session.Hash, time.Now().Unix())
	return ok && s.ID == session.ID
}
