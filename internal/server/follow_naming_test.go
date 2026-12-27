package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

func (h *followFixture) nameFollow(title string, year int, style string) {
	h.t.Helper()
	f := h.current()
	in := h.in
	in.FollowRule, in.Rev = f.FollowRule, f.Rev
	in.SaveTitle, in.SaveYear, in.FolderStyle = title, year, style
	if err := h.svc.change(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), f.ID, "", in); err != nil {
		h.t.Fatal(err)
	}
}

func TestFollowNamingAuto(t *testing.T) {
	for _, tc := range []struct {
		style, folder string
		year          int
	}{
		{"title", "星海记", 2021}, {"year", "星海记 (2021)", 2021}, {"title", "星海记", 0}, {"", "星海记 (2021)", 2021},
	} {
		h := newFollowFixture(t, "auto", watchEpisode, "星海记 S01E08 1080p")
		h.nameFollow("星海记", tc.year, tc.style)
		h.svc = newFollows(h.ar)
		f := h.run()
		if f.Status != "sent" || len(h.l.sent()) != 1 || !strings.Contains(h.l.sent()[0], `"dst":"/影视/`+tc.folder+`"`) {
			t.Fatalf("实际投递目录与订阅不符 %v %s %v", tc, f.Status, h.l.sent())
		}
		p := h.plan(1)
		if p.Title != "星海记" || p.Year != tc.year || p.Folder != tc.folder || p.Episode == nil || *p.Episode != 7 {
			t.Fatal("改名不能改变原始选集条件", p)
		}
		h.nameFollow("星海漫游", 2021, "year")
		h.run()
		if len(h.l.sent()) != 1 {
			t.Fatal("编辑保存规则不能重复投递已经提交的单集")
		}
	}
}

func TestFollowNamingContinuous(t *testing.T) {
	h := newFollowFixture(t, "auto", watchTitle+" EP289 1080p", watchTitle+" EP288 1080p", watchTitle+" S02E290 1080p")
	h.update(func(st *store.State) { f := &st.ResourceFollows[0]; f.Continuous = true; f.From = 289 })
	h.nameFollow("星海记", 2021, "title")
	h.l.landed("/影视/星海记", "Season 01/星海记 S01E288.mkv")
	f := h.run()
	p := h.plan(1)
	if f.Status != "sent" || len(h.l.sent()) != 1 || p.Season == nil || *p.Season != 1 || p.Episode == nil || *p.Episode != 289 || p.Folder != "星海记" || p.Year != 2021 {
		t.Fatal("年番应沿用作品信息并按资源编号递增", f.Status, p)
	}
}

func TestFollowNamingExplicitYear(t *testing.T) {
	h := newFollowFixture(t, "auto", watchTitle+" (2025) S01E07 1080p", watchTitle+" (1994) S01E08 1080p")
	h.update(func(st *store.State) { st.ResourceFollows[0].Year = 2025 })
	h.nameFollow("星海记", 2021, "year")
	f := h.run()
	if f.Status != "sent" || len(f.Results) > 0 || len(h.l.sent()) != 1 || h.plan(1).Folder != "星海记 (2021)" {
		t.Fatal("明确的搜索年份与资料年份允许不同", f.Status, f.Results)
	}
}

func TestFollowAnnualTitleBoundary(t *testing.T) {
	for _, title := range []string{"StarVoyage第289话", "星川漫游2第289集"} {
		g := followGuess(store.FollowRule{Continuous: true, Season: 1}, title+" 1080p", nil)
		if g.Season == nil || *g.Season != 1 || singleEpisode(g) != 289 {
			t.Errorf("紧跟英文或数字的年番集号应能识别 %s %+v", title, g)
		}
	}
	if annualEpisode.MatchString("STEP289") {
		t.Fatal("英文单词中的 EP 不应触发年番识别")
	}
}

func TestFollowNamingSourceYear(t *testing.T) {
	h := newFollowFixture(t, "auto", watchTitle+" (1994) S01E07 1080p")
	h.nameFollow("星海记", 2021, "year")
	if f := h.run(); f.Status != "review" || len(h.l.sent()) != 0 {
		t.Fatal("资源年份和保存年份冲突时不能自动提交", f.Status)
	}
}

func TestFollowNamingUnfilteredYear(t *testing.T) {
	rule := store.FollowRule{Title: watchTitle, Kind: "series", Season: 1, Folder: "/影视"}
	g := followGuess(rule, watchTitle+" (2021) S01E07 1080p", nil)
	target := g.Target()
	v := followToken{rule: rule, unfilteredYear: target.Year, episode: 7}
	for _, tc := range []struct {
		year, folderYear int
		ok               bool
	}{
		{2021, 2021, true}, {2022, 2022, false}, {2021, 2022, false},
	} {
		target.Year = tc.year
		save := saveOf(target, "", "", "zh")
		dir := target
		dir.Year = tc.folderYear
		save.Folder = dir.Folder()
		if v.accept(dealOf(target, save, rule.Folder, g), false) != tc.ok {
			t.Errorf("未指定保存名称的旧订阅也应核对资源、资料和目录年份 %+v", tc)
		}
	}
}

func TestFollowNamingDismissedApproval(t *testing.T) {
	h := newFollowFixture(t, "confirm", watchEpisode)
	f := h.run()
	id := f.Results[0].ID
	if _, err := h.action(f, "pick", id); err != nil {
		t.Fatal(err)
	}
	p := h.ar.requestList()[0]
	if _, err := h.action(h.current(), "dismiss", id); err != nil {
		t.Fatal(err)
	}
	h.reviewPost(p, "approve", "", 409)
	if len(h.l.sent()) != 0 || len(h.ar.requestList()) != 0 {
		t.Fatal("忽略订阅候选后，已打开的旧确认单仍可提交")
	}
}

func TestFollowNamingExisting(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	h.nameFollow("星海记", 2021, "title")
	h.l.landed("/影视/星海记", "Season 01/星海记 S01E07.mkv")
	if f := h.run(); f.Status != "empty" || len(h.l.sent()) != 0 {
		t.Fatal("查重应读取修改后的实际作品目录", f.Status)
	}
}

func TestFollowNamingSeparateEditions(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	h.nameFollow("星海记", 2021, "year")
	h.l.landed("/影视/星海记", "Season 01/星海记 S01E07.mkv")
	h.l.landed("/影视/星海记 (1994)", "Season 01/星海记 S01E07.mkv")
	if f := h.run(); f.Status != "sent" || len(h.l.sent()) != 1 || h.plan(1).Folder != "星海记 (2021)" {
		t.Fatal("其他版本的同一集不能遮掉新版本", f.Status)
	}
}

func TestFollowNamingKnownEdition(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	h.nameFollow("星海记", 2021, "")
	h.l.landed("/影视/星海记", "Season 01/星海记 S01E07.mkv")
	cfg := h.ar.st.Lumibox()
	p := store.Plan{Connection: cfg.Connection, URL: cfg.URL, Kind: "series", Year: 1994, Title: "星海记", Folder: "星海记", Dst: "/影视", Season: new(1), Episode: new(7), Done: true}
	if err := h.a.news.SetPlan(91, p); err != nil {
		t.Fatal(err)
	}
	if f := h.run(); f.Status != "sent" || len(h.l.sent()) != 1 || h.plan(1).Folder != "星海记 (2021)" {
		t.Fatal("自动命名也要核实已有目录的资料年份", f.Status)
	}
}

func TestFollowNamingManual(t *testing.T) {
	h := newFollowFixture(t, "", watchEpisode)
	h.nameFollow("星海记", 2021, "year")
	f := h.run()
	if len(f.Results) != 1 {
		t.Fatal("未按原始资源名匹配", f.Status)
	}
	body, err := h.action(f, "pick", f.Results[0].ID)
	var data struct{ Item resourceView }
	if err != nil || json.Unmarshal([]byte(body), &data) != nil {
		t.Fatal("选取订阅候选失败", err)
	}
	for _, quick := range []bool{true, false} {
		view := h.ask("", "/影视", map[string]any{"id": data.Item.ID, "quick": quick})
		if view.Save.Title != "星海记" || view.Save.Year != 2021 || view.Save.FolderStyle != "year" || view.Save.Folder != "星海记 (2021)" || view.Save.Episode == nil || *view.Save.Episode != 7 || view.Correction != "" {
			t.Fatal("订阅候选预览没有沿用保存规则", view)
		}
	}
	h.nameFollow("新星海记", 2022, "title")
	if r := call(h.s.match, "POST", "/api/v1/names/match", map[string]any{"id": data.Item.ID, "dst": "/影视"}); r.Code == 200 {
		t.Fatal("旧预览仍生效")
	}
}

func TestFollowNamingApproval(t *testing.T) {
	h := newFollowFixture(t, "confirm", watchEpisode)
	h.nameFollow("星海记", 2021, "title")
	f := h.run()
	if len(f.Results) != 1 {
		t.Fatal("未得到候选", f.Status)
	}
	if _, err := h.action(f, "pick", f.Results[0].ID); err != nil {
		t.Fatal(err)
	}
	p := h.ar.requestList()[0]
	if p.Naming == nil || p.Naming.Search != nil || p.Naming.Save.Title != "星海记" || p.Folder != "/影视/星海记" || p.Naming.File != "星海记 S01E07" || p.Naming.SeasonDir != "Season 01" {
		t.Fatal("审批没有使用订阅规则", p)
	}
	h.reviewPost(p, "approve", "", 200)
	if len(h.l.sent()) != 1 || h.plan(1).Folder != "星海记" {
		t.Fatal("确认后未按预览投递")
	}
}

func TestFollowNamingReviewSeed(t *testing.T) {
	h := newFollowFixture(t, "confirm", watchEpisode)
	h.ar.follows = h.svc
	grant, scope := h.svc.scope(h.ar.st.Get(), h.current().Grant)
	id := h.found(watchEpisode, testMagnet)
	x := h.s.m[id]
	x.agent, x.grant, x.revision = true, grant.ID, grant.Revision
	h.s.m[id] = x
	c := mcpCall{ctx: t.Context(), grant: grant, still: func() bool { return true }}
	if _, _, err := h.ar.submit(c, id, "/影视", nil); err != nil {
		t.Fatal(err)
	}
	p := h.ar.requestList()[0]
	p = h.reviewPost(p, "folder", `{"dst":"/影视","edit":{"save":{"kind":"series","title":"星海记","year":2021,"season":1,"episode":7,"folder_style":"year"}}}`, 200)
	s := p.Naming.Search
	if s == nil || scope == "" || s.Scope != scope || s.Title != watchTitle || s.Year != 0 || s.Season == nil || *s.Season != 1 || p.Naming.Save.Title != "星海记" || p.Folder != "/影视/星海记 (2021)" {
		t.Fatal("审批预填必须保留原搜索条件和同一授权", p.Naming)
	}
	h.update(func(st *store.State) { st.Hostower.ChatToken = store.NewID() })
	_, current := h.svc.scope(h.ar.st.Get(), grant.ID)
	if current == s.Scope {
		t.Fatal("换连接后不能用原授权预选新订阅")
	}
	if len(h.l.sent()) != 0 || len(h.ar.st.Get().ResourceFollows) != 1 {
		t.Fatal("预填不能直接创建订阅或下载")
	}
}

func TestFollowNamingConflict(t *testing.T) {
	h := newFollowFixture(t, "auto", watchEpisode)
	h.nameFollow("星海记", 2021, "title")
	h.l.landed("/影视", "星海记")
	if f := h.run(); f.Status != "review" || len(h.l.sent()) != 0 {
		t.Fatal("目标被占用时必须先核对", f.Status)
	}
	p := h.ar.requestList()[0]
	if p.Naming == nil || !p.Naming.Taken {
		t.Fatal("审批应标明被占用", p)
	}
	h.reviewPost(p, "approve", "", 409)
	p = h.reviewPost(p, "folder", `{"dst":"/影视","edit":{"save":{"kind":"series","title":"星海记","year":2021,"season":1,"episode":7,"folder_style":"year"}}}`, 200)
	if p.Naming.Taken || p.Folder != "/影视/星海记 (2021)" {
		t.Fatal("纠正目录后仍然不可用", p)
	}
	h.reviewPost(p, "approve", "", 200)
	if len(h.l.sent()) != 1 || h.plan(1).Folder != "星海记 (2021)" {
		t.Fatal("改正后未按预览投递")
	}
}
