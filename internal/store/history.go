package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// 足迹：每天看了多久、看过哪些作品、哪天看完的。放在数据目录的 history.json 里。
// 和“看到哪里了”（State.Progress）分开存：进度换了一部就往后挤，足迹是留着回头看的。

const (
	maxDays  = 800  // 最多留多少天
	maxSeen  = 2000 // 最多留多少部作品
	histLazy = 20 * time.Second
)

// historyMigrations 和设置的 migrations 一样：只在末尾追加。
var historyMigrations = []func(raw map[string]any){}

var historyVersion = len(historyMigrations) + 1

// Day 是一天里各看了多少秒。
type Day struct {
	Video int64 `json:"video,omitempty"`
	Comic int64 `json:"comic,omitempty"`
	Novel int64 `json:"novel,omitempty"`
}

// Seen 是看过的一部作品。Done 是整部看完的时间，没看完是 0；再看一遍不会清掉。
type Seen struct {
	Kind  string `json:"kind"`
	Dir   string `json:"dir"`
	Name  string `json:"name"`
	First int64  `json:"first"`
	Last  int64  `json:"last"`
	Secs  int64  `json:"secs"`
	Done  int64  `json:"done,omitempty"`
}

type historyState struct {
	Version int            `json:"version"`
	Paused  bool           `json:"paused,omitempty"`
	Days    map[string]Day `json:"days"`  // 按看的人那边的日期，例如 2026-12-23
	Works   []Seen         `json:"works"` // 最近看的在前
}

// History 是打开的足迹。可以并发使用。
type History struct {
	path  string
	mu    sync.Mutex
	s     historyState
	timer *time.Timer // 攒一会儿再写盘：看片时几秒就报一次进度
}

func (s *historyState) fill() {
	s.Version = historyVersion
	if s.Days == nil {
		s.Days = map[string]Day{}
	}
	if s.Works == nil {
		s.Works = []Seen{}
	}
}

// OpenHistory 打开数据目录里的足迹。
func OpenHistory(dir string) (*History, error) {
	h := &History{path: filepath.Join(dir, "history.json")}
	b, err := os.ReadFile(h.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读足迹：%w", err)
	}
	if err == nil {
		if _, err := upgrade(b, "足迹", historyMigrations, &h.s); err != nil {
			return nil, err
		}
	}
	h.s.fill()
	return h, nil
}

// Add 记下看了一部作品 secs 秒，day 是看的人那边的日期；done 表示整部看完了。
func (h *History) Add(kind, dir, name, day string, secs int64, done bool, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.s.Paused {
		return
	}
	if secs > 0 {
		d := h.s.Days[day]
		switch kind {
		case "video":
			d.Video += secs
		case "comic":
			d.Comic += secs
		case "novel":
			d.Novel += secs
		}
		h.s.Days[day] = d
		for len(h.s.Days) > maxDays {
			oldest := day
			for k := range h.s.Days {
				oldest = min(oldest, k)
			}
			delete(h.s.Days, oldest)
		}
	}
	w := Seen{Kind: kind, Dir: dir, Name: name, First: now.Unix()}
	if i := slices.IndexFunc(h.s.Works, func(x Seen) bool { return x.Kind == kind && x.Dir == dir && x.Name == name }); i >= 0 {
		w = h.s.Works[i]
		h.s.Works = slices.Delete(h.s.Works, i, i+1)
	}
	w.First, w.Last = min(w.First, now.Unix()), max(w.Last, now.Unix()) // 断网时看的是晚点补报的，now 可能比别的早
	w.Secs += secs
	if done && w.Done == 0 {
		w.Done = now.Unix()
	}
	at := slices.IndexFunc(h.s.Works, func(x Seen) bool { return x.Last <= w.Last })
	if at < 0 {
		at = len(h.s.Works)
	}
	h.s.Works = slices.Insert(h.s.Works, at, w)
	if len(h.s.Works) > maxSeen {
		h.s.Works = h.s.Works[:maxSeen]
	}
	if h.timer == nil {
		h.timer = time.AfterFunc(histLazy, h.flush)
	}
}

func (h *History) flush() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.save(); err != nil {
		log.Printf("写足迹：%v", err)
	}
}

// save 写盘；调用方拿着锁。
func (h *History) save() error {
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	b, err := json.Marshal(h.s)
	if err != nil {
		return err
	}
	return writeAtomic(h.path, b)
}

// View 返回全部足迹的副本。
func (h *History) View() (days map[string]Day, works []Seen, paused bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	days = make(map[string]Day, len(h.s.Days))
	for k, v := range h.s.Days {
		days[k] = v
	}
	return days, slices.Clone(h.s.Works), h.s.Paused
}

// Pause 停下或继续记。
func (h *History) Pause(v bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.s.Paused = v
	return h.save()
}

// Forget 删掉一部作品的足迹；每天的时长不变，那里面没有写看的是什么。
func (h *History) Forget(kind, dir, name string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.s.Works = slices.DeleteFunc(h.s.Works, func(x Seen) bool { return x.Kind == kind && x.Dir == dir && x.Name == name })
	return h.save()
}

// Clear 全部清空。
func (h *History) Clear() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.s.Days, h.s.Works = map[string]Day{}, []Seen{}
	return h.save()
}

// Renamed 在 dir 里的 old 改名成 name 以后，把它的足迹换到新名字上。
func (h *History) Renamed(dir, old, name string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	hit := false
	for i := range h.s.Works {
		if w := &h.s.Works[i]; w.Dir == dir && w.Name == old {
			w.Name, hit = name, true
		}
	}
	if !hit {
		return nil
	}
	return h.save()
}
