package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// 小葵聊天一天花了多少，放在数据目录的 sunny.json 里：手机和电脑共用一份账，重启也不会清零。只记数，不记说了什么。

// spendMigrations 和设置的 migrations 一样：只在末尾追加。
var spendMigrations = []func(raw map[string]any){}

var spendVersion = len(spendMigrations) + 1

// Spend 是某一天的用量。Micro 是百万分之一元；Auto 是其中她主动开口花掉的那部分。
type Spend struct {
	Version   int    `json:"version"`
	Day       string `json:"day"`
	Calls     int    `json:"calls"`
	Tokens    int64  `json:"tokens"`
	Micro     int64  `json:"micro"`
	AutoCalls int    `json:"auto_calls"`
	Auto      int64  `json:"auto"`
}

// Spends 是打开的账。可以并发使用。
type Spends struct {
	path string
	mu   sync.Mutex
	s    Spend
}

// OpenSpends 打开数据目录里的账。
func OpenSpends(dir string) (*Spends, error) {
	d := &Spends{path: filepath.Join(dir, "sunny.json"), s: Spend{Version: spendVersion}}
	b, err := os.ReadFile(d.path)
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读小葵的用量：%w", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("小葵的用量文件损坏：%w", err)
	}
	v, _ := raw["version"].(float64)
	from := int(v)
	if from < 1 || from > spendVersion {
		return nil, fmt.Errorf("小葵的用量文件的版本是 %d，这个程序只认识到 %d", from, spendVersion)
	}
	for i := from; i < spendVersion; i++ {
		spendMigrations[i-1](raw)
	}
	raw["version"] = spendVersion
	b, _ = json.Marshal(raw)
	if err := json.Unmarshal(b, &d.s); err != nil {
		return nil, fmt.Errorf("小葵的用量文件损坏：%w", err)
	}
	return d, nil
}

// On 返回 day 这一天的用量（换了一天就从零开始）。
func (d *Spends) On(day string) Spend {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.s.Day != day {
		return Spend{Version: spendVersion, Day: day}
	}
	return d.s
}

// Add 记一次。auto 表示是她主动开口。
func (d *Spends) Add(day string, tokens, micro int64, auto bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.s.Day != day {
		d.s = Spend{Version: spendVersion, Day: day}
	}
	d.s.Calls++
	d.s.Tokens += tokens
	d.s.Micro += micro
	if auto {
		d.s.AutoCalls++
		d.s.Auto += micro
	}
	b, _ := json.MarshalIndent(d.s, "", "  ")
	return writeAtomic(d.path, b)
}
