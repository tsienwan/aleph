// Package webpush 发 Web Push 通知：按 RFC 8291 用 aes128gcm 加密内容，按 RFC 8292 用 VAPID 签名证明是谁发的。
// 只用标准库。推送地址由浏览器给出，调用方要先确认它是认识的推送服务（见 AllowedEndpoint）。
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
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var b64 = base64.RawURLEncoding

// decode 认带不带填充、标准或 URL 安全的 base64（浏览器给的格式不完全一样）。
func decode(s string) ([]byte, error) {
	s = strings.TrimRight(strings.NewReplacer("+", "-", "/", "_").Replace(s), "=")
	return b64.DecodeString(s)
}

// NewKey 生成一对 VAPID 密钥，返回私钥（d，base64url）。
func NewKey() (string, error) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(k.Bytes()), nil
}

// PublicKey 是给浏览器订阅时用的公钥（未压缩的点，base64url）。
func PublicKey(priv string) (string, error) {
	d, err := decode(priv)
	if err != nil {
		return "", err
	}
	k, err := ecdh.P256().NewPrivateKey(d)
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(k.PublicKey().Bytes()), nil
}

// AllowedEndpoint 只认几家浏览器自己的推送服务，免得被拿来让服务器访问任意地址。
func AllowedEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || len(endpoint) > 2048 {
		return false
	}
	h := strings.ToLower(u.Hostname())
	switch {
	case h == "fcm.googleapis.com", h == "updates.push.services.mozilla.com":
		return true
	case strings.HasSuffix(h, ".push.services.mozilla.com"), strings.HasSuffix(h, ".push.apple.com"), strings.HasSuffix(h, ".notify.windows.com"):
		return true
	}
	return false
}

// Subscription 是浏览器订阅后给的东西。
type Subscription struct {
	Endpoint string
	P256dh   string // 浏览器的公钥
	Auth     string // 16 字节的认证密钥
}

// ErrGone 表示这个订阅已经失效（取消了订阅、卸载了浏览器），可以删掉。
var ErrGone = errors.New("订阅已经失效")

const recordSize = 4096

// Encrypt 按 RFC 8291 加密内容。asKey 和 salt 只在测试里指定，平时传 nil 自动生成。
func Encrypt(payload []byte, sub Subscription, asKey *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	uaRaw, err := decode(sub.P256dh)
	if err != nil {
		return nil, fmt.Errorf("p256dh：%w", err)
	}
	auth, err := decode(sub.Auth)
	if err != nil || len(auth) != 16 {
		return nil, errors.New("auth 不对")
	}
	ua, err := ecdh.P256().NewPublicKey(uaRaw)
	if err != nil {
		return nil, fmt.Errorf("p256dh：%w", err)
	}
	if asKey == nil {
		if asKey, err = ecdh.P256().GenerateKey(rand.Reader); err != nil {
			return nil, err
		}
	}
	if salt == nil {
		salt = make([]byte, 16)
		rand.Read(salt)
	}
	if len(payload) > recordSize-17-86 {
		return nil, errors.New("内容太长")
	}
	shared, err := asKey.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPub := asKey.PublicKey().Bytes()
	// IKM = HKDF(auth, ecdh, "WebPush: info" || 0 || ua_public || as_public)
	prkKey, err := hkdf.Extract(sha256.New, shared, auth)
	if err != nil {
		return nil, err
	}
	ikm, err := hkdf.Expand(sha256.New, prkKey, "WebPush: info\x00"+string(uaRaw)+string(asPub), 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// 只有一条记录：内容后面跟 0x02（最后一条记录的分隔符），不加填充
	plain := append(append([]byte{}, payload...), 2)
	var head bytes.Buffer
	head.Write(salt)
	binary.Write(&head, binary.BigEndian, uint32(recordSize))
	head.WriteByte(byte(len(asPub)))
	head.Write(asPub)
	return gcm.Seal(head.Bytes(), nonce, plain, nil), nil
}

// vapid 是 Authorization 头：给推送服务所在的源签一个 12 小时有效的 JWT。
func vapid(endpoint, subject, priv string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	d, err := decode(priv)
	if err != nil {
		return "", err
	}
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), d)
	if err != nil {
		return "", err
	}
	head := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, _ := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": now.Add(12 * time.Hour).Unix(), "sub": subject})
	signing := head + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	pub, err := PublicKey(priv)
	if err != nil {
		return "", err
	}
	return "vapid t=" + signing + "." + b64.EncodeToString(sig) + ", k=" + pub, nil
}

// Options 是发一条通知的参数。
type Options struct {
	Key     string // VAPID 私钥
	Subject string // 联系方式：mailto: 或 https: 地址
	TTL     time.Duration
	Urgency string // very-low、low、normal、high
	Topic   string // 同一个 Topic 的新通知会替换推送服务里还没送到的旧通知
}

// Send 发一条通知。订阅失效时返回 ErrGone。
func Send(ctx context.Context, hc *http.Client, sub Subscription, payload []byte, o Options) error {
	if !AllowedEndpoint(sub.Endpoint) {
		return errors.New("不认识的推送服务")
	}
	body, err := Encrypt(payload, sub, nil, nil)
	if err != nil {
		return err
	}
	auth, err := vapid(sub.Endpoint, o.Subject, o.Key, time.Now())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Authorization", auth)
	ttl := o.TTL
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	req.Header.Set("TTL", fmt.Sprint(int(ttl.Seconds())))
	if o.Urgency != "" {
		req.Header.Set("Urgency", o.Urgency)
	}
	if o.Topic != "" {
		req.Header.Set("Topic", o.Topic)
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	case res.StatusCode >= 300:
		return fmt.Errorf("推送服务返回 %d：%s", res.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}
