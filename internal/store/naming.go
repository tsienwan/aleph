package store

import (
	"errors"
	"maps"
	"time"
)

// Correction 仅保存用户确认过的作品信息和最外层目录的命名偏好，不存路径、季集、卷话或下载链接。
type Correction struct {
	Title       string `json:"title"`
	Year        int    `json:"year,omitempty"`
	FolderStyle string `json:"folder_style,omitempty"`
	Author      string `json:"author,omitempty"`
	Source      string `json:"source,omitempty"`
	ID          string `json:"id,omitempty"`
	Revision    string `json:"revision"`
	At          int64  `json:"at"`
}

// ValidFolderStyle 只控制目录显示，不能为了省略目录年份删掉资料年份。缺省为自动。
func ValidFolderStyle(style string, year int) bool {
	return style == "" || style == "title" || style == "year" && year >= 1900 && year <= 2099
}

func (n *News) Correction(key string) Correction {
	if n == nil || key == "" {
		return Correction{}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	c := n.s.Corrections[key]
	if !ValidFolderStyle(c.FolderStyle, c.Year) {
		c.FolderStyle = ""
	}
	return c
}

// Correct 只改预览过的版本，避免过期弹窗把其他设备刚改的名字撤销。空名字表示撤销。
func (n *News) Correct(key, revision string, change Correction) (bool, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	before := n.s.Corrections
	if key == "" || before[key].Revision != revision {
		return false, nil
	}
	if !ValidFolderStyle(change.FolderStyle, change.Year) || change.Title == "" && change.FolderStyle != "" {
		return false, errors.New("作品目录的命名方式无效")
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
