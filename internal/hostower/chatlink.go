package hostower

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/httpx"
)

// Hostower 的会话入口（/chatlink/v1）：把“Agent 协作”里的会话接过来看、接着说。会话只存在 Hostower，这里不存。
// 字段名跟 Hostower 回的一样，只留认识的。

const (
	maxChatBody = 16 << 20 // 一次会话接口的回应最多读多少字节；会话最长一百条，好几个助手时每条都有好几份回复
	// MaxChatFile 是会话里一个文件最大多少，和 Hostower 那边一样。
	MaxChatFile = 20 << 20
)

// Peer 是会话里的一个助手：哪台主机上的哪一种。Profile 非空是那个 Hermes 里的一个智能体，Name、Face 是它的名字和头像。
type Peer struct {
	Host    string `json:"host"`
	Kind    string `json:"kind"`
	Profile string `json:"profile,omitempty"`
	Name    string `json:"name,omitempty"`
	Face    string `json:"face,omitempty"`
}

// Key 是 Hostower 认助手的写法：主机/种类，智能体后面再接它的编号。
func (p Peer) Key() string {
	k := p.Host + "/" + p.Kind
	if p.Profile != "" {
		k += "/" + p.Profile
	}
	return k
}

func (p Peer) query() url.Values {
	q := url.Values{"host": {p.Host}, "kind": {p.Kind}}
	if p.Profile != "" {
		q.Set("profile", p.Profile)
	}
	return q
}

// ChatAgent 是可以选来聊天的一个助手。
type ChatAgent struct {
	Host      string `json:"host"`
	Kind      string `json:"kind"`
	Profile   string `json:"profile,omitempty"` // Hermes 里的智能体
	Face      string `json:"face,omitempty"`
	Title     string `json:"title"`
	Name      string `json:"name"`
	Duty      string `json:"duty"`
	Container bool   `json:"container"`
	Online    bool   `json:"online"`
	Lead      bool   `json:"lead"`     // 主 Agent
	CanWrite  bool   `json:"canWrite"` // 能不能放开改文件
}

// ChatModel 是一个助手能用的一个模型。Efforts 为 null 是不知道能调哪几档，空列表是调不了。
type ChatModel struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Efforts []string `json:"efforts"`
}

// ChatProvider 是一家供应商和它的模型。Expired 是登录过期，它的模型现在用不了。
type ChatProvider struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	Expired bool        `json:"expired"`
	Auth    string      `json:"auth"`
	Models  []ChatModel `json:"models"`
}

// ChatCaps 是 Hostower 上次从这个助手读到的清单。Follow 是不指定模型时能选的思考强度。
type ChatCaps struct {
	Open      bool           `json:"open"`
	Login     string         `json:"login"`
	Account   string         `json:"account"`
	Provider  string         `json:"provider"`
	Model     string         `json:"model"`
	Providers []ChatProvider `json:"providers"`
	Follow    []string       `json:"follow"`
}

// ChatModels 是一个助手能选的模型和思考强度。Caps 为 null 是 Hostower 还没读过，这时只能用默认模型，强度从 Efforts 里选。
type ChatModels struct {
	Caps    *ChatCaps `json:"caps"`
	Efforts []string  `json:"efforts"`
}

// LinkBrief 是会话列表里的一条。Open 是还没答完的请求，Waiting 表示里面有在等批准的，Bad 表示最后一条没成功。
type LinkBrief struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Lead    bool      `json:"lead"`
	Peers   []Peer    `json:"peers"`
	At      time.Time `json:"at"`
	Open    []string  `json:"open"`
	Waiting bool      `json:"waiting"`
	Bad     bool      `json:"bad"`
}

// LinkReply 是一个助手对一条消息的回复。
type LinkReply struct {
	Host    string     `json:"host"`
	Kind    string     `json:"kind"`
	Profile string     `json:"profile,omitempty"`
	Request string     `json:"request"`
	State   string     `json:"state"`
	Text    string     `json:"text"`
	Start   *time.Time `json:"start,omitempty"`
	End     *time.Time `json:"end,omitempty"`
	Files   []string   `json:"files"`
}

// LinkTurn 是发出去的一条消息和各个助手的回复。Summary 表示这一条是让一个助手汇总上一条的几份回复。
type LinkTurn struct {
	At       time.Time   `json:"at"`
	Text     string      `json:"text"`
	Write    bool        `json:"write"`
	Provider string      `json:"provider"`
	Model    string      `json:"model"`
	Effort   string      `json:"effort"`
	Summary  bool        `json:"summary"`
	Replies  []LinkReply `json:"replies"`
}

// LinkWait 是一个在等批准的请求。
type LinkWait struct {
	ID        string     `json:"id"`
	Level     string     `json:"level"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

// LinkChat 是一个会话的全部内容。Mine 表示还没答完的那条是用这个令牌发的，可以停。
type LinkChat struct {
	ID    string     `json:"id"`
	Title string     `json:"title"`
	Lead  bool       `json:"lead"`
	Peers []Peer     `json:"peers"`
	At    time.Time  `json:"at"`
	Turns []LinkTurn `json:"turns"`
	Waits []LinkWait `json:"waiting"`
	Mine  bool       `json:"mine"`
}

// LinkMessage 是要发出去的一条消息。Chat 为空就新开一个会话，这时 Agents 是选的助手（Peer.Key）。
type LinkMessage struct {
	Chat     string   `json:"chat,omitempty"`
	Agents   []string `json:"agents,omitempty"`
	Text     string   `json:"text"`
	Write    bool     `json:"write"`
	Provider string   `json:"provider,omitempty"`
	Model    string   `json:"model,omitempty"`
	Effort   string   `json:"effort,omitempty"`
}

// ErrNoLink 表示那边没有会话入口：版本太旧，或者这个地址不是 Hostower。
var ErrNoLink = &Error{http.StatusNotFound, "这个 Hostower 还没有会话接入，先把它升级到新版本"}

// ChatAgents 列出能选来聊天的助手。
func (c *Client) ChatAgents(ctx context.Context) ([]ChatAgent, error) {
	var out struct {
		Agents []ChatAgent `json:"agents"`
	}
	err := c.link(ctx, http.MethodGet, "/agents", url.Values{"bots": {"1"}}, nil, &out)
	return notNil(out.Agents), err
}

// ChatModels 读一个助手能选的模型和思考强度。
func (c *Client) ChatModels(ctx context.Context, p Peer) (*ChatModels, error) {
	var out ChatModels
	if err := c.link(ctx, http.MethodGet, "/models", p.query(), nil, &out); err != nil {
		return nil, err
	}
	out.Efforts = notNil(out.Efforts)
	if out.Caps != nil {
		out.Caps.Follow = notNil(out.Caps.Follow)
		out.Caps.Providers = notNil(out.Caps.Providers)
		for i := range out.Caps.Providers {
			out.Caps.Providers[i].Models = notNil(out.Caps.Providers[i].Models)
		}
	}
	return &out, nil
}

// Chats 列出会话。
func (c *Client) Chats(ctx context.Context) ([]LinkBrief, error) {
	var out struct {
		Chats []LinkBrief `json:"chats"`
	}
	if err := c.link(ctx, http.MethodGet, "/chats", nil, nil, &out); err != nil {
		return nil, err
	}
	for i := range out.Chats {
		b := &out.Chats[i]
		b.Peers, b.Open = notNil(b.Peers), notNil(b.Open)
	}
	return notNil(out.Chats), nil
}

// Chat 读一个会话。
func (c *Client) Chat(ctx context.Context, id string) (*LinkChat, error) {
	var out LinkChat
	if err := c.link(ctx, http.MethodGet, "/chats/"+url.PathEscape(id), nil, nil, &out); err != nil {
		return nil, err
	}
	return out.tidy(), nil
}

// Send 发一条消息。warn 是发出去了、但有一部分没成时 Hostower 给的说明。
func (c *Client) Send(ctx context.Context, m LinkMessage) (chat *LinkChat, warn string, err error) {
	var out struct {
		Chat  LinkChat `json:"chat"`
		Error string   `json:"error"`
	}
	if err := c.link(ctx, http.MethodPost, "/chats", nil, m, &out); err != nil {
		return nil, "", err
	}
	return out.Chat.tidy(), out.Error, nil
}

// Stop 停下还没答完的那条；不是用这个令牌发的，Hostower 回 403。
func (c *Client) Stop(ctx context.Context, id string) (*LinkChat, error) {
	var out struct {
		Chat LinkChat `json:"chat"`
	}
	if err := c.link(ctx, http.MethodPost, "/chats/"+url.PathEscape(id)+"/stop", nil, struct{}{}, &out); err != nil {
		return nil, err
	}
	return out.Chat.tidy(), nil
}

// ChatFile 取一条回复里提到的文件。Hostower 每次都到主机上现读，并且写一条审计。
func (c *Client) ChatFile(ctx context.Context, id string, turn int, p Peer, path string) ([]byte, error) {
	q := p.query()
	q.Set("turn", strconv.Itoa(turn))
	q.Set("path", path)
	res, err := c.linkDo(ctx, httpx.Client(3*time.Minute), http.MethodGet, "/chats/"+url.PathEscape(id)+"/file", q, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, MaxChatFile+1))
	if err != nil {
		return nil, unreachable(err)
	}
	if len(data) > MaxChatFile {
		return nil, &Error{http.StatusRequestEntityTooLarge, "文件超过 20 MB"}
	}
	return data, nil
}

func (v *LinkChat) tidy() *LinkChat {
	v.Peers, v.Turns, v.Waits = notNil(v.Peers), notNil(v.Turns), notNil(v.Waits)
	for i := range v.Turns {
		v.Turns[i].Replies = notNil(v.Turns[i].Replies)
		for j := range v.Turns[i].Replies {
			r := &v.Turns[i].Replies[j]
			r.Files = notNil(r.Files)
		}
	}
	return v
}

func notNil[T any](l []T) []T {
	if l == nil {
		return []T{}
	}
	return l
}

// unreachable 是没连上时的说明：会话页上直接显示，去掉里面那一长串请求地址。
func unreachable(err error) error {
	if u := (*url.Error)(nil); errors.As(err, &u) {
		err = u.Err
	}
	return fmt.Errorf("连不上 Hostower：%w", err)
}

// link 调一次会话入口，把回应解到 out 里。
func (c *Client) link(ctx context.Context, method, path string, q url.Values, body, out any) error {
	res, err := c.linkDo(ctx, c.hc, method, path, q, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxChatBody+1))
	switch {
	case err != nil:
		return unreachable(err)
	case len(b) > maxChatBody:
		return &Error{http.StatusBadGateway, "这个会话太大了，到 Hostower 里看"}
	case !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json"):
		return ErrNoLink // 旧版本不认识这个地址，回的是网页
	case json.Unmarshal(b, out) != nil:
		return &Error{http.StatusBadGateway, "Hostower 的回应看不懂"}
	}
	return nil
}

// linkDo 发出请求；回的不是 200 时读出 Hostower 给的说明，变成 *Error。
func (c *Client) linkDo(ctx context.Context, hc *http.Client, method, path string, q url.Values, body any) (*http.Response, error) {
	if c.chat == "" {
		return nil, ErrNoToken
	}
	u := c.base + "/chatlink/v1" + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, in)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.chat)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, unreachable(err)
	}
	if res.StatusCode == http.StatusOK {
		return res, nil
	}
	defer res.Body.Close()
	var out struct {
		Error string `json:"error"`
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	said := json.Unmarshal(b, &out) == nil && out.Error != ""
	switch {
	case res.StatusCode == http.StatusNotFound && !said:
		return nil, ErrNoLink
	case !said || res.StatusCode == http.StatusTooManyRequests:
		return nil, statusError(res, "会话令牌无效，或者 Hostower 上已经停用了它")
	}
	return nil, &Error{res.StatusCode, clip(out.Error, 300)}
}
