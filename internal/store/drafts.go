package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// 发布草稿放在数据目录的 drafts.json 里。草稿是 Agent 写好、等你确认之后才交回给它发布的内容（小红书笔记、抖音文案这类）。

const MaxDrafts = 200 // 最多留多少份草稿，多了先丢最早的已发布的，再丢最早的

// draftMigrations 和设置的 migrations 一样：只在末尾追加。
var draftMigrations = []func(raw map[string]any){
	// 1 → 2：旧作品各自独立，不按标题或平台自动归组。
	func(raw map[string]any) {
		drafts, _ := raw["drafts"].([]any)
		for _, row := range drafts {
			d, _ := row.(map[string]any)
			delete(d, "group")
		}
	},
	// 2 → 3：旧稿没有浏览器投稿记录。升级不会重新排队，也不会改变已发布的稿件。
	func(raw map[string]any) {
		drafts, _ := raw["drafts"].([]any)
		for _, row := range drafts {
			d, _ := row.(map[string]any)
			delete(d, "delivery")
		}
	},
}

var draftVersion = len(draftMigrations) + 1

// CreatorAccount 只记用途和核对过的创作页昵称。平台登录状态留在独立浏览器目录。
type CreatorAccount struct {
	ID       string `json:"id"`
	Platform string `json:"platform"`
	Alias    string `json:"alias"`
	Focus    string `json:"focus,omitempty"`
	Identity string `json:"identity,omitempty"`
	Ver      string `json:"ver"`
	Primary  bool   `json:"primary,omitempty"` // 复用首次添加账号前的平台登录目录
}

// DraftDelivery 留下本次核对过的账号和实际简介，不保存平台凭据或文件路径。
type DraftDelivery struct {
	Profile  string `json:"profile,omitempty"`
	Alias    string `json:"alias,omitempty"`
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Caption  string `json:"caption"`
	Count    int    `json:"count"`
	Result   string `json:"result"`
}

// Draft 的 submitting 状态也用于中断后待核对的作品。没有平台回执时不能据此自动重试。
type Draft struct {
	Delivery  *DraftDelivery `json:"delivery,omitempty"`
	ID        string         `json:"id"`
	Chat      string         `json:"chat"`            // 从哪个对话来的，确认之后交回给这个对话
	Group     string         `json:"group,omitempty"` // 多平台共用设计，单个平台的作品为空
	Platform  string         `json:"platform"`        // 内置平台标识，或 post:名称、video:名称
	Title     string         `json:"title"`
	Body      string         `json:"body"`
	Tags      []string       `json:"tags"`
	Images    []string       `json:"images"`
	Status    string         `json:"status"`
	Link      string         `json:"link,omitempty"` // 发好之后的链接
	Sum       string         `json:"sum"`            // 存下时的内容指纹：同一张卡片点两次只存一份
	Ver       string         `json:"ver"`            // 变更版本：保存、确认和标记发布后都会更新
	Created   int64          `json:"created"`
	Updated   int64          `json:"updated"`
	Confirmed int64          `json:"confirmed,omitempty"`
}

type draftFile struct {
	Version int     `json:"version"`
	Drafts  []Draft `json:"drafts"` // 最近改过的在前
}

// Drafts 是打开的草稿。可以并发使用。
type Drafts struct {
	path string
	mu   sync.Mutex
	f    draftFile
}

// ErrNoDraft 表示没有这份草稿。
var ErrNoDraft = errors.New("没有这份草稿")

// OpenDrafts 打开数据目录里的草稿。
func OpenDrafts(dir string) (*Drafts, error) {
	d := &Drafts{path: filepath.Join(dir, "drafts.json"), f: draftFile{Version: draftVersion, Drafts: []Draft{}}}
	b, err := os.ReadFile(d.path)
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读草稿：%w", err)
	}
	if _, err := upgrade(b, "草稿文件", draftMigrations, &d.f); err != nil {
		return nil, err
	}
	if d.f.Drafts == nil {
		d.f.Drafts = []Draft{}
	}
	return d, nil
}

func cloneDraft(d Draft) Draft {
	if d.Delivery != nil {
		v := *d.Delivery
		d.Delivery = &v
	}
	d.Tags = slices.Clone(d.Tags)
	d.Images = slices.Clone(d.Images)
	return d
}

// List 返回所有草稿，最近改过的在前。
func (s *Drafts) List() []Draft {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Draft, 0, len(s.f.Drafts))
	for _, d := range s.f.Drafts {
		out = append(out, cloneDraft(d))
	}
	return out
}

// Get 返回一份草稿的副本。
func (s *Drafts) Get(id string) (Draft, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.f.Drafts {
		if d.ID == id {
			return cloneDraft(d), true
		}
	}
	return Draft{}, false
}

// BySum 找同一个对话里内容指纹一样的草稿。
func (s *Drafts) BySum(chat, sum string) (Draft, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.f.Drafts {
		if d.Chat == chat && d.Sum == sum {
			return cloneDraft(d), true
		}
	}
	return Draft{}, false
}

// Put 新建或替换一份草稿，并把它挪到最前面。写盘失败时内存不变。
func (s *Drafts) Put(d Draft) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := []Draft{cloneDraft(d)}
	for _, x := range s.f.Drafts {
		if x.ID != d.ID {
			next = append(next, x)
		}
	}
	for len(next) > MaxDrafts {
		// 先丢已发布的，待核对的投稿不能因新增作品丢掉防重记录。
		i := -1
		for j := len(next) - 1; j > 0; j-- {
			if i < 0 && next[j].Status != "submitting" {
				i = j
			}
			if next[j].Status == "published" {
				i = j
				break
			}
		}
		if i < 0 {
			return errors.New("请先核对尚未完成的投稿")
		}
		next = slices.Delete(next, i, i+1)
	}
	return s.save(next)
}

// Delete 删掉一份草稿。
func (s *Drafts) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(s.f.Drafts), func(x Draft) bool { return x.ID == id })
	if len(next) == len(s.f.Drafts) {
		return ErrNoDraft
	}
	return s.save(next)
}

func (s *Drafts) save(list []Draft) error {
	f := draftFile{Version: draftVersion, Drafts: list}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := writeAtomic(s.path, b); err != nil {
		return fmt.Errorf("写草稿：%w", err)
	}
	s.f = f
	return nil
}
