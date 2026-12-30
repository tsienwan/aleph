package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/auth"
	"github.com/tsienwan/aleph/internal/store"
)

// longWrong 是错的密码。比上限还长，后端不用算哈希就知道不对，试很多次也不慢。
var longWrong = strings.Repeat("x", 300)

// nextCode 是所有者现在能用的动态码。前面用掉的那一步不算数了，同一个测试里可以登录好几次。
func nextCode(h *harness) string {
	h.st.Update(func(st *store.State) { st.Auth.TOTPLast = 0 })
	return auth.TOTPCode(h.st.Get().Auth.TOTPSecret, auth.TOTPStep(time.Now()))
}

// TestLockoutPerSource：一个地址乱试只锁住它自己，所有者从别处照样能用密码登录。
func TestLockoutPerSource(t *testing.T) {
	h := newHarness(t)
	for range 7 {
		signIn(h, longWrong, "000000", "192.0.2.66")
	}
	if rec := signIn(h, testPassword, nextCode(h), "192.0.2.66"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("乱试的那个地址应该锁住了，得到 %d", rec.Code)
	}
	if rec := signIn(h, testPassword, nextCode(h), "198.51.100.7"); rec.Code != http.StatusOK {
		t.Fatalf("别的地址乱试，不能把所有者锁在外面：%d %s", rec.Code, rec.Body)
	}
	// 一户人家（一台服务器）拿到的 IPv6 是一整段，换后半截不算换了地方。
	for i := range 5 {
		signIn(h, longWrong, "000000", fmt.Sprintf("2001:db8:0:1::%d", i+1))
	}
	if rec := signIn(h, longWrong, "000000", "2001:db8:0:1:9::9"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("同一段 IPv6 换个地址还是它，应该锁住，得到 %d", rec.Code)
	}
	if rec := signIn(h, longWrong, "000000", "2001:db8:0:2::1"); rec.Code != http.StatusForbidden {
		t.Fatalf("另一段 IPv6 不该跟着锁住，得到 %d", rec.Code)
	}
}

// TestLockoutForgets：过一小时没有再错就从头数，记着的地址也跟着清掉。
func TestLockoutForgets(t *testing.T) {
	h := newHarness(t)
	for range 4 {
		signIn(h, longWrong, "000000", "192.0.2.66")
	}
	h.au.from["192.0.2.66"].last = time.Now().Add(-failForget - time.Minute)
	for i := range 2 { // 接着数的话，这里第二次就锁住了
		if rec := signIn(h, longWrong, "000000", "192.0.2.66"); rec.Code != http.StatusForbidden {
			t.Fatalf("一小时以前输错的不该再算，第 %d 次得到 %d", i+1, rec.Code)
		}
	}
	h.au.from["192.0.2.66"].last = time.Now().Add(-failForget - time.Minute)
	signIn(h, longWrong, "000000", "198.51.100.7")
	if n := len(h.au.from); n != 1 {
		t.Fatalf("过了时间的地址应该清掉，还记着 %d 个", n)
	}
}

// TestLoginBudget：不停换地址试也有上限；以前登录成功过的地址不占这个上限，所有者在家照样进得来。
func TestLoginBudget(t *testing.T) {
	h := newHarness(t)
	if rec := signIn(h, testPassword, nextCode(h), "198.51.100.7"); rec.Code != http.StatusOK {
		t.Fatalf("登录失败：%d %s", rec.Code, rec.Body)
	}
	tried := 0
	for i := range 60 {
		if signIn(h, longWrong, "000000", fmt.Sprintf("203.0.113.%d", i+1)).Code == http.StatusForbidden {
			tried++
		}
	}
	if tried != maxTries {
		t.Fatalf("换着地址试，合计应该只核对 %d 次，实际核对了 %d 次", maxTries, tried)
	}
	if rec := signIn(h, testPassword, nextCode(h), "192.0.2.10"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("合计的次数用完了，没见过的地址要等一会儿，得到 %d", rec.Code)
	}
	if rec := signIn(h, testPassword, nextCode(h), "198.51.100.7"); rec.Code != http.StatusOK {
		t.Fatalf("以前登录过的地址不该被别人挡住：%d %s", rec.Code, rec.Body)
	}
	for range 5 {
		signIn(h, longWrong, "000000", "198.51.100.7")
	}
	if rec := signIn(h, longWrong, "000000", "198.51.100.7"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("登录过的地址自己输错太多次也要锁住，得到 %d", rec.Code)
	}
	h.au.tries.at = h.au.tries.at.Add(-2 * time.Minute)
	if rec := signIn(h, testPassword, nextCode(h), "192.0.2.10"); rec.Code != http.StatusOK {
		t.Fatalf("过两分钟应该又能试了：%d %s", rec.Code, rec.Body)
	}
}

// fakePasskey 扮演浏览器里的 Passkey：密钥在测试时生成，登记和登录都走真的接口。
type fakePasskey struct {
	key *ecdsa.PrivateKey
	id  []byte
}

type ceremonyOut struct {
	Ceremony string
	Options  struct{ Challenge, UserVerification, RPID string }
}

func (h *harness) begin(path string) ceremonyOut {
	h.t.Helper()
	var out ceremonyOut
	rec := h.do("POST", path, "{}")
	if json.Unmarshal(rec.Body.Bytes(), &out); out.Ceremony == "" || out.Options.Challenge == "" {
		h.t.Fatalf("开始不了：%d %s", rec.Code, rec.Body)
	}
	return out
}

func (p fakePasskey) authData(flags byte, extra ...byte) []byte {
	site := sha256.Sum256([]byte("127.0.0.1"))
	return append(append(site[:], flags, 0, 0, 0, 0), extra...)
}

func (p fakePasskey) body(c ceremonyOut, typ string, fields map[string][]byte) string {
	m := map[string]string{"ceremony": c.Ceremony, "id": auth.B64.EncodeToString(p.id), "name": "测试"}
	m["client_data"] = auth.B64.EncodeToString(clientDataOf(c, typ))
	for k, v := range fields {
		m[k] = auth.B64.EncodeToString(v)
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func clientDataOf(c ceremonyOut, typ string) []byte {
	return []byte(`{"type":"` + typ + `","challenge":"` + c.Options.Challenge + `","origin":"http://127.0.0.1:8660"}`)
}

// created 是登记这个 Passkey 时交回来的东西。
func (p fakePasskey) created(c ceremonyOut) string {
	pub, _ := p.key.PublicKey.Bytes() // 0x04 || X || Y
	cred := append(make([]byte, 16), 0, byte(len(p.id)))
	cred = append(cred, p.id...)
	cred = append(cred, 0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 32)
	cred = append(append(append(cred, pub[1:33]...), 0x22, 0x58, 32), pub[33:]...)
	ad := p.authData(0x45, cred...)
	att := append([]byte("\xa3\x63fmt\x64none\x67attStmt\xa0\x68authData\x58"), byte(len(ad)))
	return p.body(c, "webauthn.create", map[string][]byte{"attestation": append(att, ad...)})
}

// signed 是用这个 Passkey 登录时交回来的东西。
func (p fakePasskey) signed(c ceremonyOut) string {
	return p.signAssertion(c, p.authData(0x05))
}

func (p fakePasskey) signAssertion(c ceremonyOut, ad []byte) string {
	cd := sha256.Sum256(clientDataOf(c, "webauthn.get"))
	digest := sha256.Sum256(append(append([]byte{}, ad...), cd[:]...))
	sig, _ := ecdsa.SignASN1(rand.Reader, p.key, digest[:])
	return p.body(c, "webauthn.get", map[string][]byte{"authenticator_data": ad, "signature": sig})
}

const (
	passkeyBegin  = "/api/v1/auth/passkey/begin"
	passkeyFinish = "/api/v1/auth/passkey/finish"
	stepUpBegin   = "/api/v1/auth/verify/begin"
	stepUpFinish  = "/api/v1/auth/verify"
)

// anyone 是没登录的人，发 n 次开始 Passkey 登录。
func (h *harness) anyone(n int) {
	for range n {
		req := httptest.NewRequest("POST", "http://127.0.0.1:8660"+passkeyBegin, strings.NewReader("{}"))
		req.Header.Set("Origin", "http://127.0.0.1:8660")
		h.h.ServeHTTP(httptest.NewRecorder(), req)
	}
}

// addPasskey 登记一个 Passkey，中间有外人一直在点 Passkey 登录。
func addPasskey(t *testing.T, h *harness) fakePasskey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p := fakePasskey{key: key, id: auth.Random(20)}
	c := h.begin("/api/v1/auth/passkeys/begin")
	h.anyone(64)
	if rec := h.do("POST", "/api/v1/auth/passkeys/finish", p.created(c)); rec.Code != http.StatusOK {
		t.Fatalf("别人点登录，不能让正在添加的 Passkey 作废：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", "/api/v1/auth/passkeys/finish", p.created(c)); rec.Code != http.StatusBadRequest {
		t.Fatalf("同一次添加不能用两遍，得到 %d", rec.Code)
	}
	return p
}

// 发布账号用真实的受保护接口验证，整个过程不连接外部平台。
func TestPasskeyStepUp(t *testing.T) {
	h := newHarness(t)
	const accounts = "/api/v1/publisher/accounts"
	const save = `{"action":"save","platform":"xiaohongshu","alias":"旅行号"}`
	verifyOld(h)
	if rec := h.do("POST", accounts, save); rec.Code != 403 || rec.Header().Get("X-Aleph-Passkey") != "" {
		t.Fatal("尚未登记 Passkey 时只能提示用码验证")
	}
	verifyNow(h)
	p := addPasskey(t, h)
	verifyOld(h)
	for _, target := range []string{accounts, "/api/v1/publisher/browser"} {
		rec := h.do("POST", target, save)
		if rec.Code != 403 || !strings.Contains(rec.Body.String(), "need_verify") || rec.Header().Get("X-Aleph-Passkey") != "1" {
			t.Fatalf("%s 应提示可以用 Passkey 验证身份，得到 %d", target, rec.Code)
		}
	}
	before := h.st.Get().Auth
	c := h.begin(stepUpBegin)
	if c.Options.UserVerification != "required" || c.Options.RPID != "127.0.0.1" {
		t.Fatal("再次验证没有要求设备验证本人，或站点不对")
	}
	ad := p.authData(0x05)
	binary.BigEndian.PutUint32(ad[33:], 1)
	assertion := p.signAssertion(c, ad)
	body := `{"credential":` + assertion + `}`
	if rec := h.do("POST", passkeyFinish, assertion); rec.Code != 403 {
		t.Fatal("再次验证的凭据不能登录")
	}
	rec := h.do("POST", stepUpFinish, body)
	var reply struct{ Seconds int }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &reply) != nil || reply.Seconds != 300 || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("再次验证应该只放行五分钟，得到 %d", rec.Code)
	}
	after := h.st.Get().Auth
	if len(after.Sessions) != 1 || after.Sessions[0].Hash != before.Sessions[0].Hash || after.Sessions[0].Expires != before.Sessions[0].Expires ||
		after.TOTPLast != before.TOTPLast || after.Passkeys[0].SignCount != 1 {
		t.Fatal("再次验证只应更新已有 Passkey 的签名计数")
	}
	if rec := h.do("POST", accounts, save); rec.Code != 200 || len(h.st.Get().CreatorAccounts) != 1 {
		t.Fatalf("验证后应该能保存发布账号，得到 %d", rec.Code)
	}
	verifyOld(h)
	if rec := h.do("POST", stepUpFinish, body); rec.Code != 403 || !strings.Contains(rec.Body.String(), "bad_passkey") {
		t.Fatal("已使用的验证不能再次生效")
	}
	if rec := h.do("POST", accounts, save); rec.Code != 403 {
		t.Fatal("验证过期后应重新确认身份")
	}
}

func TestPasskeyStepUpScoped(t *testing.T) {
	h := privateDrive(t)
	p := addPasskey(t, h)
	first := h.cookie
	other := otherDevice(t, h, uaIPhone, "passkey")
	verifyOld(h)
	check := func(assertion string, status int) {
		t.Helper()
		if r := h.do("POST", stepUpFinish, `{"credential":`+assertion+`}`); r.Code != status {
			t.Fatalf("再次验证得到 %d，期望 %d", r.Code, status)
		}
	}
	check(p.signed(h.begin(passkeyBegin)), 403)
	const hidden = `{"action":"hidden"}`
	var folder ceremonyOut
	if err := json.Unmarshal([]byte(folderStatus(t, h, "POST", protect+"/begin", hidden, 200)), &folder); err != nil {
		t.Fatal(err)
	}
	check(p.signed(folder), 403)
	step := p.signed(h.begin(stepUpBegin))
	folderStatus(t, h, "POST", protect+"/unlock", `{"action":"hidden","credential":`+step+`}`, 403)
	h.cookie = other
	check(step, 403)
	h.cookie = first
	if rec := h.do("POST", "/api/v1/auth/passkeys/begin", "{}"); rec.Code != 403 {
		t.Fatal("其他用途的签名不能放行敏感操作")
	}
	check(step, 200)
	h.cookie = other
	if rec := h.do("POST", "/api/v1/auth/passkeys/begin", "{}"); rec.Code != 403 {
		t.Fatal("另一台设备不能共用验证结果")
	}
}

func TestPasskeyStepUpRecovery(t *testing.T) {
	h := privateDrive(t)
	addPasskey(t, h)
	var out struct{ Codes []string }
	rec := h.do("POST", "/api/v1/auth/recovery", "{}")
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Codes) != recoveryN {
		t.Fatal("无法生成恢复码")
	}
	verifyOld(h)
	// 拒绝用恢复码解锁文件夹时不能把它用掉；即使已登记 Passkey，仍允许用它确认敏感设置。
	code := out.Codes[0]
	folderStatus(t, h, "POST", protect+"/unlock", `{"action":"hidden","code":"`+code+`"}`, 403)
	body := `{"code":"` + code + `"}`
	if rec := h.do("POST", stepUpFinish, body); rec.Code != 200 || len(h.st.Get().Auth.Recovery) != recoveryN-1 {
		t.Fatal("应能用一枚恢复码完成再次验证")
	}
	verifyOld(h)
	if rec := h.do("POST", stepUpFinish, body); rec.Code != 403 {
		t.Fatal("恢复码不能用两次")
	}
}

func TestPasskeyStepUpGuards(t *testing.T) {
	h := newHarness(t)
	p := addPasskey(t, h)
	verifyOld(h)
	signed := p.signed(h.begin(stepUpBegin))
	for _, path := range []string{stepUpBegin, stepUpFinish} {
		req := httptest.NewRequest("POST", "http://127.0.0.1:8660"+path, strings.NewReader("{}"))
		req.Header.Set("Origin", "https://other.example.com")
		req.AddCookie(h.cookie)
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, req)
		if rec.Code != 403 || !strings.Contains(rec.Body.String(), "bad_origin") {
			t.Fatalf("%s 应拒绝跨站验证，得到 %d", path, rec.Code)
		}
	}
	if rec := h.do("POST", "/api/v1/auth/logout", "{}"); rec.Code != 200 {
		t.Fatal("无法退出登录")
	}
	if rec := h.do("POST", stepUpFinish, `{"credential":`+signed+`}`); rec.Code != 401 {
		t.Fatal("旧会话的验证不能在退出后生效")
	}
	h.cookie = nil
	for _, path := range []string{stepUpBegin, stepUpFinish} {
		if rec := h.do("POST", path, "{}"); rec.Code != 401 {
			t.Fatalf("%s 只能在登录后访问，得到 %d", path, rec.Code)
		}
	}
}

func TestPasskeyStepUpConcurrent(t *testing.T) {
	h := newHarness(t)
	p := addPasskey(t, h)
	verifyOld(h)
	body := `{"credential":` + p.signed(h.begin(stepUpBegin)) + `}`
	results := make(chan int, 2)
	for range 2 {
		go func() { results <- h.do("POST", stepUpFinish, body).Code }()
	}
	a, b := <-results, <-results
	if min(a, b) != 200 || max(a, b) != 403 {
		t.Fatalf("同一个验证同时交两次只应放行一次，得到 %d 和 %d", a, b)
	}
	// 一次重放和四次错误码共用同一个失败次数上限。
	for range 4 {
		if r := h.do("POST", stepUpFinish, `{"code":"wrong"}`); r.Code != 403 {
			t.Fatalf("无效动态码应该被拒绝，得到 %d", r.Code)
		}
	}
	if r := h.do("POST", stepUpFinish, `{"credential":`+p.signed(h.begin(stepUpBegin))+`}`); r.Code != 429 {
		t.Fatal("切换到 Passkey 不能绕开再次验证的失败次数上限")
	}
}

func TestPasskeyStepUpConcurrentDelete(t *testing.T) {
	h := newHarness(t)
	p := addPasskey(t, h)
	verifyOld(h)
	other := otherDevice(t, h, uaIPhone, "passkey")
	proof := func() string { return `{"credential":` + p.signed(h.begin(stepUpBegin)) + `}` }
	first, pending := proof(), proof()
	removed := make(chan int, 1)
	go func() {
		removed <- h.as(other, "DELETE", "/api/v1/auth/passkeys/"+auth.B64.EncodeToString(p.id)).Code
	}()
	// 两者均可先完成。验证先完成时保留本次授权，但无论顺序如何，都不能写回已撤销的密钥。
	status := h.do("POST", stepUpFinish, first).Code
	if <-removed != 200 || (status != 200 && status != 403) || len(h.st.Get().Auth.Passkeys) != 0 {
		t.Fatal("并发验证不应影响撤销 Passkey")
	}
	if rec := h.do("POST", "/api/v1/auth/passkeys/begin", "{}"); rec.Code != status {
		t.Fatal("当前会话的授权与验证结果不一致")
	}
	if rec := h.do("POST", stepUpFinish, pending); rec.Code != 403 {
		t.Fatal("撤销后不能再用之前申请的其他挑战验证")
	}
}

func TestPasskeyStepUpRejectsInvalidProof(t *testing.T) {
	h := newHarness(t)
	p := addPasskey(t, h)
	verifyOld(h)
	c := h.begin(stepUpBegin)
	code := nextCode(h)
	for _, body := range []string{
		`{"credential":` + p.signAssertion(c, p.authData(0x01)) + `}`,
		`{"credential":` + p.signed(c) + `,"code":"` + code + `"}`,
	} {
		if rec := h.do("POST", stepUpFinish, body); rec.Code != 403 || !strings.Contains(rec.Body.String(), "bad_passkey") {
			t.Fatal("未验证本人或同时提交两种凭据时不应放行")
		}
	}
	if rec := h.do("POST", stepUpFinish, `{"code":"`+code+`"}`); rec.Code != 200 {
		t.Fatal("混用凭据不应消耗动态码")
	}
	if rec := h.do("DELETE", "/api/v1/auth/passkeys/"+auth.B64.EncodeToString(p.id), ""); rec.Code != 200 {
		t.Fatal("无法删除 Passkey")
	}
	verifyOld(h)
	if rec := h.do("POST", stepUpFinish, `{"credential":`+p.signed(c)+`}`); rec.Code != 403 {
		t.Fatal("已删除的 Passkey 不能用于再次验证")
	}
	if rec := h.do("POST", "/api/v1/auth/passkeys/begin", "{}"); rec.Code != 403 || rec.Header().Get("X-Aleph-Passkey") != "" {
		t.Fatal("删除最后一把 Passkey 后不应再提示可用")
	}
}

// TestPasskeyNotEvicted：没登录的人开始多少次都挤不掉所有者正在进行的 Passkey 登录和添加；登录成功过的那一份不能再用。
func TestPasskeyNotEvicted(t *testing.T) {
	h := newHarness(t)
	p := addPasskey(t, h)
	h.cookie = nil
	c := h.begin(passkeyBegin)
	h.anyone(64)
	in := p.signed(c)
	rec := h.do("POST", passkeyFinish, in)
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 1 {
		t.Fatalf("别人点登录，不能让所有者的 Passkey 登录作废：%d %s", rec.Code, rec.Body)
	}
	// 截到这一份的人不能再交一次。编号换个写法（多一个换行、最后一个字符里没用到的位）解出来是同一份，也不行。
	last := strings.IndexByte(b64Alphabet, c.Ceremony[len(c.Ceremony)-1])
	twin := c.Ceremony[:len(c.Ceremony)-1] + string(b64Alphabet[last^1])
	for _, id := range []string{c.Ceremony, c.Ceremony + "\n", twin} {
		again := c
		again.Ceremony = id
		if rec := h.do("POST", passkeyFinish, p.signed(again)); rec.Code != http.StatusForbidden {
			t.Fatalf("用过的不能再用（%q），得到 %d", id[len(id)-2:], rec.Code)
		}
	}
	// 改掉一个字节、拿添加用的来登录，都不认。
	c = h.begin(passkeyBegin)
	forged := c
	forged.Ceremony = "A" + strings.TrimPrefix(c.Ceremony, "A")
	if forged.Ceremony == c.Ceremony {
		forged.Ceremony = "B" + c.Ceremony[1:]
	}
	if rec := h.do("POST", passkeyFinish, p.signed(forged)); rec.Code != http.StatusForbidden {
		t.Fatalf("改过的编号不能用，得到 %d", rec.Code)
	}
	if rec := h.do("POST", passkeyFinish, p.signed(c)); rec.Code != http.StatusOK {
		t.Fatalf("没改过的应该还能用：%d %s", rec.Code, rec.Body)
	}
}

const b64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

// TestPasskeyTicket：过期的、别的进程开的不认；用过的记到过期就清掉，不会越记越多。
func TestPasskeyTicket(t *testing.T) {
	h, other := newHarness(t), newBare(t)
	id, challenge := h.au.newTicket()
	if tk, ok := h.au.ticket(id); !ok || string(tk.challenge) != string(challenge) || len(challenge) != 32 {
		t.Fatal("刚开的应该能用")
	}
	if _, ok := other.au.ticket(id); ok {
		t.Fatal("别的进程开的不该认")
	}
	made := func(expires time.Time) string {
		b := binary.BigEndian.AppendUint64(auth.Random(16), uint64(expires.Unix()))
		return auth.B64.EncodeToString(append(b, h.au.sign("ticket", b)...))
	}
	if _, ok := h.au.ticket(made(time.Now().Add(time.Minute))); !ok {
		t.Fatal("没过期的应该能用")
	}
	if _, ok := h.au.ticket(made(time.Now().Add(-time.Second))); ok {
		t.Fatal("过期的不该认")
	}
	for _, bad := range []string{"", "x", id[:len(id)-4], id + "AAAA"} {
		if _, ok := h.au.ticket(bad); ok {
			t.Fatalf("长短不对的不该认：%q", bad)
		}
	}
	tk, _ := h.au.ticket(id)
	h.au.spend(tk)
	if _, ok := h.au.ticket(id); ok {
		t.Fatal("用过的不该认")
	}
	for k := range h.au.used {
		h.au.used[k] = time.Now().Add(-time.Second)
	}
	id, _ = h.au.newTicket()
	tk, _ = h.au.ticket(id)
	if h.au.spend(tk); len(h.au.used) != 1 {
		t.Fatalf("过期的记录应该清掉，还剩 %d 条", len(h.au.used))
	}
}

// TestLogoutClearsCache：退出登录时让浏览器丢掉它缓存着的附件和封面，不然从历史记录里还打得开。
func TestLogoutClearsCache(t *testing.T) {
	h := newHarness(t)
	if got := h.do("POST", "/api/v1/auth/logout", "{}").Header().Get("Clear-Site-Data"); got != `"cache"` { // 只清缓存：语言、主题这些设置要留着
		t.Fatalf("退出登录的响应头不对：%q", got)
	}
}

// TestLoginLogKeepsGood：别人慢慢地一直输错，也挤不掉登录成功过的地址；成功的很多时，最近输错的照样看得到。
func TestLoginLogKeepsGood(t *testing.T) {
	var au store.Auth
	add := func(ok bool, from string, n int) {
		for range n {
			addLogin(&au, store.Login{OK: ok, From: from})
		}
	}
	count := func(from string) (n int) {
		for _, l := range au.Log {
			if l.From == from {
				n++
			}
		}
		return n
	}
	add(true, "198.51.100.7", 1)
	add(false, "203.0.113.9", 200)
	if len(au.Log) != maxLogins || count("198.51.100.7") != 1 || !au.Log[maxLogins-1].OK {
		t.Fatalf("登录成功过的地址被挤掉了：共 %d 条，里面有 %d 条是它", len(au.Log), count("198.51.100.7"))
	}
	add(true, "198.51.100.8", 100)
	if len(au.Log) != maxLogins || count("198.51.100.8") != maxLogins {
		t.Fatalf("成功的一直在登录时，按时间留最近的：%d 条里有 %d 条", len(au.Log), count("198.51.100.8"))
	}
	add(false, "203.0.113.9", 200)
	if good := count("198.51.100.8"); len(au.Log) != maxLogins || good != keepLogins || count("203.0.113.9") != maxLogins-keepLogins {
		t.Fatalf("成功的留 %d 条，其余给最近输错的；实际成功 %d 条", keepLogins, good)
	}
}
