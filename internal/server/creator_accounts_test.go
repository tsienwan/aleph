package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

func (h *publicationTest) account(in creatorAccountIn, want int) store.CreatorAccount {
	h.t.Helper()
	p, err := json.Marshal(in)
	if err != nil {
		h.t.Fatal(err)
	}
	reply := folderStatus(h.t, h.harness, "POST", "/api/v1/publisher/accounts", string(p), want)
	if want != 200 {
		return store.CreatorAccount{}
	}
	var out struct {
		ID       string
		Accounts []store.CreatorAccount
	}
	if json.Unmarshal([]byte(reply), &out) != nil {
		h.t.Fatal("账号响应不完整")
	}
	for _, row := range out.Accounts {
		if row.ID == out.ID {
			return row
		}
	}
	if in.Action != "remove" {
		h.t.Fatal("没有账号")
	}
	return store.CreatorAccount{}
}

func TestCreatorAccounts(t *testing.T) {
	h := newPublicationTest(t)
	const platform = "xiaohongshu"
	add := creatorAccountIn{Action: "save", Platform: platform, Alias: "旅行号", Focus: "海边"}
	a := h.account(add, 200)
	if a.Focus != "海边" || a.ID == "" || a.Ver == "" || a.Identity != "" || browserSlot(a) != "" {
		t.Fatal("首个账号的资料不对")
	}
	h.account(add, 409)
	add.Alias = "数码号"
	b := h.account(add, 200)
	if b.ID == a.ID || browserSlot(b) != b.ID {
		t.Fatal("同平台两个账号共用登录目录")
	}
	add.Platform = "douyin"
	other := h.account(add, 200)
	add.Platform = "other"
	h.account(add, 400)
	add.Platform = platform
	add.Alias = strings.Repeat("云", 33)
	h.account(add, 400)
	add.Alias = "新账号"
	add.Focus = "含有\u202e控制字符"
	h.account(add, 400)
	link := creatorAccountIn{Action: "bind", Platform: platform, ID: a.ID, Ver: a.Ver, Identity: "青山", Provider: "chrome"}
	a = h.account(link, 200)
	if a.Identity != "青山" || a.Alias != "旅行号" || a.Ver == link.Ver {
		t.Fatal("没有绑定登录账号")
	}
	h.account(link, 409)
	link.Ver = a.Ver
	link.Identity = "云海"
	h.account(link, 409)
	link.ID, link.Ver, link.Identity = b.ID, b.Ver, "青山"
	h.account(link, 409)
	link.Identity = "小电波"
	b = h.account(link, 200)
	stale := a
	edit := creatorAccountIn{Action: "save", ID: a.ID, Ver: a.Ver, Platform: platform, Alias: "山海记", Focus: "山川湖海"}
	a = h.account(edit, 200)
	if a.Identity != stale.Identity || a.Focus != "山川湖海" || a.Alias != "山海记" {
		t.Fatal("改名影响了登录账号")
	}
	begin := func(row store.CreatorAccount, want int) {
		t.Helper()
		in := publicationIn{Profile: row.ID, ProfileVer: row.Ver, Ver: h.draft.Ver, Provider: "chrome", Confirm: true, Post: testPost(), Sources: []string{""}}
		p, _ := json.Marshal(in)
		body := folderStatus(t, h.harness, "POST", h.base+"/publication", string(p), want)
		if want != 200 {
			return
		}
		var out struct {
			Job   string
			Draft store.Draft
		}
		if json.Unmarshal([]byte(body), &out) != nil || out.Draft.Delivery == nil || out.Draft.Delivery.Profile != row.ID || out.Draft.Delivery.Alias != row.Alias {
			t.Fatal("没有固定确认时的账号")
		}
		h.job = out.Job
		h.draft = out.Draft
	}
	begin(store.CreatorAccount{}, 409)
	begin(stale, 409)
	begin(b, 409)
	begin(other, 409)
	begin(a, 200)
	remove := creatorAccountIn{Action: "remove", ID: a.ID, Ver: a.Ver, Platform: platform}
	h.account(remove, 409)
	h.req("cancel", "", 204)
	h.account(remove, 200)
	left := h.st.Get().CreatorAccounts
	if len(left) != 2 || left[0] != b || left[1] != other || browserSlot(left[0]) != b.ID {
		t.Fatal("移除账号不应改变其他登录槽")
	}
	h.au.mu.Lock()
	clear(h.au.stepUp)
	h.au.mu.Unlock()
	h.account(creatorAccountIn{Action: "remove", ID: b.ID, Ver: b.Ver, Platform: platform}, 403)
}
