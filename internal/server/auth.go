package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/auth"
	"github.com/tsienwan/aleph/internal/store"
)

const (
	sessionCookie = "aleph_session"
	sessionTTL    = 30 * 24 * time.Hour
	ceremonyTTL   = 5 * time.Minute
	// stepUpTTL 是当场验证身份后，这个会话可以改敏感设置的时长。
	stepUpTTL   = 5 * time.Minute
	minPassword = 10
	maxPasskeys = 10
	// maxSessions 是同时保留的网页会话数，超过时退出最久没用的那个。记账设备有独立上限。
	maxSessions = 30
	// touchEvery：会话的“最近使用”隔多久才写一次盘。每张封面都是一个请求，不能每次都写。
	touchEvery = 10 * 60
	// maxTries 是没见过的地址合起来连着能输错几次密码，用掉的每分钟补回一次。
	maxTries = 30
	// failForget：一个地址这么久没有再输错，就从头数。
	failForget = time.Hour
)

// authn 是登录：首次设置、密码加动态码、Passkey、会话。只有一个账号，就是所有者。
type authn struct {
	o        Options
	mu       sync.Mutex
	onForget func(string) // 会话删除后停止该登录的播放读取
	// check 让核对凭据的请求一个一个来：先看有没有锁住、再核对、再记下结果，整段不和别的请求交错。
	// 否则同时发来的一批请求会在第一次失败被记下之前全部通过“锁住了没有”的检查，失败次数的上限就形同虚设；
	// 动态码“同一个不能用两次”的检查和记下也要在同一段里完成。
	check sync.Mutex
	// 首次设置要用的设置码：只在还没有账号时存在，打印在启动日志里，证明来设置的人能看到服务器的日志。
	setupCode string
	pending   *pendingSetup
	rebind    *pendingSetup // 正在换的验证器；password 里放的是哪个会话在换
	// ceremony 是正在添加的 Passkey。登录用的不放在这里：谁都能点 Passkey 登录，存着就能被人塞满、挤掉（见 newTicket）。
	ceremony map[string]ceremony
	seal     []byte                        // 给 Passkey 登录的编号签名用，只在内存里，重启就换
	used     map[[ticketLen]byte]time.Time // 登录成功过的编号，记到过期为止

	// 失败的次数和锁定到什么时候。首次设置、登录、登录后再次验证分开算：
	// 不然外人在登录页上乱试，就能让已经登录的所有者改不了设置。
	setups limiter
	steps  limiter
	// 登录按来源的地址分开算：合在一起算的话，外人隔一会儿错一次，就能让所有者一直用不了密码。
	from  map[string]*limiter
	tries budget
	// stepUp 按会话令牌的哈希记录当场验证的有效期，只放在内存里，服务重启后重新验证。
	stepUp map[string]time.Time
	// touched 记着每个会话最近一次写下“最近使用”的时间，同时到来的一批请求只写一次。
	touched map[string]int64
}

// limiter 数连续失败了几次、锁到什么时候。
type limiter struct {
	failures int
	until    time.Time
	last     time.Time // 最近一次失败
}

// budget 是没见过的地址合起来还能试几次：不停换地址的人，每个地址都锁不住他。
// 用完了只是变慢（每分钟补回一次），不整个锁上一段时间，那样又成了谁都能把所有者关在外面。
type budget struct {
	used float64
	at   time.Time
}

// left 先把过去这段时间补回来，再说还能不能试。
func (b *budget) left(now time.Time) bool {
	b.used = max(0, b.used-now.Sub(b.at).Minutes())
	b.at = now
	return b.used <= maxTries-1
}

type pendingSetup struct {
	password string // 哈希
	secret   string
	expires  time.Time
}

type ceremony struct {
	challenge []byte
	expires   time.Time
}

func newAuthn(o Options) *authn {
	a := &authn{o: o, ceremony: map[string]ceremony{}, seal: auth.Random(32), used: map[[ticketLen]byte]time.Time{},
		from: map[string]*limiter{}, stepUp: map[string]time.Time{}, touched: map[string]int64{}}
	if o.Store.Get().Auth.Password == "" {
		a.setupCode = auth.B64.EncodeToString(auth.Random(9))
		log.Printf("还没有设置登录。打开 Aleph 完成首次设置，设置码：%s", a.setupCode)
	}
	return a
}

// https 报告请求是不是经由启动时给的 https 公开地址（或备用地址）来的：决定 Cookie 要不要带 Secure、Passkey 认哪个来源。
func (a *authn) https(r *http.Request) bool {
	u := a.o.site(r.Host)
	return u != nil && u.Scheme == "https"
}

// expect 给出 Passkey 认的来源（origin）和站点（rpID）。主机名已经由 guard 核对过是本机地址或启动时给的公开地址。
// 从备用地址来的，来源是那个备用地址，站点仍然是对外地址的域名，所以录一次 Passkey 每个地址都能用。
func (a *authn) expect(r *http.Request, challenge []byte) auth.Ceremony {
	scheme, host := "http", r.Host
	if a.https(r) {
		scheme = "https"
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if a.o.site(r.Host) != nil {
		host = a.o.PublicURL.Hostname()
	}
	return auth.Ceremony{Challenge: challenge, Origin: scheme + "://" + r.Host, RPID: host}
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// authed 报告请求带的会话是不是有效；有效时顺便记下它最近用过（隔 touchEvery 才写一次盘）。
func (a *authn) authed(r *http.Request) bool {
	h := sessionHash(r)
	if h == "" {
		return false
	}
	now := time.Now().Unix()
	last, ok := a.o.Store.CheckSession(h, now)
	if ok {
		a.touchSession(h, last, now)
	}
	return ok
}

func (a *authn) touchSession(h string, last, now int64) {
	if now-last < touchEvery {
		return
	}
	a.mu.Lock()
	stale := now-a.touched[h] >= touchEvery
	if stale {
		a.touched[h] = now
	}
	a.mu.Unlock()
	if stale {
		a.o.Store.Update(func(st *store.State) {
			for i := range st.Auth.Sessions {
				if st.Auth.Sessions[i].Hash == h {
					st.Auth.Sessions[i].LastUsed = now
				}
			}
		})
	}
}

// sessionHash 返回请求带的会话令牌的哈希；没带时返回空字符串。
func sessionHash(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return ""
	}
	return hashToken(c.Value)
}

// verified 报告这个会话的当场验证是否还在有效期里。
func (a *authn) verified(r *http.Request) bool {
	h := sessionHash(r)
	if h == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Now().Before(a.stepUp[h])
}

// fresh 包住会让别人长期掌握这个账号或连接的操作（添加、删除 Passkey，修改服务地址和令牌）：
// 只登录了还不够，还要在几分钟之内当场验证过身份。这样偷到一个会话的人加不了自己的 Passkey，
// 也换不掉服务的地址去截令牌；会话过期后他就再也进不来。
func (a *authn) fresh(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.verified(r) {
			// 以这次请求时的登记情况为准，添加或删除 Passkey 后不用刷新页面。
			if len(a.o.Store.Get().Auth.Passkeys) > 0 {
				w.Header().Set("X-Aleph-Passkey", "1")
			}
			writeErr(w, http.StatusForbidden, "need_verify", "请先验证身份。")
			return
		}
		next(w, r)
	}
}

// 再次验证只认这个会话为修改敏感设置申请的挑战，不能用来登录或解锁文件夹。
func stepUpPurpose(r *http.Request) string {
	return "step-up\x00" + sessionHash(r)
}

func (a *authn) verifyBegin(w http.ResponseWriter, r *http.Request) {
	a.beginPasskeyProof(w, r, stepUpPurpose(r))
}

// verify 只延长当前会话的敏感操作权限，不创建会话，也不延长登录有效期。
func (a *authn) verify(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code       string        `json:"code"`
		Credential *credentialIn `json:"credential"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	h := sessionHash(r)
	a.check.Lock()
	defer a.check.Unlock()
	use := a.checkProof(w, r, stepUpPurpose(r), in.Code, in.Credential, true)
	if use == nil {
		return
	}
	if err := a.o.Store.Update(func(st *store.State) { use(&st.Auth) }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	now := time.Now()
	a.mu.Lock()
	for k, until := range a.stepUp {
		if now.After(until) {
			delete(a.stepUp, k)
		}
	}
	a.stepUp[h] = now.Add(stepUpTTL)
	a.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]int{"seconds": int(stepUpTTL.Seconds())})
}

// checkProof 核对一种凭据。调用方持有 check 直到写入成功；只有敏感设置接受恢复码。
func (a *authn) checkProof(w http.ResponseWriter, r *http.Request, purpose, code string, credential *credentialIn, allowRecovery bool) func(*store.Auth) {
	if a.throttled(w, &a.steps) {
		return nil
	}
	if credential != nil {
		var use func(*store.Auth)
		var ok bool
		if code == "" {
			use, ok = a.passkeyProof(r, *credential, purpose)
		}
		a.attempt(&a.steps, ok)
		if !ok {
			writeErr(w, http.StatusForbidden, "bad_passkey", "通行密钥验证失败。")
			return nil
		}
		return use
	}
	use, recovery, ok := second(a.o.Store.Get().Auth, code, time.Now())
	ok = ok && (allowRecovery || !recovery)
	a.attempt(&a.steps, ok)
	if !ok {
		writeErr(w, http.StatusForbidden, "bad_code", "动态码不对。")
		return nil
	}
	return use
}

// startSession 新建会话并把 Cookie 发给浏览器。method 是怎么登录的（password 或 passkey）。
// 顺手清掉过期的会话；会话太多时退出最久没用的。
func (a *authn) startSession(w http.ResponseWriter, r *http.Request, method string, change func(*store.Auth)) error {
	token := auth.B64.EncodeToString(auth.Random(32))
	now := time.Now()
	err := a.o.Store.Update(func(st *store.State) {
		if change != nil {
			change(&st.Auth)
		}
		list := slices.DeleteFunc(st.Auth.Sessions, func(s store.Session) bool { return s.Expires <= now.Unix() })
		for len(list) >= maxSessions { // 一样久没用时，退出先登录的
			count, oldest := 0, -1
			for i, s := range list {
				if s.Method == "bill" {
					continue
				}
				count++
				if oldest < 0 || lastSeen(s) < lastSeen(list[oldest]) {
					oldest = i
				}
			}
			if count < maxSessions {
				break
			}
			list = slices.Delete(list, oldest, oldest+1)
		}
		id := store.NewID()
		addLogin(&st.Auth, store.Login{At: now.Unix(), OK: true, Device: deviceOf(r.UserAgent()), From: clientAddr(r), Method: method, Session: id})
		if method == "recovery" {
			method = "password" // 会话只分密码和 Passkey，用了恢复码写在登录记录里
		}
		st.Auth.Sessions = append(list, store.Session{
			ID: id, Hash: hashToken(token), Expires: now.Add(sessionTTL).Unix(),
			Created: now.Unix(), LastUsed: now.Unix(), Device: deviceOf(r.UserAgent()), Method: method,
		})
	})
	if err != nil {
		return err
	}
	// 登录本身就是当场的验证（密码加动态码，或者要求验证本人的 Passkey），刚登录的几分钟里改敏感设置不用再输一次。
	a.mu.Lock()
	a.stepUp[hashToken(token)] = now.Add(stepUpTTL)
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", MaxAge: int(sessionTTL.Seconds()),
		HttpOnly: true, Secure: a.https(r), SameSite: http.SameSiteStrictMode,
	})
	return nil
}

// throttled 在登录失败太多次之后挡住新的尝试；挡住时已经写好响应。
// 调用方要先拿着 a.check，直到记下这次的结果（attempt）为止。
func (a *authn) throttled(w http.ResponseWriter, l *limiter) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Now().Before(l.until) {
		tooMany(w)
		return true
	}
	return false
}

func tooMany(w http.ResponseWriter) {
	writeErr(w, http.StatusTooManyRequests, "too_many_attempts", "失败次数太多，过一会儿再试。")
}

// attempt 记下一次核对的结果。连续失败 5 次后锁 1 分钟，之后每多失败一次翻倍，最多 15 分钟。
func (a *authn) attempt(l *limiter, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ok {
		l.failures = 0
		return
	}
	l.failures++
	l.last = time.Now()
	if l.failures >= 5 {
		lock := time.Minute << min(l.failures-5, 4)
		l.until = l.last.Add(min(lock, 15*time.Minute))
	}
}

// sourceOf 是登录失败按什么算同一个来源：IPv4 是地址，IPv6 是前 64 位（一户人家、一台服务器分到的是一整段，换后半截不花力气）。
// 看不出地址的（本机，或者反向代理没有报）都算同一个。
func sourceOf(addr string) string {
	ip := net.ParseIP(addr)
	if ip == nil || ip.To4() != nil {
		return addr
	}
	return ip.Mask(net.CIDRMask(64, 128)).String()
}

// source 给出这个来源的失败次数，known 说以前有没有从那里登录成功过。顺手清掉很久没有再输错的（还没错过的也清，所以记不了多少）。
// 调用方要拿着 a.check。
func (a *authn) source(r *http.Request, log []store.Login) (l *limiter, known bool) {
	from, now := sourceOf(clientAddr(r)), time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, x := range a.from {
		if now.Sub(x.last) > failForget {
			delete(a.from, k)
		}
	}
	if l = a.from[from]; l == nil {
		l = &limiter{}
		a.from[from] = l
	}
	return l, slices.ContainsFunc(log, func(x store.Login) bool { return x.OK && sourceOf(x.From) == from })
}

func (a *authn) setupBegin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.check.Lock()
	defer a.check.Unlock()
	if a.throttled(w, &a.setups) {
		return
	}
	a.mu.Lock()
	code := a.setupCode
	a.mu.Unlock()
	if code == "" {
		writeErr(w, http.StatusConflict, "already_set_up", "登录已经设置过了。")
		return
	}
	ok := subtle.ConstantTimeCompare([]byte(strings.TrimSpace(in.Code)), []byte(code)) == 1
	a.attempt(&a.setups, ok)
	if !ok {
		writeErr(w, http.StatusForbidden, "bad_setup_code", "设置码不对。它打印在 Aleph 的启动日志里。")
		return
	}
	if len([]rune(in.Password)) < minPassword || len(in.Password) > 256 {
		writeErr(w, http.StatusBadRequest, "weak_password", "密码至少要 10 个字符。")
		return
	}
	p := &pendingSetup{password: auth.HashPassword(in.Password), secret: auth.NewTOTPSecret(), expires: time.Now().Add(15 * time.Minute)}
	a.mu.Lock()
	a.pending = p
	a.mu.Unlock()
	// 密钥只在这一次返回，给所有者录进验证器应用。
	writeJSON(w, http.StatusOK, map[string]string{"secret": p.secret, "uri": auth.TOTPURI(p.secret, "Aleph", "owner")})
}

func (a *authn) setupFinish(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.check.Lock()
	defer a.check.Unlock()
	if a.throttled(w, &a.setups) {
		return
	}
	a.mu.Lock()
	p := a.pending
	a.mu.Unlock()
	if p == nil || time.Now().After(p.expires) {
		writeErr(w, http.StatusConflict, "setup_expired", "这次设置已经过期，请从头再来。")
		return
	}
	step, ok := auth.CheckTOTP(p.secret, in.Code, time.Now(), 0)
	a.attempt(&a.setups, ok)
	if !ok {
		writeErr(w, http.StatusForbidden, "bad_code", "动态码不对。")
		return
	}
	err := a.startSession(w, r, "password", func(au *store.Auth) {
		*au = store.Auth{Password: p.password, TOTPSecret: p.secret, TOTPLast: step, UserHandle: auth.B64.EncodeToString(auth.Random(16)), LogSeen: time.Now().Unix() + 1} // 设置的这一次登录是你自己，不用提醒
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	a.mu.Lock()
	a.pending, a.setupCode = nil, ""
	a.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *authn) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.check.Lock()
	defer a.check.Unlock()
	au := a.o.Store.Get().Auth
	l, known := a.source(r, au.Log)
	if a.throttled(w, l) {
		return
	}
	// 登录成功过的地址不占合计的次数：别人换着地址乱试时，所有者在常用的地方照样进得来。
	if !known && !a.tries.left(time.Now()) {
		tooMany(w)
		return
	}
	// 密码和动态码一起核对，失败时不说是哪一个不对。
	okPassword := au.Password != "" && len(in.Password) <= 256 && auth.CheckPassword(au.Password, in.Password)
	use, recovery, okCode := second(au, in.Code, time.Now())
	ok := okPassword && okCode
	a.attempt(l, ok)
	if !ok {
		if !known {
			a.tries.used++
		}
		a.failed(r)
		writeErr(w, http.StatusForbidden, "bad_login", "密码或动态码不对。")
		return
	}
	method := "password"
	if recovery {
		method = "recovery"
	}
	if err := a.startSession(w, r, method, use); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *authn) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		h := hashToken(c.Value)
		if id, ok := a.o.Store.SessionID(h); ok {
			a.o.Store.Update(func(st *store.State) {
				st.Auth.Sessions = slices.DeleteFunc(st.Auth.Sessions, func(s store.Session) bool { return s.Hash == h })
				// 通知跟着登录走：退出了还往这台设备上弹会话内容，就不算退出
				st.Push.Subs = slices.DeleteFunc(st.Push.Subs, func(p store.PushSub) bool { return p.Session == id })
			})
		}
		a.forget(h)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.https(r), SameSite: http.SameSiteStrictMode})
	// 附件、封面在浏览器缓存里能留几小时到几天，退出以后从历史记录还打得开，让它一起丢掉。只写 cache：语言、主题这些设置要留着。
	w.Header().Set("Clear-Site-Data", `"cache"`)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// newCeremony 记下一次添加 Passkey 的挑战值，返回它的编号。
func (a *authn) newCeremony() (string, []byte) {
	id, challenge := auth.B64.EncodeToString(auth.Random(12)), auth.Random(32)
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	for k, c := range a.ceremony {
		if now.After(c.expires) {
			delete(a.ceremony, k)
		}
	}
	if len(a.ceremony) >= 64 { // 没完成的太多时全部作废，免得被人拿来占内存
		clear(a.ceremony)
	}
	a.ceremony[id] = ceremony{challenge: challenge, expires: now.Add(ceremonyTTL)}
	return id, challenge
}

// takeCeremony 取出并作废一个挑战值：每个只能用一次。
func (a *authn) takeCeremony(id string) ([]byte, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.ceremony[id]
	delete(a.ceremony, id)
	if !ok || time.Now().After(c.expires) {
		return nil, false
	}
	return c.challenge, true
}

// ticketLen 是登录编号里除了签名的部分：16 字节随机数，8 字节过期时间。
const ticketLen = 24

// ticket 是核对过的一次 Passkey 登录。
type ticket struct {
	key       [ticketLen]byte
	challenge []byte
}

func (a *authn) sign(what string, b []byte) []byte {
	m := hmac.New(sha256.New, a.seal)
	m.Write([]byte(what))
	m.Write(b)
	return m.Sum(nil)
}

// newTicket 开始一次 Passkey 登录：编号自带过期时间和签名，挑战值从编号算出来，两样都不用存。
// 没登录的人也能开始，存着的话，他多点几次就能占满、把所有者正在用的那一份挤掉。
func (a *authn) newTicket() (string, []byte) {
	b := binary.BigEndian.AppendUint64(auth.Random(16), uint64(time.Now().Add(ceremonyTTL).Unix()))
	return auth.B64.EncodeToString(append(b, a.sign("ticket", b)...)), a.sign("challenge", b[:ticketLen])
}

// ticket 核对交回来的编号：是这里开出去的、没过期、没有用它登录过。
func (a *authn) ticket(id string) (ticket, bool) {
	raw, err := auth.B64.DecodeString(id)
	if err != nil || len(raw) != ticketLen+sha256.Size {
		return ticket{}, false
	}
	b := raw[:ticketLen]
	if !hmac.Equal(raw[ticketLen:], a.sign("ticket", b)) || time.Now().Unix() >= int64(binary.BigEndian.Uint64(b[16:])) {
		return ticket{}, false
	}
	t := ticket{key: [ticketLen]byte(b), challenge: a.sign("challenge", b)}
	_, used := a.used[t.key]
	return t, !used
}

// spend 记下这一份已经登录成功，截到它的人不能再交一次。按解出来的内容记：同一份编号有好几种写法。
// 只记成功的，外人塞不满。和 ticket 一样，调用方要拿着 a.check。
func (a *authn) spend(t ticket) {
	now := time.Now()
	for k, until := range a.used {
		if now.After(until) {
			delete(a.used, k)
		}
	}
	a.used[t.key] = now.Add(ceremonyTTL)
}

// credentialIn 是浏览器交回来的凭据（PublicKeyCredential 里用到的字段，都是 base64url）。
type credentialIn struct {
	Ceremony          string `json:"ceremony"`
	Name              string `json:"name"`
	ID                string `json:"id"`
	ClientDataJSON    string `json:"client_data"`
	AttestationObject string `json:"attestation"`
	AuthenticatorData string `json:"authenticator_data"`
	Signature         string `json:"signature"`
}

func decode(fields ...string) ([][]byte, bool) {
	out := make([][]byte, len(fields))
	for i, f := range fields {
		b, err := auth.B64.DecodeString(f)
		if err != nil || len(b) == 0 {
			return nil, false
		}
		out[i] = b
	}
	return out, true
}

func (a *authn) passkeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	a.beginPasskeyProof(w, r, "")
}

func (a *authn) beginPasskeyProof(w http.ResponseWriter, r *http.Request, purpose string) {
	id, challenge := a.newTicket()
	writeJSON(w, http.StatusOK, map[string]any{"ceremony": id, "options": map[string]any{
		"challenge":        auth.B64.EncodeToString(a.scopedChallenge(challenge, purpose)),
		"rpId":             a.expect(r, nil).RPID,
		"userVerification": "required",
		"timeout":          int(ceremonyTTL.Milliseconds()),
	}})
}

func (a *authn) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	var in credentialIn
	if !readJSON(w, r, &in) {
		return
	}
	// 这里不看、也不计登录失败的次数：签名没法靠多试几次蒙对，而计进去的话，外人乱试就能把所有者锁在外面。
	a.check.Lock()
	defer a.check.Unlock()
	bad := func() {
		writeErr(w, http.StatusForbidden, "bad_passkey", "这个 Passkey 登录不了。")
	}
	use, ok := a.passkeyProof(r, in, "")
	if !ok {
		bad()
		return
	}
	err := a.startSession(w, r, "passkey", use)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// 复用已登记的通行密钥和单次票据。登录、再次验证和文件夹操作的挑战不能互用。
func (a *authn) scopedChallenge(challenge []byte, purpose string) []byte {
	if purpose == "" {
		return challenge
	}
	return a.sign("scoped-proof\x00"+purpose+"\x00", challenge)
}

// 调用者持有 check，票据、签名计数与动态码一起串行核对。
func (a *authn) passkeyProof(r *http.Request, in credentialIn, purpose string) (func(*store.Auth), bool) {
	t, ok := a.ticket(in.Ceremony)
	raw, ok2 := decode(in.ClientDataJSON, in.AuthenticatorData, in.Signature)
	if !ok || !ok2 {
		return nil, false
	}
	var found *store.Passkey
	passkeys := a.o.Store.Get().Auth.Passkeys
	for i := range passkeys {
		if passkeys[i].ID == in.ID {
			found = &passkeys[i]
		}
	}
	if found == nil {
		return nil, false
	}
	pub, _ := auth.B64.DecodeString(found.PublicKey)
	count, err := a.expect(r, a.scopedChallenge(t.challenge, purpose)).VerifyAssertion(auth.Credential{PublicKey: pub, SignCount: found.SignCount}, raw[0], raw[1], raw[2])
	if err != nil {
		return nil, false
	}
	a.spend(t)
	return func(au *store.Auth) {
		for i := range au.Passkeys {
			if au.Passkeys[i].ID == in.ID {
				au.Passkeys[i].SignCount = count
			}
		}
	}, true
}

type passkeyView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
}

func passkeyList(au store.Auth) map[string]any {
	out := []passkeyView{}
	for _, p := range au.Passkeys {
		out = append(out, passkeyView{p.ID, p.Name, p.CreatedAt})
	}
	return map[string]any{"passkeys": out, "recovery": len(au.Recovery)}
}

func (a *authn) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, passkeyList(a.o.Store.Get().Auth))
}

func (a *authn) passkeyAddBegin(w http.ResponseWriter, r *http.Request) {
	au := a.o.Store.Get().Auth
	if len(au.Passkeys) >= maxPasskeys {
		writeErr(w, http.StatusConflict, "too_many_passkeys", "Passkey 太多了，先删掉不用的。")
		return
	}
	exclude := []map[string]string{}
	for _, p := range au.Passkeys {
		exclude = append(exclude, map[string]string{"type": "public-key", "id": p.ID})
	}
	id, challenge := a.newCeremony()
	writeJSON(w, http.StatusOK, map[string]any{"ceremony": id, "options": map[string]any{
		"challenge":              auth.B64.EncodeToString(challenge),
		"rp":                     map[string]string{"name": "Aleph", "id": a.expect(r, nil).RPID},
		"user":                   map[string]string{"id": au.UserHandle, "name": "owner", "displayName": "Aleph"},
		"pubKeyCredParams":       []map[string]any{{"type": "public-key", "alg": -7}},
		"authenticatorSelection": map[string]string{"residentKey": "required", "userVerification": "required"},
		"attestation":            "none",
		"excludeCredentials":     exclude,
		"timeout":                int(ceremonyTTL.Milliseconds()),
	}})
}

func (a *authn) passkeyAddFinish(w http.ResponseWriter, r *http.Request) {
	var in credentialIn
	if !readJSON(w, r, &in) {
		return
	}
	challenge, ok := a.takeCeremony(in.Ceremony)
	raw, ok2 := decode(in.ClientDataJSON, in.AttestationObject)
	if !ok || !ok2 {
		writeErr(w, http.StatusBadRequest, "bad_passkey", "这次添加已经过期，请再试一次。")
		return
	}
	cred, err := a.expect(r, challenge).VerifyRegistration(raw[0], raw[1])
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_passkey", "添加不了这个 Passkey："+err.Error())
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 64 {
		name = "Passkey"
	}
	id := auth.B64.EncodeToString(cred.ID)
	err = a.o.Store.Update(func(st *store.State) {
		if slices.ContainsFunc(st.Auth.Passkeys, func(p store.Passkey) bool { return p.ID == id }) {
			return
		}
		st.Auth.Passkeys = append(st.Auth.Passkeys, store.Passkey{
			ID: id, PublicKey: auth.B64.EncodeToString(cred.PublicKey), Name: name, SignCount: cred.SignCount, CreatedAt: time.Now().Unix(),
		})
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	a.me(w, r)
}

func (a *authn) passkeyDelete(w http.ResponseWriter, r *http.Request) {
	// 删除与签名核对串行，避免在核对通过到记下结果之间撤销密钥。
	a.check.Lock()
	defer a.check.Unlock()
	id := r.PathValue("id")
	err := a.o.Store.Update(func(st *store.State) {
		st.Auth.Passkeys = slices.DeleteFunc(st.Auth.Passkeys, func(p store.Passkey) bool { return p.ID == id })
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	a.me(w, r)
}
