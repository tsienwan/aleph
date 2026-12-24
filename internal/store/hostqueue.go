package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// 经 Hostower 的会话存在 Hostower，那边一次只收一条；还在回答时发的先排在这里，数据目录的 hostqueue.json。
// 直接连着的 Agent 排队的消息在会话自己里面（Chat.Queue）。

// hostQueueMigrations 和设置的 migrations 一样：只在末尾追加。
var hostQueueMigrations = []func(raw map[string]any){}

var hostQueueVersion = len(hostQueueMigrations) + 1

// HostQueued 是排着的一条，发的时候选了什么都记着。To 是群聊里点了名的那几个，写法见 hostower.Peer.Key。
type HostQueued struct {
	ID       string   `json:"id"`
	Text     string   `json:"text"`
	Write    bool     `json:"write,omitempty"`
	Provider string   `json:"provider,omitempty"`
	Model    string   `json:"model,omitempty"`
	Effort   string   `json:"effort,omitempty"`
	To       []string `json:"to,omitempty"`
	At       int64    `json:"at"`
}

type hostQueueFile struct {
	Version int                     `json:"version"`
	URL     string                  `json:"url"`   // 是哪个 Hostower 的；换了一个，这些就都不算了
	Chats   map[string][]HostQueued `json:"chats"` // 会话编号 → 排着的几条
}

// HostQueue 是打开的队伍。可以并发使用。
type HostQueue struct {
	path string
	mu   sync.Mutex
	f    hostQueueFile
}

// OpenHostQueue 打开数据目录里的队伍。
func OpenHostQueue(dir string) (*HostQueue, error) {
	q := &HostQueue{path: filepath.Join(dir, "hostqueue.json")}
	b, err := os.ReadFile(q.path)
	if errors.Is(err, os.ErrNotExist) {
		return q, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读排队的消息：%w", err)
	}
	if _, err := upgrade(b, "排队的消息", hostQueueMigrations, &q.f); err != nil {
		return nil, err
	}
	return q, nil
}

// List 是 url 那个 Hostower 的一个会话里排着的几条，先发的在前。
func (q *HostQueue) List(url, chat string) []HostQueued {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.f.URL != url {
		return nil
	}
	return slices.Clone(q.f.Chats[chat])
}

// Edit 改一个会话里排着的几条，空了就不留。写盘失败时内存不变。
func (q *HostQueue) Edit(url, chat string, fn func([]HostQueued) []HostQueued) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	f := hostQueueFile{Version: hostQueueVersion, URL: url, Chats: map[string][]HostQueued{}}
	if q.f.URL == url {
		maps.Copy(f.Chats, q.f.Chats)
	}
	if list := fn(slices.Clone(f.Chats[chat])); len(list) > 0 {
		f.Chats[chat] = list
	} else {
		delete(f.Chats, chat)
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := writeAtomic(q.path, b); err != nil {
		return fmt.Errorf("写排队的消息：%w", err)
	}
	q.f = f
	return nil
}
