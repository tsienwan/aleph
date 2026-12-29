package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/auth"
	"github.com/tsienwan/aleph/internal/store"
)

const testToken = "lbx_test_only_token"

// lastImage 记下假 Lumibox 最近一次被请求的图片地址。
var lastImage atomic.Value

// fakeLumibox 是测试用的假 Lumibox：只认 testToken，有一个漫画库和一个片库。
func fakeLumibox(t *testing.T) *httptest.Server {
	t.Helper()
	png := []byte("\x89PNG\r\n\x1a\nfake")
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/token", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"user":{"id":1,"name":"tester","role":"user"},"paths":["/"],"read_only":true}`))
	})
	mux.HandleFunc("/api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
		lists := map[string]string{
			"/漫画/星港":    `[{"name":"第1话","is_dir":true}]`,
			"/视频/深海纪录":  `[{"name":"第1集.mp4"}]`,
			"/文档":       `[{"name":"海报.jpg"}]`,
			"/":         `[{"name":"漫画","is_dir":true},{"name":"视频","is_dir":true},{"name":"说明.txt","size":3}]`,
			"/漫画":       `[{"name":"星港漫游","is_dir":true,"mtime":"1970-01-01T00:00:05Z"},{"name":"单行本.cbz","size":2048,"mtime":"1970-01-01T00:00:06Z"},{"name":".隐藏","is_dir":true}]`,
			"/漫画/星港漫游":  `[{"name":"002.jpg","size":10,"mtime":"1970-01-01T00:00:01Z"},{"name":"cover.png","size":20,"mtime":"1970-01-01T00:00:02Z"},{"name":"tvshow.nfo","size":60,"mtime":"1970-01-01T00:00:02Z"}]`,
			"/视频":       `[{"name":"电影.mkv","size":1048576,"mtime":"1970-01-01T00:00:07Z"},{"name":"电影.jpg","size":30,"mtime":"1970-01-01T00:00:08Z"},{"name":"无封面.mp4","size":5,"mtime":"1970-01-01T00:00:09Z"},{"name":"笔记.docx","size":1},{"name":"电影.chs.ass","size":4},{"name":"电影.SRT","size":4},{"name":"电影2.srt","size":4},{"name":"无封面.en.vtt","size":4},{"name":"电影.srt.bak","size":4}]`,
			"/secret":   `[{"name":"cover.jpg","size":1,"mtime":"1970-01-01T00:00:01Z"}]`,
			"/漫画二":      `[{"name":"另一个盘的漫画","is_dir":true,"mtime":"1970-01-01T00:00:03Z"}]`,
			"/漫画/../视频": `[]`,
		}
		body, ok := lists[r.URL.Query().Get("path")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":{"code":"not_found","message":"目录不存在"}}`))
			return
		}
		w.Write([]byte(`{"path":"","items":` + body + `}`))
	})
	mux.HandleFunc("/api/v1/fs/archive", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"entries":[{"path":"p/02.jpg"},{"path":"p/01.jpg"},{"path":"info.xml"}]}`))
	})
	image := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		lastImage.Store(r.URL.RequestURI())
		w.Write(png)
	}
	mux.HandleFunc("/t/", image)
	mux.HandleFunc("/ad/", image)
	mux.HandleFunc("PUT /api/v1/fs/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") == "已存在.txt" {
			w.WriteHeader(http.StatusConflict)
			w.Write([]byte(`{"error":{"code":"exists","message":"已存在"}}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		lastImage.Store(r.URL.Query().Get("dir") + "|" + r.URL.Query().Get("name") + "|" + string(b))
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("POST /api/v1/fs/mkdir", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		lastImage.Store(string(b))
		w.Write([]byte(`{}`))
	})
	for _, op := range []string{"rename", "remove"} {
		mux.HandleFunc("POST /api/v1/fs/"+op, func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			lastImage.Store(op + string(b))
			if strings.Contains(string(b), "删不掉") {
				w.Write([]byte(`{"failed":[{"path":"/删不掉","error":"网盘拒绝了"}]}`))
				return
			}
			w.Write([]byte(`{"failed":[]}`))
		})
	}
	mux.HandleFunc("GET /api/v1/fs/search", func(w http.ResponseWriter, r *http.Request) {
		lastImage.Store(r.URL.Query().Get("q") + "|" + r.URL.Query().Get("scope"))
		w.Write([]byte(`{"indexed":4,"hits":[
			{"path":"/视频/大雄兔.mkv","name":"大雄兔.mkv","size":9,"mtime":1},
			{"path":"/视频/深海纪录","name":"深海纪录","is_dir":true,"mtime":1},
			{"path":"/视频/深海纪录/第1集.mp4","name":"第1集.mp4","size":9,"mtime":1},
			{"path":"/文档/海报.jpg","name":"海报.jpg","size":3,"mtime":2}]}`))
	})
	mux.HandleFunc("POST /api/v1/fs/offline", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		lastImage.Store(string(b))
		w.Write([]byte(`{"tasks":[7]}`))
	})
	mux.HandleFunc("GET /api/v1/tasks", func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().Unix()
		fmt.Fprintf(w, `[{"id":5,"kind":"copy","state":"failed","title":"复制","finished_at":%d},`+
			`{"id":6,"kind":"offline","state":"failed","title":"离线下载 https://example.com/old.iso","error":"太久以前","finished_at":%d},`+
			`{"id":7,"kind":"offline","state":"running","title":"离线下载 https://example.com/a.iso","done_bytes":5,"total_bytes":10},`+
			`{"id":8,"kind":"offline","state":"failed","title":"离线下载 https://example.com/b.iso","error":"连接超时","finished_at":%d}]`, now, now-3*86400, now-60)
	})
	mux.HandleFunc("GET /api/v1/tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":` + r.PathValue("id") + `,"kind":"offline","state":"running"}`))
	})
	mux.HandleFunc("POST /api/v1/tasks/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		lastImage.Store("cancel " + r.PathValue("id"))
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/d/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".nfo") {
			w.Write([]byte(`<tvshow><title>x</title><plot>星港 &amp; 漫游的故事</plot></tvshow>`))
			return
		}
		lastImage.Store(r.URL.RequestURI())
		if rng := r.Header.Get("Range"); rng != "" {
			w.Header().Set("Content-Range", "bytes 2-5/1048576")
			w.WriteHeader(http.StatusPartialContent)
			w.Write([]byte("PART"))
			return
		}
		w.Write([]byte("WHOLE"))
	})
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":{"code":"unauthorized","message":"令牌无效"}}`))
			return
		}
		mux.ServeHTTP(w, r)
	}))
}

const testPassword = "test-only-password"

type harness struct {
	t        *testing.T
	h        http.Handler
	au       *authn
	su       *sunny
	st       *store.Store
	chats    *store.Chats
	dir      string
	cookie   *http.Cookie // 登录后的会话
	setupOTP string       // 保留首次设置真正提交的动态码，避免跨时间步时把新码当作重放。
}

// newBare 返回还没有做首次设置的服务。
func newBare(t *testing.T) *harness {
	t.Helper()
	// 默认不自动起标题：假的 Agent 只该收到测试发的消息（TestCodexChat 自己打开）
	noTitles.Store(true)
	dir := t.TempDir()
	st, err := store.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	chats, err := store.OpenChats(dir)
	if err != nil {
		t.Fatal(err)
	}
	infos, err := store.OpenInfos(dir)
	if err != nil {
		t.Fatal(err)
	}
	au, su, h := build(Options{Version: "test", Store: st, Chats: chats, Infos: infos})
	return &harness{t: t, h: h, au: au, su: su, st: st, chats: chats, dir: dir}
}

// newHarness 返回做完首次设置、已经登录的服务。
func newHarness(t *testing.T) *harness {
	t.Helper()
	h := newBare(t)
	login(h)
	return h
}

// 普通业务测试只需要已登录的服务。相同测试密码的哈希在进程内算一次，
// 每个服务仍单独生成动态码密钥，通过真实的设置完成接口创建会话。
// 登录流程和需要独立密码哈希的测试使用 setupWithPassword。
var testPasswordHash = sync.OnceValue(func() string { return auth.HashPassword(testPassword) })

func login(h *harness) {
	h.t.Helper()
	p := &pendingSetup{password: testPasswordHash(), secret: auth.NewTOTPSecret(), expires: time.Now().Add(15 * time.Minute)}
	h.au.mu.Lock()
	if h.au.setupCode == "" || h.au.pending != nil {
		h.au.mu.Unlock()
		h.t.Fatal("测试服务已经开始或完成首次设置")
	}
	h.au.pending = p
	h.au.mu.Unlock()
	finishSetup(h, p.secret)
}

func setupWithPassword(h *harness, password string) {
	h.t.Helper()
	body, err := json.Marshal(map[string]string{"code": h.au.setupCode, "password": password})
	if err != nil {
		h.t.Fatal(err)
	}
	begin := h.do("POST", "/api/v1/auth/setup/begin", string(body))
	var out struct{ Secret string }
	if begin.Code != http.StatusOK || json.Unmarshal(begin.Body.Bytes(), &out) != nil || out.Secret == "" {
		h.t.Fatalf("首次设置没有返回动态码密钥，状态码 %d", begin.Code)
	}
	finishSetup(h, out.Secret)
}

func finishSetup(h *harness, secret string) {
	h.t.Helper()
	h.setupOTP = auth.TOTPCode(secret, auth.TOTPStep(time.Now()))
	rec := h.do("POST", "/api/v1/auth/setup/finish", `{"code":"`+h.setupOTP+`"}`)
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 1 {
		h.t.Fatalf("首次设置失败：%d %s", rec.Code, rec.Body)
	}
	h.cookie = rec.Result().Cookies()[0]
}

// do 像 Aleph 自己的页面那样发请求；登录之后带上会话。
func (h *harness) do(method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://127.0.0.1:8660"+target, strings.NewReader(body))
	req.Header.Set("Origin", "http://127.0.0.1:8660")
	if h.cookie != nil {
		req.AddCookie(h.cookie)
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

func TestHarnessSessionsIsolated(t *testing.T) {
	a, b := newHarness(t), newHarness(t)
	x, y := a.st.Get().Auth, b.st.Get().Auth
	if x.TOTPSecret == y.TOTPSecret || x.UserHandle == y.UserHandle || a.cookie.Value == b.cookie.Value {
		t.Fatal("不同测试服务不应共享动态码密钥、用户标识或会话")
	}
	if b.as(a.cookie, "GET", "/api/v1/settings").Code != http.StatusUnauthorized {
		t.Fatal("一个测试服务的会话不能用于另一个服务")
	}
	if b.do("GET", "/api/v1/settings", "").Code != http.StatusOK {
		t.Fatal("测试服务应能识别自己的会话")
	}
}

func TestLogin(t *testing.T) {
	h := newBare(t)
	if got := h.do("GET", "/api/v1/boot", "").Body.String(); !strings.Contains(got, `"needs_setup":true`) || strings.Contains(got, "version") {
		t.Fatalf("没设置时的启动信息不对：%s", got)
	}
	if rec := h.do("GET", "/api/v1/settings", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("没登录应该读不到设置，得到 %d", rec.Code)
	}
	if rec := h.do("GET", "/api/v1/cover?kind=video&name=x", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("没登录应该取不到封面，得到 %d", rec.Code)
	}
	if rec := h.do("POST", "/api/v1/auth/setup/begin", `{"code":"wrong","password":"`+testPassword+`"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("设置码不对应该被拒绝，得到 %d", rec.Code)
	}
	if rec := h.do("POST", "/api/v1/auth/setup/begin", `{"code":"`+h.au.setupCode+`","password":"short"}`); !strings.Contains(rec.Body.String(), "weak_password") {
		t.Fatalf("太短的密码应该被拒绝：%s", rec.Body)
	}

	setupWithPassword(h, testPassword)
	if strings.Contains(h.cookie.String(), "Secure") || !h.cookie.HttpOnly || h.cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("会话 Cookie 的属性不对：%s", h.cookie)
	}
	if got := h.do("GET", "/api/v1/boot", "").Body.String(); !strings.Contains(got, `"authed":true`) {
		t.Fatalf("登录后的启动信息不对：%s", got)
	}
	// 设置做完之后不能再设置一次。
	if rec := h.do("POST", "/api/v1/auth/setup/begin", `{"code":"x","password":"`+testPassword+`"}`); rec.Code != http.StatusConflict {
		t.Fatalf("重复设置应该被拒绝，得到 %d", rec.Code)
	}
	// 设置文件里没有明文的密码和动态码密钥，也没有会话令牌本身。
	secret := h.st.Get().Auth.TOTPSecret
	saved, _ := os.ReadFile(filepath.Join(h.dir, "config.json"))
	for _, s := range []string{testPassword, secret, h.cookie.Value} {
		if strings.Contains(string(saved), s) {
			t.Fatalf("设置文件里有不该明文保存的东西")
		}
	}

	session := h.cookie
	h.cookie = nil
	login := func(password, code string) int {
		return h.do("POST", "/api/v1/auth/login", `{"password":"`+password+`","code":"`+code+`"}`).Code
	}
	now := auth.TOTPStep(time.Now())
	// 首次设置用过的码不能再用。
	if got := login(testPassword, h.setupOTP); got != http.StatusForbidden {
		t.Fatalf("用过的动态码应该被拒绝，得到 %d", got)
	}
	if got := login("wrong-password", auth.TOTPCode(secret, now+1)); got != http.StatusForbidden {
		t.Fatalf("错的密码应该被拒绝，得到 %d", got)
	}
	if got := login(testPassword, auth.TOTPCode(secret, now+1)); got != http.StatusOK {
		t.Fatalf("对的密码和动态码应该能登录，得到 %d", got)
	}

	// 退出之后原来的会话作废。
	h.cookie = session
	h.do("POST", "/api/v1/auth/logout", "")
	if rec := h.do("GET", "/api/v1/settings", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("退出后会话应该作废，得到 %d", rec.Code)
	}

	// 连续失败之后暂时锁住，对的密码也进不去。
	h.cookie = nil
	for range 5 {
		login("wrong-password", "000000")
	}
	if got := login(testPassword, auth.TOTPCode(secret, now+1)); got != http.StatusTooManyRequests {
		t.Fatalf("失败太多次之后应该锁住，得到 %d", got)
	}
}

// TestLoginConcurrent 同时发很多次错的登录：锁定要按顺序生效，不能让并发的请求一起绕过“失败 5 次就锁住”。
func TestLoginConcurrent(t *testing.T) {
	h := newHarness(t)
	h.cookie = nil
	const n = 20
	codes := make(chan int, n)
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			codes <- h.do("POST", "/api/v1/auth/login", `{"password":"wrong-password","code":"000000"}`).Code
		})
	}
	wg.Wait()
	close(codes)
	tried := 0
	for c := range codes {
		if c == http.StatusForbidden {
			tried++
		}
	}
	if tried != 5 {
		t.Fatalf("锁定之前应该只核对 5 次密码，实际核对了 %d 次", tried)
	}
}

// TestLockoutScope：外人在登录页上乱试只锁住密码登录，已经登录的所有者照样能输动态码，Passkey 登录也不受影响。
func TestLockoutScope(t *testing.T) {
	h := newHarness(t)
	own := h.cookie
	h.cookie = nil
	for range 6 {
		h.do("POST", "/api/v1/auth/login", `{"password":"wrong-password","code":"000000"}`)
	}
	if rec := h.do("POST", "/api/v1/auth/login", `{"password":"wrong-password","code":"000000"}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("密码登录应该锁住了：%d", rec.Code)
	}
	if rec := h.do("POST", "/api/v1/auth/passkey/finish", `{"ceremony":"x"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("Passkey 登录不该被锁：%d", rec.Code)
	}
	h.cookie = own
	for i := range 6 {
		want := http.StatusForbidden
		if i == 5 {
			want = http.StatusTooManyRequests
		}
		if rec := h.do("POST", "/api/v1/auth/verify", `{"code":"abc"}`); rec.Code != want {
			t.Fatalf("第 %d 次输错动态码得到 %d，应该是 %d", i+1, rec.Code, want)
		}
	}
}

// TestStepUp 检查敏感操作要当场输过动态码：偷到会话的人加不了 Passkey，也改不了服务的地址和令牌。
func TestStepUp(t *testing.T) {
	h := newHarness(t)
	secret := h.st.Get().Auth.TOTPSecret
	// 刚登录时算当场验证过，过了有效期就不算了。
	if rec := h.do("PUT", "/api/v1/settings/meta", `{"tmdb_key":""}`); rec.Code != http.StatusOK {
		t.Fatalf("刚登录时应该能改设置，得到 %d %s", rec.Code, rec.Body)
	}
	expire := func() {
		h.au.mu.Lock()
		clear(h.au.stepUp)
		h.au.mu.Unlock()
	}
	expire()
	sensitive := []struct{ method, path, body string }{
		{"POST", "/api/v1/auth/passkeys/begin", `{}`},
		{"DELETE", "/api/v1/auth/passkeys/x", ""},
		{"PUT", "/api/v1/settings/meta", `{"tmdb_key":""}`},
		{"PUT", "/api/v1/settings/books", `{}`},
		{"DELETE", "/api/v1/settings/books", `{}`},
		{"PUT", "/api/v1/settings/lumibox", `{"url":"https://files.example.com","token":"x"}`},
		{"DELETE", "/api/v1/settings/lumibox", ""},
		{"PUT", "/api/v1/settings/hostower", `{"url":"https://hosts.example.com","token":"x"}`},
		{"DELETE", "/api/v1/settings/hostower", ""},
		{"PUT", "/api/v1/settings/hermes", `{"url":"https://agent.example.com","key":"x"}`},
		{"DELETE", "/api/v1/settings/hermes", ""},
		{"PUT", "/api/v1/settings/openclaw", `{"url":"https://agent.example.com","key":"x"}`},
		{"DELETE", "/api/v1/settings/openclaw", ""},
	}
	for _, c := range sensitive {
		if rec := h.do(c.method, c.path, c.body); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "need_verify") {
			t.Errorf("%s %s 没输动态码应该被拒绝，得到 %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	// 只读的和普通的写操作不受影响。
	if rec := h.do("GET", "/api/v1/settings", ""); rec.Code != http.StatusOK {
		t.Fatalf("读设置不该要动态码，得到 %d", rec.Code)
	}
	if rec := h.do("PUT", "/api/v1/favorites", `{"kind":"video","dir":"/","name":"a.mp4","on":true}`); rec.Code == http.StatusForbidden {
		t.Fatalf("收藏不该要动态码：%s", rec.Body)
	}

	verify := func(code string) int {
		return h.do("POST", "/api/v1/auth/verify", `{"code":"`+code+`"}`).Code
	}
	now := auth.TOTPStep(time.Now())
	if got := verify("000000"); got != http.StatusForbidden {
		t.Fatalf("错的动态码应该被拒绝，得到 %d", got)
	}
	// 首次设置用过的码不能再拿来验证。
	if got := verify(h.setupOTP); got != http.StatusForbidden {
		t.Fatalf("用过的动态码应该被拒绝，得到 %d", got)
	}
	if got := verify(auth.TOTPCode(secret, now+1)); got != http.StatusOK {
		t.Fatalf("对的动态码应该通过，得到 %d", got)
	}
	if rec := h.do("PUT", "/api/v1/settings/meta", `{"tmdb_key":""}`); rec.Code != http.StatusOK {
		t.Fatalf("验证之后应该能改设置，得到 %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", "/api/v1/auth/passkeys/begin", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("验证之后应该能开始添加 Passkey，得到 %d %s", rec.Code, rec.Body)
	}

	// 退出时这个会话的验证记录一起清掉。
	h.do("POST", "/api/v1/auth/logout", "")
	if rec := h.do("PUT", "/api/v1/settings/meta", `{"tmdb_key":""}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("退出后的会话应该不能用，得到 %d", rec.Code)
	}
	h.au.mu.Lock()
	left := len(h.au.stepUp)
	h.au.mu.Unlock()
	if left != 0 {
		t.Fatalf("退出后应该清掉验证记录，还剩 %d 条", left)
	}

	// 没登录时验证接口本身也进不去。
	h.cookie = nil
	if got := verify(auth.TOTPCode(secret, now+2)); got != http.StatusUnauthorized {
		t.Fatalf("没登录时不该能验证，得到 %d", got)
	}
}

func (h *harness) connect(base string) {
	h.t.Helper()
	rec := h.do("PUT", "/api/v1/settings/lumibox", `{"url":"`+base+`","token":"`+testToken+`"}`)
	if rec.Code != http.StatusOK {
		h.t.Fatalf("连接失败：%d %s", rec.Code, rec.Body)
	}
	rec = h.do("PUT", "/api/v1/settings/libraries", `{"video":["/视频"],"comic":["/漫画","/漫画二"],"novel":[]}`)
	if rec.Code != http.StatusOK {
		h.t.Fatalf("设置库目录失败：%d %s", rec.Code, rec.Body)
	}
}

func TestTokenNeverLeaves(t *testing.T) {
	lbx := fakeLumibox(t)
	defer lbx.Close()
	h := newHarness(t)
	rec := h.do("PUT", "/api/v1/settings/lumibox", `{"url":"`+lbx.URL+`/","token":"`+testToken+`"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), testToken) {
		t.Fatalf("连接的响应不对：%d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"user":"tester"`) {
		t.Fatalf("没有带回令牌的主人：%s", rec.Body)
	}
	if got := h.do("GET", "/api/v1/settings", "").Body.String(); strings.Contains(got, testToken) {
		t.Fatalf("设置接口露出了令牌：%s", got)
	}
	saved, err := os.ReadFile(filepath.Join(h.dir, "config.json"))
	if err != nil || strings.Contains(string(saved), testToken) {
		t.Fatalf("设置文件里有明文令牌（或读不到）：%v %s", err, saved)
	}
	// 重新打开能解出来，说明保存的是可用的密文。
	st, err := store.Open(h.dir, "")
	if err != nil || st.Lumibox().Token != testToken {
		t.Fatalf("重新打开后令牌不对：%v", err)
	}
}

func TestConnectRejects(t *testing.T) {
	lbx := fakeLumibox(t)
	defer lbx.Close()
	other := fakeLumibox(t)
	defer other.Close()
	h := newHarness(t)
	cases := []struct{ name, body, code string }{
		{"明文地址", `{"url":"http://files.example.com","token":"x"}`, "bad_url"},
		{"带账号的地址", `{"url":"https://a:b@files.example.com","token":"x"}`, "bad_url"},
		{"错的令牌", `{"url":"` + lbx.URL + `","token":"wrong"}`, "lumibox_unauthorized"},
	}
	for _, c := range cases {
		if rec := h.do("PUT", "/api/v1/settings/lumibox", c.body); !strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("%s：期望 %s，得到 %d %s", c.name, c.code, rec.Code, rec.Body)
		}
	}
	h.connect(lbx.URL)
	// 换地址但不填令牌：不能把已保存的令牌发到新地址去。
	rec := h.do("PUT", "/api/v1/settings/lumibox", `{"url":"`+other.URL+`","token":""}`)
	if !strings.Contains(rec.Body.String(), "token_required") {
		t.Fatalf("换地址时没有要求重填令牌：%d %s", rec.Code, rec.Body)
	}
	// 同一个地址不填令牌：沿用已保存的，库目录也保留。
	rec = h.do("PUT", "/api/v1/settings/lumibox", `{"url":"`+lbx.URL+`","token":""}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"comic":["/漫画","/漫画二"]`) {
		t.Fatalf("沿用令牌失败：%d %s", rec.Code, rec.Body)
	}
}

func TestGuard(t *testing.T) {
	h := newHarness(t)
	send := func(host, origin string) int {
		req := httptest.NewRequest("POST", "http://"+host+"/api/v1/auth/logout", nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := send("127.0.0.1:8660", ""); got != http.StatusForbidden {
		t.Errorf("没有 Origin 的写请求应该被拒绝，得到 %d", got)
	}
	if got := send("127.0.0.1:8660", "https://evil.example.com"); got != http.StatusForbidden {
		t.Errorf("别的网站发来的写请求应该被拒绝，得到 %d", got)
	}
	if got := send("evil.example.com", "http://evil.example.com"); got != http.StatusForbidden {
		t.Errorf("用别的主机名访问应该被拒绝，得到 %d", got)
	}
	if got := send("localhost:8660", "http://localhost:8660"); got != http.StatusOK {
		t.Errorf("同源的写请求应该通过，得到 %d", got)
	}
	if got := send("localhost:8660", "ftp://localhost:8660"); got != http.StatusForbidden {
		t.Errorf("协议不是 http、https 的写请求应该被拒绝，得到 %d", got)
	}
	req := httptest.NewRequest("GET", "http://evil.example.com/api/v1/settings", nil)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("用别的主机名读接口应该被拒绝，得到 %d", rec.Code)
	}
}

// TestSecurityHeaders 检查安全响应头：HSTS 只在经由 https 公开地址访问时才有，本机的 http 上不能有。
func TestSecurityHeaders(t *testing.T) {
	h := newBare(t)
	rec := h.do("GET", "/api/v1/boot", "")
	for _, k := range []string{"Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy", "Permissions-Policy"} {
		if rec.Header().Get(k) == "" {
			t.Errorf("缺少响应头 %s", k)
		}
	}
	if rec.Header().Get("Strict-Transport-Security") != "" || rec.Header().Get("Cross-Origin-Opener-Policy") != "" {
		t.Errorf("本机 http 上不该有 HSTS，也不该有 COOP：%v", rec.Header())
	}

	public, _ := url.Parse("https://aleph.example.com")
	st, _ := store.Open(t.TempDir(), "")
	hh := New(Options{Version: "test", Store: st, PublicURL: public})
	for host, want := range map[string]bool{"aleph.example.com": true, "127.0.0.1:8660": false} {
		req := httptest.NewRequest("GET", "http://"+host+"/healthz", nil)
		rec := httptest.NewRecorder()
		hh.ServeHTTP(rec, req)
		if got := rec.Header().Get("Strict-Transport-Security") != ""; got != want {
			t.Errorf("用 %s 访问时 HSTS 应该是 %v，得到 %v", host, want, got)
		}
	}
	// 公开地址是 https：http 页面发来的写请求不认
	for origin, bad := range map[string]bool{"http://aleph.example.com": true, "https://aleph.example.com": false} {
		req := httptest.NewRequest("POST", "http://aleph.example.com/api/v1/auth/logout", nil)
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		hh.ServeHTTP(rec, req)
		if got := rec.Code == http.StatusForbidden; got != bad {
			t.Errorf("来源 %s 的写请求被拒绝应该是 %v，得到 %d", origin, bad, rec.Code)
		}
	}
}

func TestPlay(t *testing.T) {
	lbx := fakeLumibox(t)
	defer lbx.Close()
	h := newHarness(t)
	h.connect(lbx.URL)

	// 视频：带着 Range 转发，状态和范围原样带回来。
	req := httptest.NewRequest("GET", "http://127.0.0.1:8660/api/v1/stream?kind=video&name=电影.mkv", nil)
	req.Header.Set("Range", "bytes=2-5")
	req.AddCookie(h.cookie)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "PART" || rec.Header().Get("Content-Range") == "" || rec.Header().Get("Content-Type") != "video/x-matroska" {
		t.Fatalf("视频转发不对：%d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	if strings.Contains(rec.Body.String()+rec.Header().Get("Content-Type"), testToken) {
		t.Fatal("令牌漏出来了")
	}

	// 漫画：文件夹里的图片和压缩包里的图片都按自然顺序排成页。
	if got := h.do("GET", "/api/v1/item?kind=comic&name=星港漫游", "").Body.String(); !strings.Contains(got, `"parts":[{"id":"","title":"星港漫游"}]`) {
		t.Fatalf("漫画的内容不对：%s", got)
	}
	// 简介取文件夹里 .nfo 的 <plot>，实体要还原。
	if got := h.do("GET", "/api/v1/item?kind=comic&name=星港漫游", "").Body.String(); !strings.Contains(got, `"description":"星港 \u0026 漫游的故事"`) {
		t.Fatalf("简介不对：%s", got)
	}
	if got := h.do("GET", "/api/v1/pages?kind=comic&name=星港漫游", "").Body.String(); !strings.Contains(got, `"count":2`) {
		t.Fatalf("页数不对：%s", got)
	}
	pages := map[string]string{
		"/api/v1/page?kind=comic&name=星港漫游&n=0":    "/d/%E6%BC%AB%E7%94%BB/%E6%98%9F%E6%B8%AF%E6%BC%AB%E6%B8%B8/002.jpg",
		"/api/v1/page?kind=comic&name=单行本.cbz&n=1": "/ad/%E6%BC%AB%E7%94%BB/%E5%8D%95%E8%A1%8C%E6%9C%AC.cbz?inner=p%2F02.jpg",
	}
	for target, want := range pages {
		rec := h.do("GET", target, "")
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" {
			t.Errorf("%s：%d %s", target, rec.Code, rec.Body)
		} else if got := lastImage.Load(); got != want {
			t.Errorf("%s：取的是 %v，应该是 %s", target, got, want)
		}
	}
	// 读不到库以外的东西，也读不到清单以外的页。
	for _, target := range []string{
		"/api/v1/item?kind=comic&name=../secret",
		"/api/v1/pages?kind=comic&name=星港漫游&part=../../secret",
		"/api/v1/page?kind=comic&name=星港漫游&n=2",
		"/api/v1/page?kind=comic&name=星港漫游&n=-1",
		"/api/v1/stream?kind=video&name=电影.mkv&part=..",
		"/api/v1/stream?kind=video&name=笔记.docx",
		"/api/v1/stream?kind=comic&name=单行本.cbz",
		"/api/v1/text?kind=video&name=电影.mkv",
	} {
		if rec := h.do("GET", target, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s 应该是 404，得到 %d", target, rec.Code)
		}
	}

	// 进度：记下来之后出现在“继续看”里，看完了就不再出现。
	if rec := h.do("PUT", "/api/v1/progress", `{"kind":"video","name":"电影.mkv","part":"","pos":30,"total":120}`); rec.Code != http.StatusOK {
		t.Fatalf("保存进度失败：%d %s", rec.Code, rec.Body)
	}
	if got := h.do("GET", "/api/v1/media?kind=video", "").Body.String(); !strings.Contains(got, `"continue":[{"id":"电影.mkv"`) || !strings.Contains(got, `"progress":0.25`) {
		t.Fatalf("继续看不对：%s", got)
	}
	if got := h.do("GET", "/api/v1/home", "").Body.String(); !strings.Contains(got, `"title":"电影"`) {
		t.Fatalf("首页的继续看不对：%s", got)
	}
	h.do("PUT", "/api/v1/progress", `{"kind":"video","name":"电影.mkv","part":"","pos":119,"total":120}`)
	if got := h.do("GET", "/api/v1/media?kind=video", "").Body.String(); !strings.Contains(got, `"continue":[]`) {
		t.Fatalf("看完之后不该还在继续看里：%s", got)
	}
	if rec := h.do("PUT", "/api/v1/progress", `{"kind":"video","name":"../x","part":"","pos":1,"total":2}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("名字不对的进度应该被拒绝，得到 %d", rec.Code)
	}
}

func TestFiles(t *testing.T) {
	lbx := fakeLumibox(t)
	defer lbx.Close()
	h := newHarness(t)
	if got := h.do("GET", "/api/v1/files", "").Body.String(); !strings.Contains(got, `"state":"disconnected"`) {
		t.Fatalf("没连接时的状态不对：%s", got)
	}
	h.connect(lbx.URL)

	// 文件夹排在前面；图片带缩略图；假 Lumibox 的令牌是只读的，所以不能写。
	got := h.do("GET", "/api/v1/files?path=/视频", "").Body.String()
	if !strings.Contains(got, `"path":"/视频"`) || !strings.Contains(got, `"write":false`) || !strings.Contains(got, `"thumb":"/api/v1/files/thumb?path=`) {
		t.Fatalf("目录列表不对：%s", got)
	}
	if rec := h.do("GET", "/api/v1/files?path=视频", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("不是绝对路径应该被拒绝，得到 %d", rec.Code)
	}
	if rec := h.do("GET", "/api/v1/files?path=/不存在", ""); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "lumibox_not_found") {
		t.Fatalf("不存在的目录：%d %s", rec.Code, rec.Body)
	}

	// 下载：一律作为附件，类型固定，不让浏览器在 Aleph 的页面里打开。
	rec := h.do("GET", "/api/v1/files/download?path=/视频/电影.mkv", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "WHOLE" || rec.Header().Get("Content-Type") != "application/octet-stream" ||
		!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment; filename*=UTF-8''%E7%94%B5%E5%BD%B1.mkv") {
		t.Fatalf("下载不对：%d %v", rec.Code, rec.Header())
	}

	// 预览：类型由 Aleph 按扩展名定，带 sandbox；不认识的类型不给预览。
	rec = h.do("GET", "/api/v1/files/raw?path=/视频/说明.txt", "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" || !strings.HasPrefix(rec.Header().Get("Content-Security-Policy"), "sandbox") || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("文本预览不对：%d %v", rec.Code, rec.Header())
	}
	for _, p := range []string{"/视频/页面.html", "/视频/图.svg", "/视频/程序.exe"} {
		if rec := h.do("GET", "/api/v1/files/raw?path="+url.QueryEscape(p), ""); rec.Code != http.StatusUnsupportedMediaType {
			t.Errorf("%s 不该能预览，得到 %d", p, rec.Code)
		}
	}

	// 上传：内容原样转给 Lumibox；同名时说清楚；名字里不能带路径。
	rec = h.do("PUT", "/api/v1/files/upload?dir=/视频&name=新文件.txt", "hello")
	if rec.Code != http.StatusOK || lastImage.Load() != "/视频|新文件.txt|hello" {
		t.Fatalf("上传不对：%d %s %v", rec.Code, rec.Body, lastImage.Load())
	}
	if rec := h.do("PUT", "/api/v1/files/upload?dir=/视频&name=已存在.txt", "x"); !strings.Contains(rec.Body.String(), "lumibox_conflict") {
		t.Fatalf("同名文件：%d %s", rec.Code, rec.Body)
	}
	for _, name := range []string{"", "..", "a/b", `a\b`} {
		if rec := h.do("PUT", "/api/v1/files/upload?dir=/视频&name="+url.QueryEscape(name), "x"); rec.Code != http.StatusBadRequest {
			t.Errorf("名字 %q 应该被拒绝，得到 %d", name, rec.Code)
		}
	}
	if rec := h.do("POST", "/api/v1/files/mkdir", `{"path":"/视频","name":"新文件夹"}`); rec.Code != http.StatusOK || lastImage.Load() != `{"name":"新文件夹","path":"/视频"}` {
		t.Fatalf("新建文件夹不对：%d %v", rec.Code, lastImage.Load())
	}
}

// 不能写要分清是令牌只读还是只有这个目录不能写；令牌在 Lumibox 里改了权限或目录，不用重新连接。
func TestFilesTokenChanged(t *testing.T) {
	var token, write atomic.Value
	token.Store(`{"user":{"id":1,"name":"tester"},"paths":["/"],"read_only":true}`)
	write.Store(false)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/token", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, token.Load().(string)) })
	mux.HandleFunc("/api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
		if p := r.URL.Query().Get("path"); p == "/" && strings.Contains(token.Load().(string), "视频") {
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"error":{"code":"forbidden","message":"没有权限"}}`)
			return
		}
		fmt.Fprintf(w, `{"items":[{"name":"一","is_dir":true}],"write":%v}`, write.Load())
	})
	lbx := httptest.NewServer(mux)
	defer lbx.Close()
	h := newHarness(t)
	h.connect(lbx.URL)
	see := func(path string, want ...string) {
		t.Helper()
		got := h.do("GET", "/api/v1/files"+path, "").Body.String()
		for _, s := range want {
			if !strings.Contains(got, s) {
				t.Fatalf("少了 %s：%s", s, got)
			}
		}
	}
	see("", `"write":false`, `"read_only":true`)

	// 令牌放开了写，最外层照样不能写，但不能再说是令牌只读
	token.Store(`{"user":{"id":1,"name":"tester"},"paths":["/"],"read_only":false}`)
	write.Store(true)
	see("?path=/一", `"write":true`, `"read_only":false`)
	write.Store(false)
	see("", `"write":false`, `"read_only":false`)

	// 只有这个目录不能写，和令牌后来改成只读，要分得清
	see("?path=/一", `"write":false`, `"read_only":false`)
	token.Store(`{"user":{"id":1,"name":"tester"},"paths":["/"],"read_only":true}`)
	see("?path=/一", `"write":false`, `"read_only":true`)

	// 令牌改成只能进一个目录：从新的目录开始
	token.Store(`{"user":{"id":1,"name":"tester"},"paths":["/视频"],"read_only":false}`)
	see("", `"path":"/视频"`, `"root":"/视频"`)
	if s := h.st.Lumibox().Scopes; len(s) != 1 || s[0] != "/视频" {
		t.Fatalf("新的目录没存下来：%v", s)
	}
}

func TestSearchAndOffline(t *testing.T) {
	lbx := fakeLumibox(t)
	defer lbx.Close()
	h := newHarness(t)
	h.connect(lbx.URL)

	var out struct {
		Indexed bool        `json:"indexed"`
		Items   []searchHit `json:"items"`
	}
	rec := h.do("GET", "/api/v1/search?q="+url.QueryEscape("海"), "")
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || len(out.Items) != 4 || !out.Indexed {
		t.Fatalf("搜索结果不对：%d %s", rec.Code, rec.Body)
	}
	if lastImage.Load() != "海|/" {
		t.Fatalf("搜索要限定在令牌的目录里：%v", lastImage.Load())
	}
	// 库目录下直接放着的才能直接打开；更深一层的只是普通文件；图片带缩略图。
	if p := out.Items[0].Play; p == nil || p.Kind != "video" || p.Dir != "/视频" || p.Name != "大雄兔.mkv" {
		t.Errorf("视频没认出来：%+v", out.Items[0])
	}
	if out.Items[1].Play == nil || out.Items[2].Play != nil {
		t.Errorf("库里的文件夹该能打开，文件夹里的一集不该直接当成一项：%+v %+v", out.Items[1], out.Items[2])
	}
	if out.Items[3].Thumb == "" || out.Items[3].Play != nil {
		t.Errorf("图片：%+v", out.Items[3])
	}
	if rec := h.do("GET", "/api/v1/search?q=", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("空搜索词应该被拒绝，得到 %d", rec.Code)
	}

	// 离线下载：只认 http(s) 和磁力链。
	rec = h.do("POST", "/api/v1/offline", `{"urls":["https://example.com/a.iso"," magnet:?xt=urn:btih:abc "],"dst":"/视频"}`)
	if rec.Code != http.StatusOK || lastImage.Load() != `{"dst":"/视频","urls":["https://example.com/a.iso","magnet:?xt=urn:btih:abc"]}` {
		t.Fatalf("离线下载不对：%d %s %v", rec.Code, rec.Body, lastImage.Load())
	}
	for _, bad := range []string{`{"urls":["file:///etc/passwd"],"dst":"/视频"}`, `{"urls":["javascript:alert(1)"],"dst":"/视频"}`, `{"urls":[],"dst":"/视频"}`, `{"urls":["https://example.com/"],"dst":"视频"}`} {
		if rec := h.do("POST", "/api/v1/offline", bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s 应该被拒绝，得到 %d", bad, rec.Code)
		}
	}
	got := h.do("GET", "/api/v1/offline", "").Body.String()
	if !strings.Contains(got, `"id":7`) || strings.Contains(got, `"id":5`) || !strings.Contains(got, `"title":"https://example.com/a.iso"`) {
		t.Fatalf("任务列表只该有离线下载：%s", got)
	}
	var list struct{ Tasks []taskRow }
	if err := json.Unmarshal([]byte(got), &list); err != nil || len(list.Tasks) != 3 || list.Tasks[1].ID != 7 {
		t.Fatalf("任务列表：%v %s", err, got)
	}
	if rec := h.do("POST", "/api/v1/offline/7/cancel?ref="+list.Tasks[1].Ref, ""); rec.Code != http.StatusOK || lastImage.Load() != "cancel 7" {
		t.Fatalf("取消不对：%d %v", rec.Code, lastImage.Load())
	}
}

func TestNaturalLess(t *testing.T) {
	for _, c := range [][2]string{{"第2话", "第10话"}, {"p/01.jpg", "p/02.jpg"}, {"a9", "a10b"}, {"007", "8"}, {"abc", "abd"}, {"a", "ab"}} {
		if !naturalLess(c[0], c[1]) || naturalLess(c[1], c[0]) {
			t.Errorf("%s 应该排在 %s 前面", c[0], c[1])
		}
	}
}

func TestMediaAndCover(t *testing.T) {
	lbx := fakeLumibox(t)
	defer lbx.Close()
	h := newHarness(t)

	if got := h.do("GET", "/api/v1/media?kind=comic", "").Body.String(); !strings.Contains(got, `"state":"disconnected"`) {
		t.Fatalf("没连接时的状态不对：%s", got)
	}
	h.connect(lbx.URL)
	if got := h.do("GET", "/api/v1/media?kind=novel", "").Body.String(); !strings.Contains(got, `"state":"no_library"`) {
		t.Fatalf("没选目录时的状态不对：%s", got)
	}

	var out struct {
		Items []Item `json:"items"`
	}
	json.Unmarshal(h.do("GET", "/api/v1/media?kind=video", "").Body.Bytes(), &out)
	if len(out.Items) != 2 || out.Items[0].Title != "无封面" || out.Items[0].Cover != "" || out.Items[1].Title != "电影" || out.Items[1].Cover == "" {
		t.Fatalf("片库不对：%+v", out.Items)
	}
	json.Unmarshal(h.do("GET", "/api/v1/media?kind=comic", "").Body.Bytes(), &out)
	if len(out.Items) != 3 || out.Items[1].Dir != "/漫画二" {
		t.Fatalf("漫画库不对（两个目录要合在一起，隐藏的目录不该出现）：%+v", out.Items)
	}

	// 每一项的封面取自哪里：文件夹里的 cover.png、压缩包里排在最前的图、旁边同名的图片。
	covers := map[string]string{
		"/api/v1/cover?kind=comic&name=星港漫游&v=5":    "/t/%E6%BC%AB%E7%94%BB/%E6%98%9F%E6%B8%AF%E6%BC%AB%E6%B8%B8/cover.png?v=20-2",
		"/api/v1/cover?kind=comic&name=单行本.cbz&v=6": "/ad/%E6%BC%AB%E7%94%BB/%E5%8D%95%E8%A1%8C%E6%9C%AC.cbz?inner=p%2F01.jpg",
		"/api/v1/cover?kind=video&name=电影.mkv&v=7":  "/t/%E8%A7%86%E9%A2%91/%E7%94%B5%E5%BD%B1.jpg?v=30-8",
	}
	for target, want := range covers {
		rec := h.do("GET", target, "")
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
			t.Errorf("%s：%d %s", target, rec.Code, rec.Body)
		} else if got := lastImage.Load(); got != want {
			t.Errorf("%s：取的是 %v，应该是 %s", target, got, want)
		}
	}
	// 读不到库以外的东西，也没有封面可取的项。
	for _, target := range []string{
		"/api/v1/cover?kind=comic&name=../secret",
		"/api/v1/cover?kind=comic&dir=/secret&name=cover.jpg",
		"/api/v1/cover?kind=comic&dir=/视频&name=电影.mkv",
		"/api/v1/cover?kind=comic&name=..",
		"/api/v1/cover?kind=comic&name=不存在",
		"/api/v1/cover?kind=video&name=无封面.mp4",
		"/api/v1/cover?kind=novel&name=x",
	} {
		if rec := h.do("GET", target, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s：应该是 404，得到 %d", target, rec.Code)
		}
	}
	if rec := h.do("GET", "/api/v1/lumibox/dirs?path=/", ""); !strings.Contains(rec.Body.String(), `"dirs":["漫画","视频"]`) {
		t.Errorf("子目录不对：%s", rec.Body)
	}
}
