package server

import (
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/publisher"
	"github.com/tsienwan/aleph/internal/store"
)

// 未配置账号时可直接使用当前登录。配置后必须指明本平台的账号，不能默认挑第一项。
func creatorTarget(accounts []store.CreatorAccount, platform, id string) (store.CreatorAccount, bool) {
	found := false
	for _, a := range accounts {
		if a.Platform != platform {
			continue
		}
		found = true
		if a.ID == id && id != "" {
			return a, true
		}
	}
	return store.CreatorAccount{}, !found && id == ""
}

func browserSlot(a store.CreatorAccount) string {
	if a.Primary {
		return ""
	}
	return a.ID
}

func creatorText(s string, limit int) bool {
	return utf8.RuneCountInString(s) <= limit && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
	})
}

func accountConflict(w http.ResponseWriter) {
	writeErr(w, 409, "creator_account_changed", "发布账号已变化，请重新选择并核对登录账号。")
}

type creatorAccountIn struct {
	Action   string `json:"action"`
	ID       string `json:"id"`
	Platform string `json:"platform"`
	Ver      string `json:"ver"`
	Alias    string `json:"alias"`
	Focus    string `json:"focus"`
	Provider string `json:"provider"`
	Identity string `json:"identity"`
}

func (c *chat) creatorAccount(w http.ResponseWriter, r *http.Request) {
	var in creatorAccountIn
	if !readJSON(w, r, &in) {
		return
	}
	in.Alias = strings.TrimSpace(in.Alias)
	in.Focus = strings.TrimSpace(in.Focus)
	_, known := draftPlatforms[in.Platform]
	if !known || in.Platform == "other" ||
		(in.Action != "save" && in.Action != "remove" && in.Action != "bind") ||
		in.Action == "save" && (in.Alias == "" || !creatorText(in.Alias, 32) || !creatorText(in.Focus, 120)) ||
		in.Action == "bind" && (publisher.Sites[in.Platform] == "" || !publisher.ValidAccount(in.Identity) || !creatorText(in.Identity, 64) || (in.Provider != "vps" && in.Provider != "chrome")) {
		writeErr(w, 400, "bad_creator_account", "请检查平台、账号名称和内容方向。")
		return
	}
	c.browserMu.Lock()
	defer c.browserMu.Unlock()
	// 和开始投稿共用同一把锁，检查完不允许中途换号。
	c.draftMu.Lock()
	busy := false
	for _, job := range c.publications {
		if job.post.Platform == in.Platform {
			busy = true
			break
		}
	}
	c.draftMu.Unlock()
	if busy {
		publicationBusy(w)
		return
	}
	accounts := c.o.Store.Get().CreatorAccounts
	idx := slices.IndexFunc(accounts, func(row store.CreatorAccount) bool { return row.ID == in.ID })
	add := in.Action == "save" && in.ID == "" && in.Ver == ""
	var a store.CreatorAccount
	if add {
		a = store.CreatorAccount{ID: randomID("acct_"), Platform: in.Platform, Primary: !slices.ContainsFunc(accounts, func(x store.CreatorAccount) bool { return x.Platform == in.Platform })}
		if len(accounts) >= 128 {
			writeErr(w, 400, "creator_limit", "发布账号已达上限，请先移除不再使用的账号。")
			return
		}
	} else {
		if idx < 0 || accounts[idx].Ver != in.Ver || accounts[idx].Platform != in.Platform {
			accountConflict(w)
			return
		}
		a = accounts[idx]
	}
	switch in.Action {
	case "save":
		a.Alias, a.Focus = in.Alias, in.Focus
	case "bind":
		// 已关联的账号不能被一次新登录悄悄替换。更换身份要新建账号。
		if a.Identity != "" && a.Identity != in.Identity {
			accountConflict(w)
			return
		}
		if in.Provider == "vps" {
			reply, err := publisher.Socket(c.o.BrowserSocket).Call(r.Context(), publisher.Command{Action: "probe", Profile: browserSlot(a), Platform: a.Platform})
			if err != nil {
				browserOffline(w)
				return
			}
			if reply.State != "account" || reply.Account != in.Identity {
				accountConflict(w)
				return
			}
		}
		a.Identity = in.Identity
	case "remove":
		if publisher.Sites[a.Platform] != "" && c.o.BrowserSocket != "" {
			reply, err := publisher.Socket(c.o.BrowserSocket).Call(r.Context(), publisher.Command{Action: "forget", Profile: browserSlot(a), Platform: a.Platform})
			if err != nil || reply.State != "forgotten" {
				browserOffline(w)
				return
			}
		}
		accounts = slices.Delete(accounts, idx, idx+1)
	}
	if in.Action != "remove" {
		for _, other := range accounts {
			if other.Platform == a.Platform && other.ID != a.ID && (strings.EqualFold(other.Alias, a.Alias) || a.Identity != "" && strings.EqualFold(other.Identity, a.Identity)) {
				writeErr(w, 409, "creator_duplicate", "此平台已有同名或相同登录账号，请核对后再试。")
				return
			}
		}
		a.Ver = randomID("v_")
		if add {
			accounts = append(accounts, a)
		} else {
			accounts[idx] = a
		}
	}
	if err := c.o.Store.Update(func(s *store.State) { s.CreatorAccounts = accounts }); err != nil {
		writeErr(w, 500, "save_failed", "保存失败。")
		return
	}
	writeJSON(w, 200, map[string]any{"accounts": accounts, "id": a.ID})
}
