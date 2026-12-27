package store

import (
	"maps"
	"time"
)

// Correction 仅保存用户确认过的作品信息。季集、卷话、下载链接和目录不属于作品名。
type Correction struct {
	Title    string `json:"title"`
	Year     int    `json:"year,omitempty"`
	Author   string `json:"author,omitempty"`
	Source   string `json:"source,omitempty"`
	ID       string `json:"id,omitempty"`
	Revision string `json:"revision"`
	At       int64  `json:"at"`
}

func (n *News) Correction(key string) Correction {
	if n == nil || key == "" {
		return Correction{}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.s.Corrections[key]
}

// Correct 只改预览过的版本，避免过期弹窗把其他设备刚改的名字撤销。空名字表示撤销。
func (n *News) Correct(key, revision string, change Correction) (bool, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	before := n.s.Corrections
	if key == "" || before[key].Revision != revision {
		return false, nil
	}
	next := make(map[string]Correction, len(before)+1)
	maps.Copy(next, before)
	if change.Title == "" {
		delete(next, key)
	} else {
		change.At, change.Revision = time.Now().UnixNano(), NewID()
		next[key] = change
		if len(next) > 1000 {
			oldest := ""
			for k, v := range next {
				if k != key && (oldest == "" || v.At < next[oldest].At) {
					oldest = k
				}
			}
			delete(next, oldest)
		}
	}
	n.s.Corrections = next
	if err := n.save(); err != nil {
		n.s.Corrections = before
		return false, err
	}
	return true, nil
}
