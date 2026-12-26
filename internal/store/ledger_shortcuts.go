package store

import (
	"encoding/json"
	"regexp"
	"slices"
	"time"
)

// 快捷指令和账本共用一份加密文件。不在服务端打开链接，也不依据助手选择发起请求。
var shortcutKinds = []string{"bill", "chat", "today", "agenda", "notes", "bookmark", "files", "download", "idea", "diary", "parcel", "invoice"}
var shortcutURL = regexp.MustCompile(`^https://www[.]icloud[.]com/shortcuts/[0-9a-fA-F]{32}$`)

type ShortcutItem struct {
	Agent string `json:"agent"`
	Link  string `json:"link"`
}

// 部署禁用主机时不能返回保存在接收人里的面板地址、主机和实例名。
// 空串表示允许主助手接收，不能拿它替代被隐藏的接收人。
const hiddenShortcutAgent = `["hidden"]`

func (s *Store) visibleShortcutAgent(agent string) string {
	if agent != "" && s.HostsDisabled() {
		return hiddenShortcutAgent
	}
	return agent
}

func (s *Store) chosenShortcutAgent(agent, previous string) (string, error) {
	if agent == "" {
		return "", nil
	}
	if agent == hiddenShortcutAgent {
		// 在隐藏期间修改时区、统计周期等其他设置，仍保留原来的人。
		if previous != "" && s.HostsDisabled() {
			return previous, nil
		}
		return "", ErrLedgerConflict
	}
	if s.HostsDisabled() || !validShortcutAgent(agent) {
		return "", ErrLedgerInvalid
	}
	return agent, nil
}

func validShortcutAgent(agent string) bool {
	return agent == "" || len(agent) <= 2048 && (agent[0] == '{' || agent[0] == '[') && json.Valid([]byte(agent))
}

func (d *ledgerData) shortcut(id string) ShortcutItem {
	item := d.Shortcuts[id]
	if id == "bill" {
		item.Agent = d.Prefs.Agent
	}
	return item
}

func (s *Store) Shortcuts() (map[string]ShortcutItem, error) {
	s.ledger.mu.Lock()
	defer s.ledger.mu.Unlock()
	d, err := s.readLedger()
	if err != nil {
		return nil, err
	}
	out := make(map[string]ShortcutItem, len(shortcutKinds))
	for _, id := range shortcutKinds {
		item := d.shortcut(id)
		item.Agent = s.visibleShortcutAgent(item.Agent)
		out[id] = item
	}
	return out, nil
}

// UpdateShortcut 只改本次指定的字段，传空串表示清除。金融管家只在账本设置里保存一份。
func (s *Store) UpdateShortcut(id string, agent, link *string, onlyIfEmpty bool, now time.Time) error {
	if !slices.Contains(shortcutKinds, id) || agent == nil && link == nil ||
		link != nil && *link != "" && !shortcutURL.MatchString(*link) {
		return ErrLedgerInvalid
	}
	_, err := s.ledgerUpdate(now, false, func(d *ledgerData) (bool, error) {
		// 采纳建议到创建完成之间，其他设备可能已经设置了接收人。在同一个事务内核对。
		item := d.shortcut(id)
		if onlyIfEmpty && item.Agent != "" {
			return false, ErrLedgerConflict
		}
		before := item
		if agent != nil {
			chosen, err := s.chosenShortcutAgent(*agent, item.Agent)
			if err != nil {
				return false, err
			}
			item.Agent = chosen
		}
		if link != nil {
			item.Link = *link
		}
		if item == before {
			return false, nil
		}
		if id == "bill" {
			d.Prefs.Agent, item.Agent = item.Agent, ""
		}
		if item == (ShortcutItem{}) {
			delete(d.Shortcuts, id)
		} else {
			if d.Shortcuts == nil {
				d.Shortcuts = make(map[string]ShortcutItem)
			}
			d.Shortcuts[id] = item
		}
		return true, nil
	})
	return err
}
