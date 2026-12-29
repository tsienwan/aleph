package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"
	"unicode/utf8"
)

// 聊天记录单独放在数据目录的 chats.json 里，不和设置混在一起：设置要常常整份重写，聊天会越来越多。
// 只留最近的一些，免得文件越长越大。会话本身（Agent 的上下文）存在 Agent 那边，这里只是给页面看的记录。

const (
	MaxChats        = 200   // 最多留多少个会话
	MaxChatMessages = 200   // 每个会话最多留多少条消息
	MaxMessageRunes = 20000 // 每条消息最多留多少字
	MaxQueued       = 10    // 一个会话最多排多少条
)

// chatMigrations 和设置的 migrations 一样：只在末尾追加。
var chatMigrations = []func(raw map[string]any){
	// 1 → 2：原来的会话没有记下直连的 Hermes 地址。不能拿升级时的地址冒充原地址。
	func(raw map[string]any) {
		chats, _ := raw["chats"].([]any)
		for _, row := range chats {
			ch, _ := row.(map[string]any)
			delete(ch, "hermes_target")
		}
	},
	// 2 → 3：制作会话始终核对原助手。普通会话不受影响。
	func(raw map[string]any) {
		chats, _ := raw["chats"].([]any)
		for _, row := range chats {
			ch, _ := row.(map[string]any)
			delete(ch, "production_target")
			delete(ch, "production_request")
		}
	},
	// 3 → 4：只为本机确认过的多平台成稿记录共用设计。旧对话不能据标题推断同组。
	func(raw map[string]any) {
		chats, _ := raw["chats"].([]any)
		for _, row := range chats {
			ch, _ := row.(map[string]any)
			delete(ch, "production_group")
			delete(ch, "production_step")
		}
	},
}

var chatVersion = len(chatMigrations) + 1

// ToolUse 是 Agent 回答时用过的一个工具。
type ToolUse struct {
	ID       string  `json:"id"`
	Tool     string  `json:"tool"`
	Preview  string  `json:"preview,omitempty"`
	Result   string  `json:"result,omitempty"`
	Done     bool    `json:"done"`
	Error    bool    `json:"error,omitempty"`
	Duration float64 `json:"duration,omitempty"`
}

// SkillRef 只保留调用的标识和版本，避免把技能正文写入聊天记录。
type SkillRef struct {
	ID       string `json:"id"`
	Revision string `json:"revision,omitempty"`
}

// Message 是一条聊天消息。Role 是 user 或 assistant，Error 是这一轮失败的原因。
type Message struct {
	Proactive bool         `json:"proactive,omitempty"` // 助手主动联系，没对应的用户消息
	Run       string       `json:"run,omitempty"`       // 只在这一轮最后一条回答上标明，用来对齐下载卡片。
	ID        string       `json:"id,omitempty"`        // user 的这一条的编号，页面给的：没收到回应又发一次时，靠它认出已经收下了
	Role      string       `json:"role"`
	Text      string       `json:"text"`
	Think     string       `json:"think,omitempty"` // 模型给出的思考过程
	Tools     []ToolUse    `json:"tools,omitempty"`
	Files     []Attachment `json:"files,omitempty"` // 用户随消息发的图片和文件
	Made      []Made       `json:"made,omitempty"`  // Agent 在这条回答里交给你的文件
	Error     string       `json:"error,omitempty"`
	State     string       `json:"state,omitempty"` // assistant 的这一轮怎么结束的：completed、failed、cancelled
	Draft     string       `json:"draft,omitempty"` // user 的这一条要 Agent 写成哪个平台的发布草稿
	Skill     *SkillRef    `json:"skill,omitempty"`
	Took      int64        `json:"took,omitempty"`    // assistant 的这一轮用了多少毫秒，等你同意、等你回答的不算；以前的没有
	Thought   int64        `json:"thought,omitempty"` // 其中想了多少毫秒
	At        int64        `json:"at"`

	// 本机的单条消息归属摘要，不进页面和备份。缺失时不自动引用。
	ContactRef string `json:"contact_ref,omitempty"`
}

// Queued 是一条排着队的消息：上一条还没答完时发的，等它答完按顺序接着发。
type Queued struct {
	ID    string       `json:"id"` // 发出去以后就是那条消息的编号
	Text  string       `json:"text"`
	Files []Attachment `json:"files,omitempty"`
	Draft string       `json:"draft,omitempty"`
	Skill *SkillRef    `json:"skill,omitempty"`
	Model Pick         `json:"model"`          // 按下发送时选的，不跟着后来改的变
	Told  bool         `json:"told,omitempty"` // 已经用“现在就说”告诉它了，这一轮结束时记进会话，不再发
	At    int64        `json:"at"`
}

// Said 是它发出去以后记进会话的样子。
func (q Queued) Said(at int64) Message {
	return Message{ID: q.ID, Role: "user", Text: q.Text, Files: q.Files, Draft: q.Draft, Skill: q.Skill, At: at}
}

// Attachment 是聊天里的一个文件：用户随消息发的，或者从 Agent 那边取来的。内容放在数据目录的 attachments 下，按编号存。
type Attachment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// Made 是 Agent 在回答里交给你的一个文件。它原来在 Agent 那台机器上，取来以后 File 才有值。
type Made struct {
	Path  string      `json:"path"` // 在 Agent 那台机器上的位置
	Name  string      `json:"name"`
	File  *Attachment `json:"file,omitempty"`
	State string      `json:"state,omitempty"` // 没取来的原因：gone 不在了，big 太大，failed 没取成，denied 是不能取的地方；空的是还没取
}

// ProductionStep 只记录本步骤的上游和首次提交的需求。恢复时从实际对话核对每份回答。
type ProductionStep struct {
	Root     string `json:"root"`
	Parent   string `json:"parent,omitempty"`
	Stage    string `json:"stage"`
	Platform string `json:"platform,omitempty"`
	Channels string `json:"channels,omitempty"` // 只有首步记录平台列表和需求
	Brief    string `json:"brief,omitempty"`
	Notes    string `json:"notes,omitempty"`
	Started  int64  `json:"started"` // 同秒内的重做也须选中最后一次，不跟随后续对话更新
}

func (ch *Chat) cloneStep() {
	if ch.ProductionStep != nil {
		step := *ch.ProductionStep
		ch.ProductionStep = &step
	}
}

// Chat 是一个会话。Session 是 Agent 那边的会话编号，发消息时带上它，Agent 就记得前面说过什么。
type Chat struct {
	ID                string          `json:"id"`
	Agent             string          `json:"agent"`         // 哪个 Agent：hermes、openclaw 或 codex
	Bot               *Bot            `json:"bot,omitempty"` // 和 Hermes 里的哪个智能体聊；没有就是 Hermes 自己
	Session           string          `json:"session"`
	Title             string          `json:"title"`
	TitleBy           string          `json:"title_by,omitempty"` // 标题是谁起的：空是取的第一条消息，auto 是 Agent 起的，user 是你改的
	Created           int64           `json:"created"`
	Updated           int64           `json:"updated"`
	Model             Pick            `json:"model"` // 这个会话最近一次用的模型和思考强度
	Messages          []Message       `json:"messages"`
	Queue             []Queued        `json:"queue,omitempty"`             // 排着队、还没发的
	Remote            string          `json:"remote,omitempty"`            // Hermes 那边正在答的是哪一轮，知道它怎么结束的才清掉
	HermesTarget      string          `json:"hermes_target,omitempty"`     // 直连的地址、智能体和会话编号的摘要，防止切换实例后删错
	ProductionTarget  string          `json:"production_target,omitempty"` // 制作会话在本机核实的原助手
	ProductionStep    *ProductionStep `json:"production_step,omitempty"`
	ProductionGroup   string          `json:"production_group,omitempty"`   // 一次共用设计的对话号，用来归组同批成稿
	ProductionRequest string          `json:"production_request,omitempty"` // 首条消息可能被截短，去重须核对完整输入
}

// 备份只保留需要核实原助手的标记，恢复后不能把旧对话当作普通对话继续发。
func (ch *Chat) forgetProduction() {
	if ch.ProductionTarget != "" {
		ch.ProductionTarget = "unverified"
	}
	ch.ProductionRequest, ch.ProductionGroup = "", ""
	ch.ProductionStep = nil
}

// ClearContactRefs 只在页面、备份的副本上去掉本机的自动引用凭据。
func (ch *Chat) ClearContactRefs() {
	for i := range ch.Messages {
		ch.Messages[i].ContactRef = ""
	}
}

// Waiting 是还要发出去的那几条，不算已经告诉它了的。
func (ch *Chat) Waiting() []Queued {
	return slices.DeleteFunc(slices.Clone(ch.Queue), func(q Queued) bool { return q.Told })
}

// Bot 是 Hermes 里的一个智能体（在 Hostower 里建的）。Profile 是它在 Hermes 里的编号；
// 名字和头像是开始聊的时候的样子，连不上 Hostower、或者它已经删掉时还认得出是谁。
type Bot struct {
	Profile string `json:"profile"`
	Name    string `json:"name"`
	Face    string `json:"face,omitempty"`
}

var (
	profileRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	faceRe    = regexp.MustCompile(`^[a-z]{1,12}\.[a-z]{1,12}$`)
)

// OkProfile 判断智能体的编号能不能放进地址里；default 是 Hermes 自己，不算智能体。
func OkProfile(s string) bool { return s != "default" && profileRe.MatchString(s) }

// Ok 判断页面交来的智能体合不合规矩。
func (b *Bot) Ok() bool {
	return OkProfile(b.Profile) && b.Name != "" && utf8.RuneCountInString(b.Name) <= 80 && (b.Face == "" || faceRe.MatchString(b.Face))
}

// ID 是智能体的编号，不是智能体就是空的。
func (b *Bot) ID() string {
	if b == nil {
		return ""
	}
	return b.Profile
}

// Pick 是发消息时选的模型。都为空时用 Agent 自己的默认。
type Pick struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	Effort   string `json:"effort,omitempty"` // 思考强度
}

type chatFile struct {
	Version int    `json:"version"`
	Chats   []Chat `json:"chats"` // 最近更新的在前
}

// Chats 是打开的聊天记录。可以并发使用。
type Chats struct {
	path string
	mu   sync.Mutex
	f    chatFile
	rev  int64
}

// OpenChats 打开数据目录里的聊天记录。
func OpenChats(dir string) (*Chats, error) {
	c := &Chats{path: filepath.Join(dir, "chats.json"), rev: time.Now().UnixMilli(), f: chatFile{Version: chatVersion, Chats: []Chat{}}}
	b, err := os.ReadFile(c.path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读聊天记录：%w", err)
	}
	if _, err := upgrade(b, "聊天记录", chatMigrations, &c.f); err != nil {
		return nil, err
	}
	if c.f.Chats == nil {
		c.f.Chats = []Chat{}
	}
	return c, nil
}

func cloneChat(ch Chat) Chat {
	ch.cloneStep()
	ch.Messages = slices.Clone(ch.Messages)
	for i := range ch.Messages {
		ch.Messages[i].Tools = slices.Clone(ch.Messages[i].Tools)
		ch.Messages[i].Files = slices.Clone(ch.Messages[i].Files)
		ch.Messages[i].Made = slices.Clone(ch.Messages[i].Made)
	}
	ch.Queue = slices.Clone(ch.Queue)
	for i := range ch.Queue {
		ch.Queue[i].Files = slices.Clone(ch.Queue[i].Files)
	}
	return ch
}

// List 返回所有会话（不带消息），最近更新的在前。
func (c *Chats) List() []Chat {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Chat, 0, len(c.f.Chats))
	for _, ch := range c.f.Chats {
		ch.Messages = nil
		ch.cloneStep()
		out = append(out, ch)
	}
	return out
}

// Last 返回每个会话的最后一条消息，按会话编号。
func (c *Chats) Last() map[string]Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]Message, len(c.f.Chats))
	for _, ch := range c.f.Chats {
		if n := len(ch.Messages); n > 0 {
			out[ch.ID] = ch.Messages[n-1]
		}
	}
	return out
}

// Get 返回一个会话的副本。
func (c *Chats) Get(id string) (Chat, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ch := range c.f.Chats {
		if ch.ID == id {
			return cloneChat(ch), true
		}
	}
	return Chat{}, false
}

// ErrNoChat 表示没有这个会话。
var ErrNoChat = errors.New("没有这个会话")

// Put 新建或替换一个会话，并把它挪到最前面；超出上限的旧会话和旧消息丢掉。写盘失败时内存不变。
func (c *Chats) Put(ch Chat) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch = cloneChat(ch)
	// 标题另有 SetTitle 改：拿着旧副本写回来时不要把新标题盖掉
	for _, x := range c.f.Chats {
		if x.ID == ch.ID && x.TitleBy != "" && (ch.TitleBy == "" || x.TitleBy == "user") {
			ch.Title, ch.TitleBy = x.Title, x.TitleBy
		}
		if x.ID == ch.ID {
			keepMade(ch.Messages, x.Messages)
		}
	}
	trimChat(&ch)
	next := []Chat{ch}
	for _, x := range c.f.Chats {
		if x.ID != ch.ID {
			next = append(next, x)
		}
	}
	if len(next) > MaxChats {
		next = next[:MaxChats]
	}
	return c.save(next)
}

// trimChat 丢掉超出上限的旧消息，剪短太长的。
func trimChat(ch *Chat) {
	if n := len(ch.Messages); n > MaxChatMessages {
		ch.Messages = ch.Messages[n-MaxChatMessages:]
	}
	for i := range ch.Messages {
		if r := []rune(ch.Messages[i].Text); len(r) > MaxMessageRunes {
			ch.Messages[i].Text = string(r[:MaxMessageRunes]) + "…"
		}
	}
}

// Edit 改一个会话，返回改完的样子：读、改、存在同一把锁里做，别处同时改的不会互相盖掉。
// fn 返回错误时什么都不改；改了 Updated 的挪到最前面。
func (c *Chats) Edit(id string, fn func(*Chat) error) (Chat, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.f.Chats, func(x Chat) bool { return x.ID == id })
	if i < 0 {
		return Chat{}, ErrNoChat
	}
	ch := cloneChat(c.f.Chats[i])
	if err := fn(&ch); err != nil {
		return Chat{}, err
	}
	trimChat(&ch)
	next := slices.Clone(c.f.Chats)
	next[i] = ch
	if ch.Updated != c.f.Chats[i].Updated {
		next = slices.Insert(slices.Delete(next, i, i+1), 0, ch)
	}
	if err := c.save(next); err != nil {
		return Chat{}, err
	}
	return cloneChat(ch), nil
}

// Heard 找编号是 key 的那条消息在哪个会话里，不管已经发了还是在排队；没有时返回空。
func (c *Chats) Heard(key string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ch := range c.f.Chats {
		if slices.ContainsFunc(ch.Messages, func(m Message) bool { return m.ID == key }) ||
			slices.ContainsFunc(ch.Queue, func(q Queued) bool { return q.ID == key }) {
			return ch.ID
		}
	}
	return ""
}

// SetTitle 改会话的标题，不改它在列表里的位置。by 是 auto 时，你已经改过的标题不动（返回 false）。
func (c *Chats) SetTitle(id, title, by string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := slices.Clone(c.f.Chats)
	for i := range next {
		if next[i].ID != id {
			continue
		}
		if by == "auto" && next[i].TitleBy == "user" {
			return false, nil
		}
		next[i].Title, next[i].TitleBy = title, by
		return true, c.save(next)
	}
	return false, ErrNoChat
}

// SetMade 记下一条回答里的文件取来了没有（按路径对应），不改会话在列表里的位置。at 是那条回答的时间。
func (c *Chats) SetMade(id string, at int64, list []Made) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := slices.Clone(c.f.Chats)
	for i := range next {
		if next[i].ID != id {
			continue
		}
		ch := cloneChat(next[i])
		found := false
		for j := range ch.Messages {
			m := &ch.Messages[j]
			if m.At != at || m.Role != "assistant" {
				continue
			}
			for k := range m.Made {
				if n := slices.IndexFunc(list, func(x Made) bool { return x.Path == m.Made[k].Path }); n >= 0 {
					m.Made[k], found = list[n], true
				}
			}
		}
		if !found {
			return ErrNoChat
		}
		next[i] = ch
		return c.save(next)
	}
	return ErrNoChat
}

// keepMade 把 now 里已经取来的文件带到 next 里：发下一条消息时手里拿的可能是取来之前的旧副本。
func keepMade(next, now []Message) {
	for i := range next {
		for j := range next[i].Made {
			m := &next[i].Made[j]
			if m.File != nil {
				continue
			}
			for _, x := range now {
				if x.At != next[i].At || x.Role != next[i].Role {
					continue
				}
				if n := slices.IndexFunc(x.Made, func(y Made) bool { return y.Path == m.Path }); n >= 0 {
					*m = x.Made[n]
				}
			}
		}
	}
}

// Delete 删掉一个会话。
func (c *Chats) Delete(id string) error {
	return c.deleteChat(id, nil)
}

// DeleteSame 等待远端删除时可能恢复了备份，不能把后来换进来的话题也删掉。
func (c *Chats) DeleteSame(ch Chat) error {
	return c.deleteChat(ch.ID, &ch)
}

func (c *Chats) deleteChat(id string, want *Chat) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, x := range c.f.Chats {
		if x.ID != id {
			continue
		}
		if want != nil && (x.Agent != want.Agent || x.Bot.ID() != want.Bot.ID() || x.Session != want.Session ||
			x.ProductionTarget != want.ProductionTarget || x.ProductionRequest != want.ProductionRequest || x.ProductionGroup != want.ProductionGroup ||
			x.HermesTarget != want.HermesTarget || x.Created != want.Created || x.Updated != want.Updated) {
			return ErrNoChat
		}
		return c.save(slices.Delete(slices.Clone(c.f.Chats), i, i+1))
	}
	return ErrNoChat
}

func (c *Chats) save(list []Chat) error {
	f := chatFile{Version: chatVersion, Chats: list}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := writeAtomic(c.path, b); err != nil {
		return fmt.Errorf("写聊天记录：%w", err)
	}
	c.f = f
	c.rev++
	return nil
}

// Rev 越大说明记录越新，每存一次加一；从打开时的时间数起，重启以后也比之前的大。
func (c *Chats) Rev() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rev
}

// Files 返回所有会话里还用着的附件编号。
func (c *Chats) Files() map[string]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]bool{}
	markFiles(c.f.Chats, out)
	return out
}

func markFiles(list []Chat, out map[string]bool) {
	for _, ch := range list {
		for _, m := range ch.Messages {
			for _, f := range m.Files {
				out[f.ID] = true
			}
			for _, f := range m.Made {
				if f.File != nil {
					out[f.File.ID] = true
				}
			}
		}
		for _, q := range ch.Queue {
			for _, f := range q.Files {
				out[f.ID] = true
			}
		}
	}
}

// Dir 是聊天记录所在的数据目录。
func (c *Chats) Dir() string { return filepath.Dir(c.path) }
