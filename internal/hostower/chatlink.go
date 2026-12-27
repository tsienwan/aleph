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

// Hostower 的会话入口（/chatlink/v1）：把“助手”里的会话接过来看、接着说，也能在那边的 Hermes 里新建、修改智能体。会话只存在 Hostower，这里不存。
// 字段名跟 Hostower 回的一样，只留认识的。

const (
	maxChatBody = 16 << 20 // 一次会话接口的回应最多读多少字节；会话最长一百条，好几个助手时每条都有好几份回复
	// MaxChatFile 是会话里一个文件最大多少，和 Hostower 那边一样。
	MaxChatFile = 20 << 20
)

// Peer 是会话里的一个助手：哪台主机上的哪一种。Profile 非空是那个 Hermes 里的一个智能体，Name、Face 是它的名字和头像。
// Host 是主机的真名；Alias 是它的别名，只用来显示，只有会话列表里的带着。
type Peer struct {
	Instance string `json:"instance,omitempty"` // 仅发送本轮消息时由 Hostower 核实，用后移除。
	Host     string `json:"host"`
	Alias    string `json:"alias,omitempty"`
	Kind     string `json:"kind"`
	Profile  string `json:"profile,omitempty"`
	Name     string `json:"name,omitempty"`
	Face     string `json:"face,omitempty"`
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
	ProactiveID string `json:"proactive_id,omitempty"`
	Host        string `json:"host"`
	Alias       string `json:"alias,omitempty"` // 主机的别名，只用来显示
	Kind        string `json:"kind"`
	Profile     string `json:"profile,omitempty"` // Hermes 里的智能体
	Face        string `json:"face,omitempty"`
	Title       string `json:"title"`
	Name        string `json:"name"`
	Duty        string `json:"duty"`
	Container   bool   `json:"container"`
	Online      bool   `json:"online"`
	Lead        bool   `json:"lead"`     // 主 Agent
	CanWrite    bool   `json:"canWrite"` // 能不能放开改文件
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
	Last    string    `json:"last"` // 最后一句
}

// LinkReply 是一个助手对一条消息的回复。Asked 是它答的时候找过哪些队友（智能体的编号）。
type LinkReply struct {
	Host    string     `json:"host"`
	Kind    string     `json:"kind"`
	Profile string     `json:"profile,omitempty"`
	Request string     `json:"request"`
	State   string     `json:"state"`
	Text    string     `json:"text"`
	Start   *time.Time `json:"start,omitempty"`
	End     *time.Time `json:"end,omitempty"`
	Elapsed int64      `json:"elapsed,omitempty"` // 从 Start 起用了多少毫秒，还在答的算到读的这一刻；Hostower 不给，读到时算
	Files   []string   `json:"files"`
	Asked   []string   `json:"asked,omitempty"`
	// Switch 只有换了备用模型才有。
	Switch *LinkSwitch `json:"switch,omitempty"`
}

// LinkSwitch 说明一条回复不是用选定的模型答的：From 是选定的，Model 是最后答的那个备用模型。
// Why 是选定的那个为什么没用上：limit 限流或额度用完、busy 出错或过载、login 登录或 Key 用不了、missing 没有这个模型、net 连不上；空的是不知道。
type LinkSwitch struct {
	From     string `json:"from"`
	Model    string `json:"model"`
	Provider string `json:"provider,omitempty"`
	Why      string `json:"why,omitempty"`
}

// LinkTurn 是发出去的一条消息和各个助手的回复。Summary 表示这一条是让一个助手汇总上一条的几份回复；
// To 是群聊里点了名的那几个（Peer.Key），空的是都回答；Auto 是定时工作到点自动发的。
type LinkTurn struct {
	Proactive bool        `json:"proactive,omitempty"`
	At        time.Time   `json:"at"`
	Text      string      `json:"text"`
	Write     bool        `json:"write"`
	Provider  string      `json:"provider"`
	Model     string      `json:"model"`
	Effort    string      `json:"effort"`
	Summary   bool        `json:"summary"`
	To        []string    `json:"to,omitempty"`
	Auto      bool        `json:"auto,omitempty"`
	Replies   []LinkReply `json:"replies"`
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

// Busy 报告还有没有没答完的（等批准的也算）。
func (v *LinkChat) Busy() bool {
	for _, t := range v.Turns {
		for _, r := range t.Replies {
			if r.State == "pending" || r.State == "running" {
				return true
			}
		}
	}
	return false
}

// Stuck 报告最后一条是不是没做成：没有一个答出来的，而且不全是跳过、停下的。到点自己发的定时工作不算。
func (v *LinkChat) Stuck() bool {
	for i := len(v.Turns) - 1; i >= 0; i-- {
		if v.Turns[i].Auto {
			continue
		}
		bad := false
		for _, r := range v.Turns[i].Replies {
			switch r.State {
			case "ok":
				return false
			case "skipped", "cancelled":
			default:
				bad = true
			}
		}
		return bad
	}
	return false
}

// LinkMessage 是要发出去的一条消息。Chat 为空就新开一个会话，这时 Agents 是选的助手（Peer.Key）。
// To 是群聊里只要哪几个回答；空的是都回答。
type LinkMessage struct {
	ReplyTo       string   `json:"-"` // 只经请求头传递，不写入对话。
	ResourceTable bool     `json:"-"` // 只提示搜索结果格式，不请求回传实例。
	Chat          string   `json:"chat,omitempty"`
	Agents        []string `json:"agents,omitempty"`
	To            []string `json:"to,omitempty"`
	Text          string   `json:"text"`
	Write         bool     `json:"write"`
	Provider      string   `json:"provider,omitempty"`
	Model         string   `json:"model,omitempty"`
	Effort        string   `json:"effort,omitempty"`
}

// ErrNoLink 表示那边没有会话入口：版本太旧，或者这个地址不是 Hostower。
var ErrNoLink = &Error{http.StatusNotFound, "这个 Hostower 还没有会话接入，先把它升级到新版本"}

// LinkCan 是那边的版本让这里做什么：直接新建智能体、修改智能体、改会话和群的名字。
// LeadSet 是那边指定过主 Agent 没有（指定的那个可能不在名单里）；旧一点的版本不说，也不能让智能体当主 Agent。
type LinkCan struct {
	NewBots  bool  `json:"newBots"`
	EditBots bool  `json:"editBots"`
	Names    bool  `json:"names"`
	LeadSet  *bool `json:"leadSet"`
}

// ChatAgents 列出能选来聊天的助手，写好各自主机的别名。
func (c *Client) ChatAgents(ctx context.Context) ([]ChatAgent, LinkCan, error) {
	var out struct {
		Agents  []ChatAgent       `json:"agents"`
		Aliases map[string]string `json:"aliases"` // 主机的真名 → 别名，只有起过别名的
		LinkCan
	}
	err := c.link(ctx, http.MethodGet, "/agents", url.Values{"bots": {"1"}}, nil, &out)
	for i := range out.Agents {
		a := &out.Agents[i]
		a.Alias = cleanAlias(out.Aliases[a.Host])
	}
	return notNil(out.Agents), out.LinkCan, err
}

// ResourceTarget 是可接资源的容器版 Hermes 或其中已经建好的智能体。
type ResourceTarget struct {
	Host     string `json:"host"`
	Alias    string `json:"alias,omitempty"`
	Instance string `json:"instance"`
	Profile  string `json:"profile"`
	Name     string `json:"name"`
	Face     string `json:"face,omitempty"`
	Online   bool   `json:"online"`
	Binding  string `json:"-"` // 仅供后端核对，不随助手清单交给网页。
}

// ResourceTargets 保留 nil 和空数组的区别：老版本没有这份清单，新版本可能暂时没有实例。
func (c *Client) ResourceTargets(ctx context.Context) ([]ResourceTarget, error) {
	var out struct {
		Targets []struct {
			ResourceTarget
			Fingerprint string `json:"binding"`
		} `json:"resourceTargets"`
	}
	err := c.link(ctx, http.MethodGet, "/agents", url.Values{"bots": {"1"}, "resources": {"1"}}, nil, &out)
	if err != nil || out.Targets == nil {
		return nil, err
	}
	list := make([]ResourceTarget, len(out.Targets))
	for i, row := range out.Targets {
		list[i] = row.ResourceTarget
		list[i].Alias = cleanAlias(row.Alias)
		list[i].Binding = row.Fingerprint
	}
	return list, nil
}

// NewBot 是要新建的智能体，放进 Host 那台主机的容器版 Hermes 里。Retry 是上次没建成的那个的编号。
type NewBot struct {
	Host     string `json:"host"`
	Instance string `json:"instance,omitempty"`
	Name     string `json:"name"`
	Duty     string `json:"duty"`
	Persona  string `json:"persona"`
	Face     string `json:"face"`
	Retry    string `json:"retry,omitempty"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	Effort   string `json:"effort,omitempty"`
}

// BotJob 是一个智能体建得怎么样了。State：pending 等批准、running 正在做、ready 建好了、denied 没有批准、failed 没做成。
// Edit 只有建好了的才有，旧一点的 Hostower 也没有。
type BotJob struct {
	Host     string    `json:"host"`
	Instance string    `json:"instance,omitempty"`
	Kind     string    `json:"kind"`
	Profile  string    `json:"profile"`
	Name     string    `json:"name"`
	Face     string    `json:"face"`
	State    string    `json:"state"`
	Error    string    `json:"error,omitempty"`
	Wait     *LinkWait `json:"wait,omitempty"`
	Edit     *BotEdit  `json:"edit,omitempty"`
}

// ModelRef 是一个模型：哪个供应商的哪一个。
type ModelRef struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// BotTune 是单独给一个智能体选的默认模型和思考强度；空的是跟着 Hermes。
type BotTune struct {
	ModelRef
	Effort string `json:"effort"`
}

// BotFallback 是默认模型用不了时换哪几个。Mode：follow 跟着 Hermes、own 用 List（按顺序）、off 不用备用。
type BotFallback struct {
	Mode string     `json:"mode"`
	List []ModelRef `json:"list"`
}

// BotEdit 是一个智能体现在的内容，拿来修改。Hermes 是它所在的那个 Hermes 自己用的模型和备用模型，空的是 Hostower 还没读到。
// Odd、FallbackOdd 是另外有几个名字特殊的备用模型：只能用命令改，这里只显示有几个，修改时不交回去，Hostower 原样留着。
type BotEdit struct {
	Duty    string `json:"duty"`
	Persona string `json:"persona"`
	BotTune
	Fallback struct {
		BotFallback
		Odd int `json:"odd,omitempty"`
	} `json:"fallback"`
	Hermes *struct {
		ModelRef
		Fallback    []ModelRef `json:"fallback"`
		FallbackOdd int        `json:"fallbackOdd,omitempty"`
	} `json:"hermes"`
	MaxFallback int `json:"maxFallback"`
	// Job 是最近一次没做完、或者没做成的修改；做成了就没有。State 和 BotJob 的一样，没有 ready。
	Job *EditJob `json:"job,omitempty"`
}

// EditJob 是一次修改的进度。不是用这个令牌改的只有 State。
type EditJob struct {
	State string    `json:"state"`
	Error string    `json:"error,omitempty"`
	Wait  *LinkWait `json:"wait,omitempty"`
}

// BotChange 是要改的几项，没带的不动。Tune 三样一起换。
type BotChange struct {
	Name     *string      `json:"name,omitempty"`
	Duty     *string      `json:"duty,omitempty"`
	Persona  *string      `json:"persona,omitempty"`
	Face     *string      `json:"face,omitempty"`
	Tune     *BotTune     `json:"tune,omitempty"`
	Fallback *BotFallback `json:"fallback,omitempty"`
}

// CreateBot 新建一个智能体，立即返回；进度用 BotJob 查。
func (c *Client) CreateBot(ctx context.Context, b NewBot) (*BotJob, error) {
	return c.botJob(ctx, http.MethodPost, "/bots", b)
}

// BotJob 查新建、修改的进度；建好了的带着现在的内容。
func (c *Client) BotJob(ctx context.Context, host, profile string) (*BotJob, error) {
	return c.botJob(ctx, http.MethodGet, botPath(host, profile), nil)
}

// EditBot 修改一个智能体，立即返回；还没做完的在 Edit.Job 里，进度用 BotJob 查。
func (c *Client) EditBot(ctx context.Context, host, profile string, ch BotChange) (*BotJob, error) {
	return c.botJob(ctx, http.MethodPut, botPath(host, profile), ch)
}

func botPath(host, profile string) string {
	return "/bots/" + url.PathEscape(host) + "/" + url.PathEscape(profile)
}

func (c *Client) botJob(ctx context.Context, method, path string, body any) (*BotJob, error) {
	var out struct {
		Bot BotJob `json:"bot"`
	}
	if err := c.link(ctx, method, path, nil, body, &out); err != nil {
		return nil, err
	}
	if e := out.Bot.Edit; e != nil {
		e.Fallback.List = notNil(e.Fallback.List)
		if e.Hermes != nil {
			e.Hermes.Fallback = notNil(e.Hermes.Fallback)
		}
	}
	return &out.Bot, nil
}

// LinkHit 是在会话里找到的一处。Turn 是第几条，-1 是只有标题里有；Who 是哪个助手说的，空的是自己说的；N 是一共几处。
type LinkHit struct {
	LinkBrief
	Turn int    `json:"turn"`
	Who  string `json:"who"`
	Text string `json:"text"`
	N    int    `json:"n"`
}

// FindChats 在会话里找内容。
func (c *Client) FindChats(ctx context.Context, word string) ([]LinkHit, error) {
	var out struct {
		Chats []LinkHit `json:"chats"`
	}
	if err := c.link(ctx, http.MethodGet, "/chats/search", url.Values{"q": {word}}, nil, &out); err != nil {
		return nil, err
	}
	for i := range out.Chats {
		b := &out.Chats[i]
		b.Peers, b.Open = notNil(b.Peers), notNil(b.Open)
	}
	return notNil(out.Chats), nil
}

// LinkFile 是一个助手在某个会话的第几条里交出来的文件。
type LinkFile struct {
	Chat    string    `json:"chat"`
	Title   string    `json:"title"`
	Turn    int       `json:"turn"`
	At      time.Time `json:"at"`
	Host    string    `json:"host"`
	Kind    string    `json:"kind"`
	Profile string    `json:"profile,omitempty"`
	Path    string    `json:"path"`
}

// Library 列出这几个助手交出来的文件；给几个就是只看正好由它们组成的群聊。
func (c *Client) Library(ctx context.Context, peers []Peer) ([]LinkFile, error) {
	q := url.Values{}
	for _, p := range peers {
		q.Add("key", p.Key())
	}
	var out struct {
		Files []LinkFile `json:"files"`
	}
	err := c.link(ctx, http.MethodGet, "/library", q, nil, &out)
	return notNil(out.Files), err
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

// Chats 列出会话（写好各自主机的别名），和给群起过的名字：成员的 Key 排好序用 + 连起来 → 名字。
func (c *Client) Chats(ctx context.Context) ([]LinkBrief, map[string]string, error) {
	var out struct {
		Chats   []LinkBrief       `json:"chats"`
		Groups  map[string]string `json:"groups"`
		Aliases map[string]string `json:"aliases"` // 主机的真名 → 别名，只有起过别名的
	}
	if err := c.link(ctx, http.MethodGet, "/chats", nil, nil, &out); err != nil {
		return nil, nil, err
	}
	for i := range out.Chats {
		b := &out.Chats[i]
		b.Peers, b.Open = notNil(b.Peers), notNil(b.Open)
		for j := range b.Peers {
			b.Peers[j].Alias = cleanAlias(out.Aliases[b.Peers[j].Host])
		}
	}
	if out.Groups == nil {
		out.Groups = map[string]string{}
	}
	return notNil(out.Chats), out.Groups, nil
}

// Retitle 给一个会话改名，返回改成了什么。
func (c *Client) Retitle(ctx context.Context, id, title string) (string, error) {
	var out struct {
		Title string `json:"title"`
	}
	err := c.link(ctx, http.MethodPut, "/chats/"+url.PathEscape(id)+"/title", nil, map[string]any{"title": title}, &out)
	return out.Title, err
}

// NameGroup 给几个助手的群起名或改名；名字空的是回到写成员的名字。
func (c *Client) NameGroup(ctx context.Context, peers []Peer, name string) (string, error) {
	var out struct {
		Name string `json:"name"`
	}
	err := c.link(ctx, http.MethodPut, "/groups", nil, map[string]any{"peers": peers, "name": name}, &out)
	return out.Name, err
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
			r.Files, r.Elapsed = notNil(r.Files), 0
			if r.Start != nil {
				end := time.Now()
				if r.End != nil {
					end = *r.End
				}
				r.Elapsed = max(end.Sub(*r.Start).Milliseconds(), 1) // 刚开始的也算有数，0 是不知道
			}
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
	if m, ok := body.(LinkMessage); ok {
		if m.ReplyTo != "" {
			req.Header.Set("X-Aleph-Reply", m.ReplyTo)
		} else if m.ResourceTable {
			req.Header.Set("X-Aleph-Resource-Table", "1")
		}
	}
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
