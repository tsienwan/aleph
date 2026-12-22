package auth

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/big"
)

// 这里实现 WebAuthn 里 Aleph 用到的那一小部分：
// 只接受 ES256（P-256 上的 ECDSA）的凭据，不验证认证器的出厂证明（attestation 用 none），
// 每次都要求“用户在场”和“用户已验证”（指纹、面容或设备密码）。

const (
	flagUserPresent  = 0x01
	flagUserVerified = 0x04
	flagAttested     = 0x40
)

// Credential 是注册成功后要保存的东西。
type Credential struct {
	ID        []byte
	PublicKey []byte // 未压缩的 P-256 公钥点：0x04 || X || Y
	SignCount uint32
}

// Ceremony 是一次注册或登录里服务器这边的预期。
type Ceremony struct {
	Challenge []byte
	Origin    string // 例如 https://aleph.example.com
	RPID      string // 例如 aleph.example.com
}

type clientData struct {
	Type      string `json:"type"`
	Challenge string `json:"challenge"`
	Origin    string `json:"origin"`
}

func (c Ceremony) checkClientData(raw []byte, wantType string) error {
	var cd clientData
	if err := json.Unmarshal(raw, &cd); err != nil {
		return errors.New("clientDataJSON 读不懂")
	}
	if cd.Type != wantType {
		return errors.New("凭据的用途不对")
	}
	got, err := B64.DecodeString(cd.Challenge)
	if err != nil || !bytes.Equal(got, c.Challenge) {
		return errors.New("挑战值对不上")
	}
	if cd.Origin != c.Origin {
		return errors.New("来源对不上")
	}
	return nil
}

// checkAuthData 核对认证器数据的开头：依赖方、标志位；返回签名计数和剩下的字节。
func (c Ceremony) checkAuthData(ad []byte) (flags byte, count uint32, rest []byte, err error) {
	if len(ad) < 37 {
		return 0, 0, nil, errors.New("认证器数据太短")
	}
	want := sha256.Sum256([]byte(c.RPID))
	if !bytes.Equal(ad[:32], want[:]) {
		return 0, 0, nil, errors.New("凭据不是给这个站点的")
	}
	flags = ad[32]
	if flags&flagUserPresent == 0 || flags&flagUserVerified == 0 {
		return 0, 0, nil, errors.New("认证器没有验证用户")
	}
	return flags, binary.BigEndian.Uint32(ad[33:37]), ad[37:], nil
}

// VerifyRegistration 校验注册结果，返回要保存的凭据。
func (c Ceremony) VerifyRegistration(clientDataJSON, attestationObject []byte) (Credential, error) {
	if err := c.checkClientData(clientDataJSON, "webauthn.create"); err != nil {
		return Credential{}, err
	}
	v, _, err := cborDecode(attestationObject, 0)
	if err != nil {
		return Credential{}, errors.New("证明对象读不懂")
	}
	obj, _ := v.(map[any]any)
	ad, _ := obj["authData"].([]byte)
	flags, count, rest, err := c.checkAuthData(ad)
	if err != nil {
		return Credential{}, err
	}
	if flags&flagAttested == 0 || len(rest) < 18 {
		return Credential{}, errors.New("认证器数据里没有凭据")
	}
	idLen := int(binary.BigEndian.Uint16(rest[16:18]))
	rest = rest[18:]
	if idLen == 0 || idLen > 1023 || len(rest) < idLen {
		return Credential{}, errors.New("凭据编号不对")
	}
	id, rest := rest[:idLen], rest[idLen:]
	kv, _, err := cborDecode(rest, 0)
	if err != nil {
		return Credential{}, errors.New("公钥读不懂")
	}
	key, _ := kv.(map[any]any)
	x, _ := key[int64(-2)].([]byte)
	y, _ := key[int64(-3)].([]byte)
	// kty 2 = EC2，alg -7 = ES256，crv 1 = P-256
	if key[int64(1)] != int64(2) || key[int64(3)] != int64(-7) || key[int64(-1)] != int64(1) || len(x) != 32 || len(y) != 32 {
		return Credential{}, errors.New("只支持 ES256 的 Passkey")
	}
	pub := append(append([]byte{4}, x...), y...)
	if _, err := parseKey(pub); err != nil {
		return Credential{}, err
	}
	return Credential{ID: bytes.Clone(id), PublicKey: pub, SignCount: count}, nil
}

func parseKey(pub []byte) (*ecdsa.PublicKey, error) {
	if len(pub) != 65 || pub[0] != 4 {
		return nil, errors.New("公钥格式不对")
	}
	// ecdh 的解析会核对点在曲线上。
	if _, err := ecdh.P256().NewPublicKey(pub); err != nil {
		return nil, errors.New("公钥不在曲线上")
	}
	return &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(pub[1:33]), Y: new(big.Int).SetBytes(pub[33:])}, nil
}

// VerifyAssertion 校验一次登录，返回新的签名计数。
func (c Ceremony) VerifyAssertion(cred Credential, clientDataJSON, authData, signature []byte) (uint32, error) {
	if err := c.checkClientData(clientDataJSON, "webauthn.get"); err != nil {
		return 0, err
	}
	_, count, _, err := c.checkAuthData(authData)
	if err != nil {
		return 0, err
	}
	key, err := parseKey(cred.PublicKey)
	if err != nil {
		return 0, err
	}
	cdHash := sha256.Sum256(clientDataJSON)
	digest := sha256.Sum256(append(bytes.Clone(authData), cdHash[:]...))
	if !ecdsa.VerifyASN1(key, digest[:], signature) {
		return 0, errors.New("签名不对")
	}
	// 计数倒退说明凭据可能被复制了。两边都是 0 表示认证器不计数（同步的 Passkey 都这样）。
	if (count != 0 || cred.SignCount != 0) && count <= cred.SignCount {
		return 0, errors.New("签名计数倒退了，这个 Passkey 可能被复制过")
	}
	return count, nil
}

// cborDecode 解出一个 CBOR 数据项，返回它和剩下的字节。只支持定长的项，够读 WebAuthn 的数据。
// 整数键统一成 int64。
func cborDecode(b []byte, depth int) (any, []byte, error) {
	bad := errors.New("CBOR 数据不对")
	if len(b) == 0 || depth > 8 {
		return nil, nil, bad
	}
	major, info := b[0]>>5, b[0]&31
	b = b[1:]
	var arg uint64
	switch {
	case info < 24:
		arg = uint64(info)
	case info <= 27:
		n := 1 << (info - 24)
		if len(b) < n {
			return nil, nil, bad
		}
		for _, c := range b[:n] {
			arg = arg<<8 | uint64(c)
		}
		b = b[n:]
	default:
		return nil, nil, bad
	}
	switch major {
	case 0:
		if arg > 1<<62 {
			return nil, nil, bad
		}
		return int64(arg), b, nil
	case 1:
		if arg > 1<<62 {
			return nil, nil, bad
		}
		return -1 - int64(arg), b, nil
	case 2, 3:
		if arg > uint64(len(b)) {
			return nil, nil, bad
		}
		if major == 2 {
			return bytes.Clone(b[:arg]), b[arg:], nil
		}
		return string(b[:arg]), b[arg:], nil
	case 4:
		if arg > uint64(len(b)) {
			return nil, nil, bad
		}
		out := make([]any, 0, arg)
		for i := uint64(0); i < arg; i++ {
			v, rest, err := cborDecode(b, depth+1)
			if err != nil {
				return nil, nil, err
			}
			out, b = append(out, v), rest
		}
		return out, b, nil
	case 5:
		if arg > uint64(len(b)) {
			return nil, nil, bad
		}
		out := make(map[any]any, arg)
		for i := uint64(0); i < arg; i++ {
			k, rest, err := cborDecode(b, depth+1)
			if err != nil {
				return nil, nil, err
			}
			v, rest, err := cborDecode(rest, depth+1)
			if err != nil {
				return nil, nil, err
			}
			switch k.(type) {
			case int64, string:
				out[k] = v
			}
			b = rest
		}
		return out, b, nil
	case 6:
		return cborDecode(b, depth+1)
	default: // 简单值和浮点数：内容已经随参数读走了，这里用不到它们
		return nil, b, nil
	}
}
