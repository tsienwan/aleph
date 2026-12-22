package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"testing"
	"time"
)

func TestPassword(t *testing.T) {
	h := HashPassword("correct horse battery")
	if !CheckPassword(h, "correct horse battery") || CheckPassword(h, "wrong") || CheckPassword("garbage", "x") {
		t.Fatal("密码核对不对")
	}
}

func TestTOTP(t *testing.T) {
	// RFC 6238 附录 B 的测试向量（SHA-1，密钥是 ASCII 的 12345678901234567890），取 8 位码的后 6 位。
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got := TOTPCode(secret, unix/30); got != want {
			t.Errorf("时间 %d：得到 %s，应该是 %s", unix, got, want)
		}
	}
	now := time.Unix(1111111109, 0)
	step, ok := CheckTOTP(secret, "081804", now, 0)
	if !ok || step != TOTPStep(now) {
		t.Fatal("对的动态码没有通过")
	}
	if _, ok := CheckTOTP(secret, "081804", now, step); ok {
		t.Fatal("用过的动态码不该再通过")
	}
	if _, ok := CheckTOTP(secret, "081804", now.Add(5*time.Minute), 0); ok {
		t.Fatal("过期的动态码不该通过")
	}
}

// 下面用一把测试时生成的密钥扮演认证器，走一遍注册和登录。

func cborBytes(b []byte) []byte { return append([]byte{0x58, byte(len(b))}, b...) }

func authData(rpID string, flags byte, count uint32, extra []byte) []byte {
	h := sha256.Sum256([]byte(rpID))
	out := append(h[:], flags)
	out = binary.BigEndian.AppendUint32(out, count)
	return append(out, extra...)
}

func makeClientData(typ string, challenge []byte, origin string) []byte {
	return []byte(`{"type":"` + typ + `","challenge":"` + B64.EncodeToString(challenge) + `","origin":"` + origin + `","crossOrigin":false}`)
}

func TestWebAuthn(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	x, y := key.X.FillBytes(make([]byte, 32)), key.Y.FillBytes(make([]byte, 32))
	credID := Random(20)
	c := Ceremony{Challenge: Random(32), Origin: "https://aleph.example.com", RPID: "aleph.example.com"}

	// COSE 公钥：{1: 2, 3: -7, -1: 1, -2: x, -3: y}
	cose := []byte{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21}
	cose = append(cose, cborBytes(x)...)
	cose = append(append(cose, 0x22), cborBytes(y)...)
	attested := append(make([]byte, 16), 0, byte(len(credID)))
	attested = append(append(attested, credID...), cose...)
	ad := authData(c.RPID, flagUserPresent|flagUserVerified|flagAttested, 0, attested)
	// 证明对象：{"fmt": "none", "attStmt": {}, "authData": 字节串}
	att := []byte{0xa3, 0x63, 'f', 'm', 't', 0x64, 'n', 'o', 'n', 'e', 0x67, 'a', 't', 't', 'S', 't', 'm', 't', 0xa0, 0x68, 'a', 'u', 't', 'h', 'D', 'a', 't', 'a', 0x58, byte(len(ad))}
	att = append(att, ad...)

	cred, err := c.VerifyRegistration(makeClientData("webauthn.create", c.Challenge, c.Origin), att)
	if err != nil || string(cred.ID) != string(credID) {
		t.Fatalf("注册没有通过：%v", err)
	}
	if _, err := c.VerifyRegistration(makeClientData("webauthn.create", c.Challenge, "https://evil.example.com"), att); err == nil {
		t.Fatal("别的来源的注册不该通过")
	}
	if _, err := c.VerifyRegistration(makeClientData("webauthn.create", Random(32), c.Origin), att); err == nil {
		t.Fatal("挑战值不对的注册不该通过")
	}

	sign := func(ad, cd []byte) []byte {
		cdHash := sha256.Sum256(cd)
		digest := sha256.Sum256(append(append([]byte{}, ad...), cdHash[:]...))
		sig, _ := ecdsa.SignASN1(rand.Reader, key, digest[:])
		return sig
	}
	cd := makeClientData("webauthn.get", c.Challenge, c.Origin)
	ad = authData(c.RPID, flagUserPresent|flagUserVerified, 5, nil)
	if n, err := c.VerifyAssertion(cred, cd, ad, sign(ad, cd)); err != nil || n != 5 {
		t.Fatalf("登录没有通过：%v", err)
	}
	cred.SignCount = 5
	if _, err := c.VerifyAssertion(cred, cd, ad, sign(ad, cd)); err == nil {
		t.Fatal("签名计数没有前进的登录不该通过")
	}
	cred.SignCount = 0
	noUV := authData(c.RPID, flagUserPresent, 6, nil)
	if _, err := c.VerifyAssertion(cred, cd, noUV, sign(noUV, cd)); err == nil {
		t.Fatal("没有验证用户的登录不该通过")
	}
	otherSite := authData("evil.example.com", flagUserPresent|flagUserVerified, 6, nil)
	if _, err := c.VerifyAssertion(cred, cd, otherSite, sign(otherSite, cd)); err == nil {
		t.Fatal("给别的站点的签名不该通过")
	}
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	cdHash := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, ad...), cdHash[:]...))
	forged, _ := ecdsa.SignASN1(rand.Reader, other, digest[:])
	if _, err := c.VerifyAssertion(cred, cd, ad, forged); err == nil {
		t.Fatal("别的密钥签的名不该通过")
	}
	if _, err := c.VerifyAssertion(cred, makeClientData("webauthn.create", c.Challenge, c.Origin), ad, sign(ad, cd)); err == nil {
		t.Fatal("用途不对的凭据不该通过")
	}
}
