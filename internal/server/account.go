package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/auth"
	"github.com/tsienwan/aleph/internal/store"
)

// 账号自救和登录记录：改密码、换验证器、恢复码（丢了验证器时代替动态码，每个只能用一次）、谁在什么时候登录过。
// 改密码、换验证器、生成恢复码都要先当场验证（au.fresh），可用 Passkey、动态码或恢复码。

const (
	recoveryN   = 8
	recoveryLen = 16 // base32 的 16 位是 80 bit，存 SHA-256 就够，不用慢哈希
	maxLogins   = 50
	keepLogins  = 20        // 其中登录成功的至少留这么多条
	failMerge   = time.Hour // 这么久之内连着输错的合成一条
	failWarn    = 5         // 连着错几次放进铃铛
)

func recoveryHash(code string) string {
	sum := sha256.Sum256([]byte("aleph recovery\x00" + code))
	return hex.EncodeToString(sum[:])
}

// recoveryCode 从输入里认出恢复码：去掉空格和横线、不分大小写；不是恢复码的样子就返回空。
func recoveryCode(s string) string {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "", "0", "O", "1", "I").Replace(strings.TrimSpace(s)))
	if len(s) != recoveryLen || strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" {
		return ""
	}
	return s
}

// second 核对第二步：六位动态码，或者一个还没用过的恢复码。对了返回要在账号里记下的改动（动态码不能重复用、恢复码用掉）。
func second(au store.Auth, code string, now time.Time) (use func(*store.Auth), recovery, ok bool) {
	if c := recoveryCode(code); c != "" {
		h := recoveryHash(c)
		hit := false
		for _, x := range au.Recovery {
			hit = subtle.ConstantTimeCompare([]byte(x), []byte(h)) == 1 || hit
		}
		return func(a *store.Auth) {
			a.Recovery = slices.DeleteFunc(a.Recovery, func(x string) bool { return x == h })
		}, true, hit
	}
	step, ok := auth.CheckTOTP(au.TOTPSecret, code, now, au.TOTPLast)
	return func(a *store.Auth) { a.TOTPLast = step }, false, ok
}

// newRecovery 换一组新的恢复码，旧的全部作废。只在这一次返回，之后只看得到还剩几个。
func (a *authn) newRecovery(w http.ResponseWriter, r *http.Request) {
	codes, hashes := []string{}, []string{}
	for range recoveryN {
		c := base32.StdEncoding.EncodeToString(auth.Random(recoveryLen * 5 / 8))
		hashes = append(hashes, recoveryHash(c))
		codes = append(codes, c[:4]+"-"+c[4:8]+"-"+c[8:12]+"-"+c[12:])
	}
	if err := a.o.Store.Update(func(st *store.State) { st.Auth.Recovery = hashes }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"codes": codes})
}

// setPassword 改密码：要当场验证过，还要输对现在的密码。改完别的设备都要重新登录。
func (a *authn) setPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.check.Lock()
	defer a.check.Unlock()
	if a.throttled(w, &a.steps) {
		return
	}
	au := a.o.Store.Get().Auth
	ok := len(in.Old) <= 256 && auth.CheckPassword(au.Password, in.Old)
	a.attempt(&a.steps, ok)
	if !ok {
		writeErr(w, http.StatusForbidden, "bad_old_password", "现在的密码不对。")
		return
	}
	if len([]rune(in.New)) < minPassword || len(in.New) > 256 {
		writeErr(w, http.StatusBadRequest, "weak_password", "密码至少要 10 个字符。")
		return
	}
	hash := auth.HashPassword(in.New)
	if err := a.o.Store.Update(func(st *store.State) { st.Auth.Password = hash }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	a.sessionsRevokeOthers(w, r)
}

// totpBegin 开始换验证器：给出新的密钥。旧的这时候还能用，新的填对一次动态码才换过去。
func (a *authn) totpBegin(w http.ResponseWriter, r *http.Request) {
	p := &pendingSetup{password: sessionHash(r), secret: auth.NewTOTPSecret(), expires: time.Now().Add(15 * time.Minute)}
	a.mu.Lock()
	a.rebind = p
	a.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"secret": p.secret, "uri": auth.TOTPURI(p.secret, "Aleph", "owner")})
}

func (a *authn) totpFinish(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.check.Lock()
	defer a.check.Unlock()
	if a.throttled(w, &a.steps) {
		return
	}
	a.mu.Lock()
	p := a.rebind
	a.mu.Unlock()
	if p == nil || p.password != sessionHash(r) || time.Now().After(p.expires) {
		writeErr(w, http.StatusConflict, "setup_expired", "这次设置已经过期，请从头再来。")
		return
	}
	step, ok := auth.CheckTOTP(p.secret, in.Code, time.Now(), 0)
	a.attempt(&a.steps, ok)
	if !ok {
		writeErr(w, http.StatusForbidden, "bad_code", "动态码不对。")
		return
	}
	if err := a.o.Store.Update(func(st *store.State) { st.Auth.TOTPSecret, st.Auth.TOTPLast = p.secret, step }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	a.mu.Lock()
	a.rebind = nil
	a.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- 登录记录 ----------

// clientAddr 是请求从哪个地址来的：直接连上来的就是对方的地址；经过本机或内网的反向代理时，
// 取代理加在 X-Forwarded-For 最后的那个（前面的是对方自己写的，不可信）。本机的不记。
func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		list := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		if f := net.ParseIP(strings.TrimSpace(list[len(list)-1])); f != nil {
			ip = f
		}
	}
	if ip == nil || ip.IsLoopback() {
		return ""
	}
	return ip.String()
}

// addLogin 记一次登录，最新的在前。放不下时丢最早的；但登录成功的要留一些：
// 认不认得一个地址看的就是它们，不然别人慢慢地一直输错，能把你常用的地方全挤掉。
func addLogin(au *store.Auth, l store.Login) {
	l.ID = store.NewID()
	au.Log = slices.Insert(au.Log, 0, l)
	for len(au.Log) > maxLogins {
		good, bad := 0, 0 // 成功的有几条；最早的一条输错的在哪里
		for i, x := range au.Log {
			if x.OK {
				good++
			} else {
				bad = i
			}
		}
		drop := len(au.Log) - 1
		if au.Log[drop].OK && good <= keepLogins {
			drop = bad
		}
		au.Log = slices.Delete(au.Log, drop, drop+1)
	}
}

// failed 记下一次没登进来的。连着的合成一条：不然有人一直乱试，会把真正的登录挤出去。
func (a *authn) failed(r *http.Request) {
	now, from, device := time.Now().Unix(), clientAddr(r), deviceOf(r.UserAgent())
	a.o.Store.Update(func(st *store.State) {
		if l := st.Auth.Log; len(l) > 0 && !l[0].OK && now-l[0].At < int64(failMerge.Seconds()) {
			l[0].N++
			l[0].At, l[0].From, l[0].Device = now, from, device
			return
		}
		addLogin(&st.Auth, store.Login{At: now, N: 1, From: from, Device: device})
	})
}

func (a *authn) loginLog(w http.ResponseWriter, r *http.Request) {
	list := a.o.Store.Get().Auth.Log
	if list == nil {
		list = []store.Login{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"logins": list})
}

// loginItems 是铃铛里的登录：别的设备新登录了，或者有人连着输错。session 是哪个会话登录的，给它自己看时去掉。
func loginItems(au store.Auth) []InboxItem {
	out := []InboxItem{}
	for _, l := range au.Log {
		if l.At <= au.LogSeen || len(out) >= inboxPerKind {
			break
		}
		if !l.OK && l.N < failWarn {
			continue
		}
		it := InboxItem{ID: "login:" + l.ID, Kind: "login", Title: l.Device, Detail: l.From, At: l.At, Link: "/settings/account", session: l.Session}
		if !l.OK {
			it.What, it.Count = "failed", l.N
		}
		out = append(out, it)
	}
	return out
}
