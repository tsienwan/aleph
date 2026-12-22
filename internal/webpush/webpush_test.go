package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

// RFC 8291 附录 A 的例子。
func TestRFC8291Vector(t *testing.T) {
	asPriv, _ := decode("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw")
	as, err := ecdh.P256().NewPrivateKey(asPriv)
	if err != nil {
		t.Fatal(err)
	}
	salt, _ := decode("DGv6ra1nlYgDCS1FRnbzlw")
	sub := Subscription{P256dh: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", Auth: "BTBZMqHH6r4Tts7J_aSIgg"} // RFC 里公开的例子，不是密钥 gitleaks:allow
	got, err := Encrypt([]byte("When I grow up, I want to be a watermelon"), sub, as, salt)
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Fatalf("和 RFC 的例子不一样：\n得到 %s\n应为 %s", b64.EncodeToString(got), want)
	}
}

// decrypt 是浏览器那一边：用自己的私钥解开。
func decrypt(t *testing.T, body []byte, ua *ecdh.PrivateKey, auth []byte) []byte {
	t.Helper()
	salt, rs, n := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	if rs != recordSize {
		t.Fatalf("记录大小不对：%d", rs)
	}
	asPub, err := ecdh.P256().NewPublicKey(body[21 : 21+n])
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := ua.ECDH(asPub)
	prkKey, _ := hkdf.Extract(sha256.New, shared, auth)
	ikm, _ := hkdf.Expand(sha256.New, prkKey, "WebPush: info\x00"+string(ua.PublicKey().Bytes())+string(asPub.Bytes()), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, body[21+n:], nil)
	if err != nil {
		t.Fatal(err)
	}
	if plain[len(plain)-1] != 2 {
		t.Fatal("少了最后一条记录的分隔符")
	}
	return plain[:len(plain)-1]
}

// TestSend 把通知发给一个假的推送服务，检查加密的内容解得开、VAPID 签名对得上、失效的订阅认得出来。
func TestSend(t *testing.T) {
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	rand.Read(auth)
	key, _ := NewKey()
	pub, _ := PublicKey(key)

	var got []byte
	var hdr http.Header
	status := http.StatusCreated
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		got, _ = io.ReadAll(r.Body)
		hdr = r.Header
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	})}
	sub := Subscription{Endpoint: "https://fcm.googleapis.com/fcm/send/abc", P256dh: b64.EncodeToString(ua.PublicKey().Bytes()), Auth: b64.EncodeToString(auth)}
	o := Options{Key: key, Subject: "mailto:aleph@example.com", Urgency: "high", Topic: "agent"}
	if err := Send(context.Background(), hc, sub, []byte(`{"title":"你好"}`), o); err != nil {
		t.Fatal(err)
	}
	if string(decrypt(t, got, ua, auth)) != `{"title":"你好"}` {
		t.Fatal("解出来的内容不对")
	}
	if hdr.Get("Content-Encoding") != "aes128gcm" || hdr.Get("Urgency") != "high" || hdr.Get("Topic") != "agent" || hdr.Get("TTL") == "" {
		t.Fatalf("请求头不对：%v", hdr)
	}

	// 签名：用公钥验，aud 是推送服务的源
	a := hdr.Get("Authorization")
	var jwt, k string
	for _, part := range strings.Split(strings.TrimPrefix(a, "vapid "), ", ") {
		if v, ok := strings.CutPrefix(part, "t="); ok {
			jwt = v
		}
		if v, ok := strings.CutPrefix(part, "k="); ok {
			k = v
		}
	}
	if k != pub {
		t.Fatalf("k 应该是 VAPID 公钥：%s", a)
	}
	parts := strings.Split(jwt, ".")
	claimsRaw, _ := decode(parts[1])
	var claims struct {
		Aud string
		Exp int64
		Sub string
	}
	json.Unmarshal(claimsRaw, &claims)
	if claims.Aud != "https://fcm.googleapis.com" || claims.Sub != o.Subject || claims.Exp < time.Now().Unix() {
		t.Fatalf("JWT 内容不对：%+v", claims)
	}
	pubRaw, _ := decode(pub)
	x, y := elliptic.Unmarshal(elliptic.P256(), pubRaw) //nolint:staticcheck // 测试里拿来验签足够
	sig, _ := decode(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("VAPID 签名验不过")
	}

	status = http.StatusGone
	if err := Send(context.Background(), hc, sub, []byte("x"), o); !errors.Is(err, ErrGone) {
		t.Fatalf("410 应该算订阅失效：%v", err)
	}
	if err := Send(context.Background(), hc, Subscription{Endpoint: "https://example.com/push", P256dh: sub.P256dh, Auth: sub.Auth}, []byte("x"), o); err == nil {
		t.Fatal("不认识的推送服务应该拒绝")
	}
	if bytes.Contains(got, []byte("你好")) {
		t.Fatal("内容应该是加密的")
	}
}

func TestAllowedEndpoint(t *testing.T) {
	for _, c := range []struct {
		u  string
		ok bool
	}{
		{"https://fcm.googleapis.com/fcm/send/x", true},
		{"https://updates.push.services.mozilla.com/wpush/v2/x", true},
		{"https://web.push.apple.com/x", true},
		{"https://wns2-par02p.notify.windows.com/w/?token=x", true},
		{"http://fcm.googleapis.com/x", false},
		{"https://fcm.googleapis.com:8443/x", false},
		{"https://evil.example.com/x", false},
		{"https://push.apple.com.example.com/x", false},
		{"https://user@fcm.googleapis.com/x", false},
	} {
		if AllowedEndpoint(c.u) != c.ok {
			t.Errorf("%s 应该是 %v", c.u, c.ok)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
