// Package auth 是登录用到的密码学：密码哈希、动态码（TOTP）和 Passkey（WebAuthn）的校验。
// 只用标准库。这里不保存任何状态，状态由调用方（internal/server 和 internal/store）管。
package auth

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const pbkdf2Iter = 600_000

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// B64 是 WebAuthn 用的编码：URL 安全、不带填充的 base64。
var B64 = base64.RawURLEncoding

// Random 返回 n 个随机字节。
func Random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

// HashPassword 返回密码的哈希，形如 pbkdf2-sha256$迭代次数$盐$哈希。
func HashPassword(password string) string {
	salt := Random(16)
	key, _ := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iter, 32)
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", pbkdf2Iter, B64.EncodeToString(salt), B64.EncodeToString(key))
}

// CheckPassword 核对密码。
func CheckPassword(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	salt, err2 := B64.DecodeString(parts[2])
	want, err3 := B64.DecodeString(parts[3])
	if err != nil || err2 != nil || err3 != nil || iter < 1 || iter > 10_000_000 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iter, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

// NewTOTPSecret 生成一个动态码密钥（base32）。
func NewTOTPSecret() string { return b32.EncodeToString(Random(20)) }

// TOTPURI 返回验证器应用认识的 otpauth:// 地址。
func TOTPURI(secret, issuer, account string) string {
	q := url.Values{"secret": {secret}, "issuer": {issuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" + q.Encode()
}

// TOTPCode 算出某个时间步的 6 位动态码（RFC 6238，SHA-1，30 秒一步）。
func TOTPCode(secret string, step int64) string {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return ""
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1_000_000)
}

// TOTPStep 返回某个时刻所在的时间步。
func TOTPStep(t time.Time) int64 { return t.Unix() / 30 }

// CheckTOTP 核对动态码：接受当前、前一个和后一个时间步，但必须比上次用过的时间步新（同一个码不能用两次）。
// 通过时返回这次用掉的时间步，调用方要把它记下来。
func CheckTOTP(secret, code string, now time.Time, lastStep int64) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != 6 || secret == "" {
		return 0, false
	}
	cur := TOTPStep(now)
	for _, step := range []int64{cur, cur - 1, cur + 1} {
		if step > lastStep && subtle.ConstantTimeCompare([]byte(TOTPCode(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}
