// Package publisher 在专用套接字上传递创作页的有限操作。浏览器的用户目录、
// 调试通道和登录态只归浏览器进程。网页和 Agent 都不能指定网址、脚本或文件路径。
package publisher

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

//go:embed assets/driver.js
var Driver string

// 只有已经适配上传、身份核对和发布回执的站点才能自动投稿。
var Sites = map[string]string{
	"xiaohongshu": "https://creator.xiaohongshu.com/publish/publish",
	"douyin":      "https://creator.douyin.com/creator-micro/content/upload",
}

// AccountPage 连接账号时先核对创作者名片，上传时仍回到固定投稿页重新核对账号。
// 抖音新版投稿页可能只有头像，创作首页才同时显示昵称和抖音号。
func AccountPage(platform string) string {
	site := Sites[platform]
	if base, ok := strings.CutSuffix(site, "/creator-micro/content/upload"); ok && platform == "douyin" {
		return base + "/creator-micro/home"
	}
	return site
}

func Origin(platform string) string {
	u, _ := url.Parse(Sites[platform])
	if u == nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

type Media struct {
	Type string `json:"type"`
	Size int64  `json:"size"`
}

type Post struct {
	Platform string  `json:"platform"`
	Account  string  `json:"account"`
	Title    string  `json:"title"`
	Caption  string  `json:"caption"`
	Media    []Media `json:"media"`
}

var TypeExt = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp",
	"video/mp4": ".mp4", "video/quicktime": ".mov",
}

const MaxMediaBytes = 512 << 20
const MaxPhotoBytes = 20 << 20

func (p Post) Valid() bool {
	if Sites[p.Platform] == "" || !ValidAccount(p.Account) || len(p.Media) == 0 || len(p.Media) > 9 ||
		len(p.Caption) > 16000 || len(p.Title) > 512 || strings.TrimSpace(p.Title+p.Caption) == "" {
		return false
	}
	for _, m := range p.Media {
		if _, ok := TypeExt[m.Type]; !ok || m.Size <= 0 || m.Size > MaxMediaBytes {
			return false
		}
		if strings.HasPrefix(m.Type, "video/") {
			if len(p.Media) != 1 {
				return false
			}
		} else if m.Size > MaxPhotoBytes {
			return false
		}
	}
	return true
}

func ValidAccount(s string) bool {
	return s != "" && len(s) <= 256 && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\n\r\x00")
}

// 指针坐标以预览图的宽高为 1，只接受用户在登录或核验页面上的操作。
type Touch struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	ToX  float64 `json:"to_x"`
	ToY  float64 `json:"to_y"`
	Dial string  `json:"dial,omitempty"`
}

func (p Touch) Valid() bool {
	return (p.Dial == "" || fieldID.MatchString(p.Dial)) &&
		p.X >= 0 && p.Y >= 0 && p.X < 1 && p.Y < 1 && p.ToX >= 0 && p.ToY >= 0 && p.ToX < 1 && p.ToY < 1
}

type Command struct {
	Profile  string     `json:"profile,omitempty"`
	Action   string     `json:"action"`
	Platform string     `json:"platform"`
	Job      string     `json:"job,omitempty"`
	Post     *Post      `json:"post,omitempty"`
	Touch    *Touch     `json:"touch,omitempty"`
	Fill     *LoginFill `json:"fill,omitempty"`
}

type Reply struct {
	State     string      `json:"state"`
	Account   string      `json:"account,omitempty"`
	Screen    string      `json:"screen,omitempty"`
	Panel     *LoginPanel `json:"panel,omitempty"`
	Challenge *LoginPanel `json:"challenge,omitempty"`
	// 核验码只能来自前景的短信核验窗口，不能沿用登录表单的标记。
	ChallengeSMS *LoginField `json:"challenge_sms,omitempty"`
	// 只描述是否能安全输入，不传出子页地址、账号或表单内容。
	InputUnavailable bool           `json:"input_unavailable,omitempty"`
	InputIssue       string         `json:"input_issue,omitempty"`
	InputTap         bool           `json:"input_tap,omitempty"`
	CenterDetail     string         `json:"center_detail,omitempty"`
	Detail           string         `json:"detail,omitempty"`
	QR               *LoginPanel    `json:"qr,omitempty"`
	QRDetail         string         `json:"qr_detail,omitempty"`
	Keyboard         bool           `json:"keyboard,omitempty"`
	Phone            *LoginField    `json:"phone,omitempty"`
	SMSPhone         *LoginField    `json:"sms_phone,omitempty"` // 从密码页切到短信登录，再填手机号。
	PasswordPhone    *LoginField    `json:"password_phone,omitempty"`
	Password         *PasswordField `json:"password,omitempty"`
	SMS              *LoginField    `json:"sms,omitempty"`
	Dial             *DialControl   `json:"dial,omitempty"`
}

// LoginPanel 只是画面内的显示范围。触摸坐标始终相对完整视口，调用方不能指定截图区域。
type LoginPanel struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// 登录框只返回可见区域和当前元素的随机标记，不读出网页里的值。
type LoginField struct {
	LoginPanel
	ID string `json:"id"`
}

// 密码框只回传临时公钥。私钥留在当前抖音页面的隔离世界里。
type PasswordField struct {
	LoginField
	PublicKey string `json:"public_key"`
}

// 区号选择器随原站展开。只返回位置和一次性标记，不复制选项或读取表单值。
type DialControl struct {
	LoginField
	Menu    *LoginPanel `json:"menu,omitempty"`
	Search  bool        `json:"search,omitempty"`
	Dismiss *struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"dismiss,omitempty"`
}

// LoginFill 仅允许数字或指定密码框的一次性密文。没有通用键盘、选择器或提交操作。
type LoginFill struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Digits string `json:"digits,omitempty"`
	Sealed string `json:"sealed,omitempty"`
}

var fieldID = regexp.MustCompile("^[a-f0-9]{32}$")
var loginDigits = regexp.MustCompile("^[0-9]{1,15}$")

func (f LoginFill) Valid() bool {
	if !fieldID.MatchString(f.ID) {
		return false
	}
	if f.Kind == "password" {
		// 只接收 RSA-OAEP 2048 位密文，不给明文密码留兼容路径。
		const size = 256
		if f.Digits != "" || len(f.Sealed) != base64.StdEncoding.EncodedLen(size) {
			return false
		}
		b, err := base64.StdEncoding.Strict().DecodeString(f.Sealed)
		return err == nil && len(b) == size
	}
	return f.Sealed == "" && loginDigits.MatchString(f.Digits) &&
		(f.Kind == "phone" || f.Kind == "sms_phone" || f.Kind == "password_phone" ||
			f.Kind == "sms" && len(f.Digits) <= 8 || f.Kind == "dial" && len(f.Digits) <= 4)
}

func (f LoginFill) PasswordForm() bool {
	return f.Kind == "password_phone" || f.Kind == "password"
}

var jobName = regexp.MustCompile(`^send_[a-zA-Z0-9_-]{12,64}$`)

var profileName = regexp.MustCompile(`^acct_[0-9a-f]{24}$`)

func (c Command) Valid() bool {
	if Sites[c.Platform] == "" || c.Profile != "" && !profileName.MatchString(c.Profile) {
		return false
	}
	loginInput := c.Platform == "xiaohongshu" || c.Platform == "douyin"
	if c.Action == "fill" || c.Fill != nil {
		return c.Action == "fill" && loginInput && c.Fill != nil && c.Fill.Valid() &&
			(c.Platform == "douyin" || !c.Fill.PasswordForm() && c.Fill.Kind != "sms_phone") &&
			c.Touch == nil && c.Post == nil && c.Job == ""
	}
	switch c.Action {
	case "open", "view", "probe", "forget":
		return c.Touch == nil && c.Post == nil && c.Job == ""
	case "touch":
		return c.Touch != nil && c.Touch.Valid() && c.Post == nil && c.Job == "" &&
			(c.Touch.Dial == "" || loginInput)
	case "upload", "write", "submit", "receipt":
		return c.Post != nil && c.Post.Platform == c.Platform && c.Post.Valid() && jobName.MatchString(c.Job) && c.Touch == nil
	}
	return false
}

// 两个进程在相同路径挂载专用中转目录。永远用内部序号命名，不采用用户文件名。
func MediaName(index int, typ string) string {
	return fmt.Sprintf("%02d%s", index+1, TypeExt[typ])
}

type Socket string

func (s Socket) Dir() string { return filepath.Dir(string(s)) }

func (s Socket) Call(ctx context.Context, cmd Command) (Reply, error) {
	var out Reply
	if s == "" || !cmd.Valid() {
		return out, fmt.Errorf("浏览器请求无效")
	}
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "unix", string(s))
	if err != nil {
		return out, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(25 * time.Second))
	if err = json.NewEncoder(conn).Encode(cmd); err != nil {
		return out, err
	}
	err = json.NewDecoder(io.LimitReader(conn, 3<<20)).Decode(&out)
	if err != nil || out.State == "" {
		return Reply{}, fmt.Errorf("浏览器没有应答")
	}
	return out, nil
}
