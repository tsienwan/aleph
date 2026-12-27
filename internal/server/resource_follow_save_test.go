package server

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

func (h *followFixture) saveRule(id string, in followInput) error {
	h.t.Helper()
	return h.svc.change(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), id, "", in)
}

func TestResourceFollowSaveHTTP(t *testing.T) {
	h := newHarness(t)
	v := newFollowFixture(t, "", watchEpisode)
	cfg := v.ar.st.Get()
	if err := h.st.Update(func(st *store.State) { st.Indexer, st.Lumibox = cfg.Indexer, cfg.Lumibox }); err != nil {
		t.Fatal(err)
	}
	const api = "/api/v1/resource-follows"
	type item struct {
		store.FollowRule
		ID, Rev string
	}
	var data struct {
		Scope string
		Items []item
	}
	load := func(size int) {
		t.Helper()
		res := h.do("GET", api, "")
		data.Items = nil
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &data) != nil || data.Scope == "" || len(data.Items) != size {
			t.Fatal("无法读取订阅列表", res.Code)
		}
	}
	load(0)
	body := map[string]any{
		"scope": data.Scope, "title": "旧片名", "kind": "movie", "year": 2011, "folder": "/影视", "interval": 12,
		"save_title": "  港口   来信  ", "save_year": 2020, "folder_style": "year",
	}
	post := func(path string, want int) {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		if w := h.do("POST", path, string(b)); w.Code != want {
			t.Fatalf("保存订阅返回 %d，希望 %d", w.Code, want)
		}
	}
	post(api, 200)
	load(1)
	x := data.Items[0]
	if x.SaveTitle != "港口 来信" || x.SaveYear != 2020 || x.FolderStyle != "year" || x.Title != "旧片名" || x.Year != 2011 {
		t.Fatal("保存名和搜索条件未独立往返")
	}
	body["rev"], body["save_title"] = x.Rev, "../外部"
	post(api+"/"+x.ID, 400)
	body["save_title"], body["save_year"], body["folder_style"] = "", 0, ""
	post(api+"/"+x.ID, 200)
	load(1)
	if r := data.Items[0]; r.Rev == x.Rev || r.SaveTitle != "" || r.SaveYear != 0 || r.FolderStyle != "" || r.Title != x.Title || r.Year != x.Year {
		t.Fatal("清空保存设置后应继续使用原搜索条件")
	}
}

func TestResourceFollowSaveFields(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	h.update(func(st *store.State) {
		f := &st.ResourceFollows[0]
		f.Paused = true
		f.Done, f.Review, f.Seen = []int{7}, []int{8}, []string{"ignored"}
		f.Results = []store.FollowResult{{ID: "before", Title: watchEpisode}}
	})
	old := h.current()
	in := followInput{FollowRule: old.FollowRule, Rev: old.Rev, Scope: old.Scope}
	in.SaveTitle, in.SaveYear, in.FolderStyle = "  星川:  旅人?  ", 2022, "title"
	if err := h.saveRule(old.ID, in); err != nil {
		t.Fatal(err)
	}
	got := h.current()
	if got.SaveTitle != names.Clean(in.SaveTitle) || got.SaveYear != 2022 || got.FolderStyle != "title" ||
		got.Title != old.Title || got.Year != old.Year || got.Rev == old.Rev || !got.Paused || len(got.Results) != 0 ||
		!slices.Equal(got.Done, old.Done) || !slices.Equal(got.Review, old.Review) || !slices.Equal(got.Seen, old.Seen) {
		t.Fatal("改保存名后应保留原搜索条件、暂停状态和同集去重，原候选应失效")
	}
	if err := h.saveRule(old.ID, in); err != errFollowStale {
		t.Fatal("过期的编辑请求覆盖了新规则")
	}
	w := httptest.NewRecorder()
	h.svc.list(w, httptest.NewRequest("GET", "/", nil))
	var list struct{ Items []store.FollowRule }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Items) != 1 || list.Items[0] != got.FollowRule {
		t.Fatal("列表没有返回规范化的完整保存规则")
	}
	if _, err := h.action(got, "resume", ""); err != nil {
		t.Fatal(err)
	}
	if f := h.run(); len(h.l.sent()) != 0 || !slices.Equal(f.Done, old.Done) {
		t.Fatal("改保存名后重投了同一集")
	}
	in.Rev = h.current().Rev
	h.update(func(st *store.State) { st.AgentRes.Grants[0].Revision = store.NewID() })
	if err := h.saveRule(old.ID, in); err != errFollowStale {
		t.Fatal("用旧版本修改了已换授权的订阅")
	}
	in.Rev = h.current().Rev
	_, in.Scope = h.svc.scope(h.ar.st.Get(), in.Grant)
	if err := h.saveRule(old.ID, in); err != nil || len(h.current().Seen) != 0 || !slices.Equal(h.current().Done, old.Done) {
		t.Fatal("同一网盘换授权只保留集数去重，不能继承旧资源标记", err)
	}
	in.Rev = h.current().Rev
	h.update(func(st *store.State) { st.Lumibox.Connection = store.NewID() })
	if err := h.saveRule(old.ID, in); err != errFollowStale {
		t.Fatal("换网盘后沿用了旧连接")
	}
	_, in.Scope = h.svc.scope(h.ar.st.Get(), in.Grant)
	in.SaveTitle, in.SaveYear, in.FolderStyle = "", 0, ""
	if err := h.saveRule(old.ID, in); err != nil {
		t.Fatal(err)
	}
	reset := h.current()
	if reset.SaveTitle != "" || reset.SaveYear != 0 || reset.FolderStyle != "" || len(reset.Done)+len(reset.Review)+len(reset.Seen) != 0 {
		t.Fatal("恢复自动识别或切换网盘后仍沿用原网盘的存法与记录")
	}
}

func TestResourceFollowSaveValidation(t *testing.T) {
	h := newFollowFixture(t, "", watchEpisode)
	f := h.current()
	check := func(title string, year int, style, kind string) {
		t.Helper()
		in := followInput{FollowRule: f.FollowRule, Rev: f.Rev, Scope: f.Scope}
		in.Kind, in.SaveTitle, in.SaveYear, in.FolderStyle = kind, title, year, style
		if kind != "series" {
			in.Season, in.From, in.Quality = 0, 0, 0
		}
		if err := h.saveRule(f.ID, in); err != errFollowInvalid || h.current().Rev != f.Rev {
			t.Fatalf("非法保存规则未被拒绝：%q %d %q %s，%v", title, year, style, kind, err)
		}
	}
	for _, title := range []string{"..", "./星港", "星港\\旧片", "/影视", "  ", "?", "星\n港", "https://example.com/x",
		"www.example.com", "magnet:?xt=urn:btih:aa", "星港?token=example", strings.Repeat("星", 101)} {
		check(title, 0, "", "series")
	}
	check("", 1999, "", "series")
	check("", 0, "title", "series")
	check("星港", 0, "year", "series")
	check("星港", 1899, "title", "movie")
	check("星港", 2100, "year", "movie")
	check("星港", 2021, "folder", "series")
	for _, kind := range []string{"comic", "novel", "other"} {
		check("星港", 0, "", kind)
	}
	for _, year := range []int{0, 1900, 2099} {
		rule := store.FollowRule{Kind: "movie", Title: "星港", Year: 2023, Folder: "/影视", Interval: 6, SaveTitle: "旅人", SaveYear: year, FolderStyle: "title"}
		if _, y := rule.SaveWork(); y != year || !followValid(rule) {
			t.Fatalf("保存年份边界处理错误：%d", year)
		}
	}
}

func TestResourceFollowSaveConflict(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	g := h.ar.st.Get().AgentRes.Grants[0]
	g.ID, g.Target.Host, g.Revision = store.NewID(), "web-1", store.NewID()
	h.update(func(st *store.State) {
		st.AgentRes.PutGrant(g)
		f := &st.ResourceFollows[0]
		f.SaveTitle, f.SaveYear, f.FolderStyle = "群星列车", 2021, "title"
	})
	in := h.in
	in.Grant = g.ID
	_, in.Scope = h.svc.scope(h.ar.st.Get(), g.ID)
	reject := func(rule followInput) {
		t.Helper()
		if err := h.saveRule("", rule); err != errFollowInvalid || len(h.ar.st.Get().ResourceFollows) != 1 {
			t.Fatalf("冲突的跨授权自动规则应拒绝：%v", err)
		}
	}
	in.SaveTitle = "星港"
	reject(in) // 同搜索条件改存另一个名字
	in.Title, in.SaveTitle = "群星 列车", ""
	reject(in) // 一条规则改名后撞上另一条的自动名称
	in.Title, in.SaveTitle, in.SaveYear, in.FolderStyle = "另一译名", "群星列车", 2021, "year"
	reject(in)
	in.SaveYear, in.FolderStyle = 2022, "title"
	reject(in) // 搜索作品和年份都不同，仍落到同一目录
	in.FolderStyle = ""
	reject(in) // 自动选择也可能复用纯片名目录
	in.FolderStyle = "year"
	if err := h.saveRule("", in); err != nil {
		t.Fatal("不同年份且明确写入不同目录不应被拦截", err)
	}
	st := h.ar.st.Get()
	a, b := st.ResourceFollows[0], st.ResourceFollows[1]
	if !h.svc.live(st, a) || !h.svc.live(st, b) {
		t.Fatal("明确不同的保存目标未生效")
	}
	in.Rev, in.FolderStyle = b.Rev, "title"
	if err := h.saveRule(b.ID, in); err != errFollowInvalid || h.ar.st.Get().ResourceFollows[1].Rev != b.Rev {
		t.Fatal("编辑既有自动规则绕过了冲突检测")
	}
	st.ResourceFollows[1].FolderStyle = "title"
	if h.svc.live(st, a) || h.svc.live(st, st.ResourceFollows[1]) {
		t.Fatal("授权恢复后冲突规则应停止自动投递")
	}
	in.Season = 2
	if err := h.saveRule(b.ID, in); err != nil {
		t.Fatal("不同季可放在同一作品目录", err)
	}
}

func TestChatFollowSavedName(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	h.update(func(st *store.State) { st.ResourceFollows = nil })
	propose := func(text string) followProposal {
		t.Helper()
		r, g := h.topic(text)
		h.svc.prepare(t.Context(), r, g, true)
		for _, p := range h.svc.proposalsFor(r.origin.Scope) {
			if p.Turn == r.origin.Turn {
				return p
			}
		}
		t.Fatal("没有本轮会话草稿")
		return followProposal{}
	}
	p := propose(followExample)
	if p.Saved || p.Rule.SaveTitle != "" || p.Rule.FolderStyle != "" || p.Rule.SaveYear != 0 {
		t.Fatal("新建会话草稿应默认按原逻辑识别名称")
	}
	in := followInput{FollowRule: p.Rule, Scope: p.Scope, Proposal: p.Card}
	in.SaveTitle, in.SaveYear, in.FolderStyle = "  群星  列车  ", 2023, "title"
	if err := h.saveRule("", in); err != nil {
		t.Fatal(err)
	}
	f := h.current()
	if got := h.svc.proposalsFor(p.origin)[0]; !got.Saved || got.Rule != f.FollowRule || got.Rule.SaveTitle != "群星 列车" || f.Title != watchTitle {
		t.Fatal("会话和订阅列表中的保存名应一致")
	}
	edit := propose("把《群星列车》改成每12小时检查")
	if edit.ID != f.ID || edit.Action != "edit" || edit.Rule.Title != watchTitle || edit.Rule.Interval != 12 ||
		edit.Rule.SaveTitle != f.SaveTitle || edit.Rule.SaveYear != 2023 || edit.Rule.FolderStyle != "title" {
		t.Fatal("按保存名调整频率不应丢失作品名、搜索条件或资料年份")
	}
	in = followInput{FollowRule: edit.Rule, Scope: edit.Scope, Proposal: edit.Card, Rev: edit.Rev}
	if err := h.saveRule(f.ID, in); err != nil || h.current().FollowRule != edit.Rule {
		t.Fatal("会话编辑未保留完整规则", err)
	}
	if err := h.saveRule(f.ID, in); err != errFollowStale {
		t.Fatal("会话草稿被重放")
	}
	h.allowChat(true)
	permit := h.ar.st.Get().ChatFollowPermits[0].ID
	in.Title, in.SaveTitle, in.Proposal, in.Rev = "新订阅", "新片名", "", ""
	if err := h.svc.updateRule("", "", in, permit); err != errFollowStale || len(h.ar.st.Get().ResourceFollows) != 1 {
		t.Fatal("会话免确认许可不能替所有者指定自定义保存名")
	}
}
