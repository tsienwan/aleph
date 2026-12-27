package server

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

func newReview(t *testing.T, title string, setup ...func(*agentSaving)) (*agentSaving, *site, requestView) {
	t.Helper()
	v, site := newAgentSaving(t, &shelfOfWorks{tmdb: []tmdbWork{
		{id: 1, year: 2021, zh: "雾港来信"}, {id: 900001, year: 2021, zh: "雾港来信·再版"},
	}})
	_, hash := newAgentKey("aleph_res_")
	g := store.ResourceGrant{ID: store.NewID(), Revision: store.NewID(), Hash: hash, Mode: "confirm", Name: "书房", Limit: 1, Dirs: []string{"/影视", "/收藏"}}
	if err := v.ar.st.Update(func(st *store.State) { st.AgentRes.PutGrant(g) }); err != nil {
		t.Fatal(err)
	}
	v.l.landed("/收藏")
	for _, fn := range setup {
		fn(v)
	}
	id := v.found(title, testMagnet)
	f := v.s.m[id]
	f.agent, f.grant, f.revision = true, g.ID, g.Revision
	v.s.m[id] = f
	c := mcpCall{ctx: t.Context(), grant: g, still: func() bool { return true }, origin: store.CardOrigin{Scope: store.NewID(), Turn: store.NewID()}}
	if _, _, err := v.ar.submit(c, id, "/影视", nil); err != nil {
		t.Fatal(err)
	}
	q := v.ar.requestList()
	if len(q) != 1 || q[0].Naming == nil {
		t.Fatal("缺少作品预览", q)
	}
	return v, site, q[0]
}

func (v *agentSaving) reviewPost(p requestView, action, body string, status int) requestView {
	v.t.Helper()
	w := httptest.NewRecorder()
	cardWorld(v.t, v.ar).ServeHTTP(w, httptest.NewRequest("POST", "/"+p.ID+"/"+action, strings.NewReader(body)))
	if w.Code != status {
		v.t.Fatalf("%s 应返回 %d，得到 %d %s", action, status, w.Code, w.Body)
	}
	if status != 200 || action != "folder" {
		return requestView{}
	}
	var next requestView
	if json.Unmarshal(w.Body.Bytes(), &next) != nil || next.ID == p.ID || next.Expires != p.Expires || next.GrantID != p.GrantID || next.Title != p.Title || next.Naming == nil {
		v.t.Fatal("更新预览没有保留原候选或轮换编号", w.Body)
	}
	if strings.Contains(w.Body.String(), testMagnet) || strings.Contains(w.Body.String(), testIndexerKey) {
		v.t.Fatal("预览泄露了凭据或链接")
	}
	return next
}

func TestReviewNamesAndCover(t *testing.T) {
	quickTidy(t)
	v, site, base := newReview(t, fogTitle)
	site.body("/3/movie/900001", fogMovie)
	site.png("/t/p/w500/fog.png")
	if base.Naming.Edited || base.Naming.Save.ID != "movie:1" || !strings.HasPrefix(base.Naming.Poster, "/api/v1/meta/poster?") {
		t.Fatal("初始预览应使用已识别作品", base.Naming)
	}
	selected := v.reviewPost(base, "folder", `{"dst":"/影视","edit":{"lang":"zh","pick":{"source":"tmdb","id":"movie:900001"}}}`, 200)
	if selected.Naming.Save.Title != "雾港来信·再版" || selected.Naming.Save.ID != "movie:900001" || selected.Naming.Poster == "" || !selected.Naming.Edited {
		t.Fatal("应使用资料库返回的编号和封面", selected.Naming)
	}
	named := v.reviewPost(selected, "folder", `{"dst":"/影视","edit":{"save":{"kind":"movie","title":"海上来信","year":2021,"source":"tmdb","id":"movie:900001"}}}`, 200)
	if x := named.Naming.Search; x == nil || x.Title != "雾港来信" || x.Year != 2021 || named.Naming.Save.Title != "海上来信" {
		t.Fatal("从审批卡订阅应沿用原检索名和改过的保存名", named.Naming)
	}
	changed := v.reviewPost(named, "folder", `{"dst":"/影视","edit":{"child":"海上来信·纪念版"}}`, 200)
	moved := v.reviewPost(changed, "folder", `{"dst":"/收藏"}`, 200)
	if moved.Folder != "/收藏/海上来信·纪念版" || moved.Filename != "海上来信 (2021)" || moved.Naming.Poster != selected.Naming.Poster || len(v.ar.sent)+len(v.l.sent()) != 0 {
		t.Fatal("尚未确认时只预览，换根目录保留作品与子目录", moved)
	}
	for _, p := range v.ar.approvals {
		card := oneCard(t, v.ar, p.card.CardOrigin, "pending")
		card.at = 0
		if !reflect.DeepEqual(card.requestView, moved) {
			t.Fatal("任务页和会话预览不一致")
		}
	}
	for _, p := range []requestView{base, selected, named, changed} {
		v.reviewPost(p, "approve", "", 409)
		v.reviewPost(p, "folder", `{"dst":"/影视","edit":{"reset":true}}`, 409)
	}
	v.reviewPost(moved, "approve", "", 200)
	v.reviewPost(moved, "approve", "", 409)
	if got := v.l.sent(); len(got) != 1 || !strings.Contains(got[0], `"dst":"/收藏/海上来信·纪念版","place":{"kind":"movie","name":"海上来信 (2021)","label":"1080p"}`) || !strings.Contains(got[0], testMagnet) {
		t.Fatal("只发送原索引资源和已确认的目录、名字", got)
	}
	p := v.plan(1)
	if !p.Agent || p.Path() != moved.Folder || p.ID != "movie:900001" || p.Source != "tmdb" {
		t.Fatal("落盘整理计划不一致", p)
	}
	v.l.landed(moved.Folder, moved.Filename+".mkv")
	v.l.end(1, "succeeded", 1, 1)
	v.a.tidyAll(t.Context())
	same(t, "选定的封面与资料", v.d.wrote(), []string{moved.Folder + "/movie.nfo", moved.Folder + "/poster.png"})
}

func TestReviewEditBoundary(t *testing.T) {
	v, _, base := newReview(t, fogTitle)
	v.l.landed("/影视/别的作品")
	for _, edit := range []string{
		`{}`, `{"reset":true,"child":"覆盖"}`, `{"child":".."}`, `{"child":"./x"}`, `{"child":"/其他"}`, `{"child":"..\\其他"}`,
		`{"child":"别的作品"}`, `{"child":"magnet:?xt=1"}`, `{"pick":{"source":"tmdb","id":"https://example.com"}}`,
		`{"pick":{"source":"tmdb","id":"movie:1","poster":"https://example.com"}}`,
		`{"save":{"kind":"movie","title":"https://example.com"}}`, `{"save":{"kind":"movie","title":"magnet:?xt=1"}}`,
		`{"save":{"kind":"movie","title":"甲","folder":"其他"}}`, `{"save":{"kind":"movie","title":"甲","source":"tmdb","id":"movie:2"}}`,
		`{"save":{"kind":"series","title":"甲","season":999}}`,
	} {
		v.reviewPost(base, "folder", `{"dst":"/影视","edit":`+edit+`}`, 400)
	}
	v.reviewPost(base, "folder", `{"dst":"/其他","edit":{"child":"甲"}}`, 400)
	v.reviewPost(base, "approve", `{"url":"https://example.com"}`, 400)
	v.reviewPost(base, "approve", `{"dst":"/收藏"}`, 409)
	if q := v.ar.requestList(); len(q) != 1 || !reflect.DeepEqual(q[0], base) || len(v.l.sent()) != 0 {
		t.Fatal("错误输入不能覆盖预览或触发下载")
	}
	changed := v.reviewPost(base, "folder", `{"dst":"/影视","edit":{"child":"精选"}}`, 200)
	reset := v.reviewPost(changed, "folder", `{"dst":"/影视","edit":{"reset":true}}`, 200)
	if !reflect.DeepEqual(reset.Naming, base.Naming) || reset.Folder != base.Folder || reset.Filename != base.Filename {
		t.Fatal("恢复默认应重新计算命名和封面")
	}
	changed = v.reviewPost(reset, "folder", `{"dst":"/影视","edit":{"child":"精选"}}`, 200)
	v.l.landed(changed.Folder, "其他影片.mkv")
	v.reviewPost(changed, "approve", "", 409)
	if len(v.l.sent()) != 0 {
		t.Fatal("审批前目录被其他作品占用，不能再下载")
	}
}

func TestReviewSeriesAndRevocation(t *testing.T) {
	for _, revoke := range []bool{true, false} {
		v, _, p := newReview(t, "星河.S01E01.1080p.mkv")
		next := v.reviewPost(p, "folder", `{"dst":"/影视","edit":{"save":{"kind":"series","title":"群星","season":2,"episode":3}}}`, 200)
		if next.Filename != "群星 S02E03" || next.Naming.File != "群星 S02E03.mkv" || next.Naming.SeasonDir != "Season 02" {
			t.Fatal(next.Filename)
		}
		if revoke {
			if err := v.ar.st.Update(func(st *store.State) { st.Lumibox.Scopes = []string{"/收藏"} }); err != nil {
				t.Fatal(err)
			}
			v.reviewPost(next, "approve", "", 409)
			if len(v.l.sent()) != 0 {
				t.Fatal("收回授权后不能保存")
			}
		} else {
			v.reviewPost(next, "approve", "", 200)
			if got := v.l.sent(); len(got) != 1 || !strings.Contains(got[0], `"name":"群星","season":2,"episode":3`) {
				t.Fatal(got)
			}
		}
	}
}

func TestReviewExistingCover(t *testing.T) {
	v, site, p := newReview(t, "群星渡口.S01E02.1080p.mkv", func(v *agentSaving) {
		const dir = "/影视/群星渡口 (2023)"
		v.l.landed(dir, "Season 01/群星渡口 S01E01.mkv")
		v.d.put(dir, "poster.jpg", "海报")
		v.d.put(dir, "tvshow.nfo", `<tvshow><title>群星渡口</title><year>2023</year><plot>旧港的故事。</plot></tvshow>`)
	})
	n := p.Naming
	if !n.Existing || n.Overview != "旧港的故事。" || !strings.HasPrefix(n.Poster, "/api/v1/cover?") || !strings.Contains(n.Poster, "beside=1") || site.count("") != 0 {
		t.Fatal("已有资料，应直接复用", n)
	}
	next := v.reviewPost(p, "folder", `{"dst":"/影视","edit":{"save":{"kind":"series","title":"群星渡口","year":2023,"season":1,"episode":3}}}`, 200)
	if !next.Naming.Existing || next.Naming.Poster != n.Poster || next.Naming.Overview != n.Overview {
		t.Fatal("改集数应保留本地资料")
	}
	v.reviewPost(next, "approve", "", 200)
	if site.count("") != 0 || len(v.l.sent()) != 1 {
		t.Fatal("不重复外部检索")
	}
}

func TestReviewFirstCover(t *testing.T) {
	v, _, p := newReview(t, "新港.2021.1080p.mkv")
	if p.Naming.Poster != "" || p.Naming.Existing {
		t.Fatal("新作品不应有封面")
	}
	if _, err := v.a.metaFind(t.Context(), "tmdb", "video", "雾港来信", "zh"); err != nil {
		t.Fatal(err)
	}
	next := v.reviewPost(p, "folder", `{"dst":"/影视","edit":{"pick":{"source":"tmdb","id":"movie:1"},"lang":"zh"}}`, 200)
	if next.Naming.Poster == "" || next.Naming.Save.ID != "movie:1" || next.Folder != fogDir {
		t.Fatal("首次选择未保留作品封面", next.Naming)
	}
	v.reviewPost(next, "approve", "", 200)
	if p := v.plan(1); p.ID != "movie:1" || p.Source != "tmdb" {
		t.Fatal("应使用选定作品整理海报", p)
	}
}

func TestReviewKeepsFollowScope(t *testing.T) {
	for _, change := range []string{"pause", "instance", "host", "profile", "offline"} {
		t.Run(change, func(t *testing.T) {
			h := newFollowFixture(t, "auto", watchEpisode, watchTitle+" S01E07 2160p")
			f := h.run()
			if len(f.Results) != 2 {
				t.Fatal("应在两个版本间手动选择")
			}
			if _, err := h.action(f, "pick", f.Results[0].ID); err != nil {
				t.Fatal(err)
			}
			req := h.ar.requestList()
			if len(req) != 1 || req[0].Naming == nil {
				t.Fatal("缺少待确认预览")
			}
			next := h.reviewPost(req[0], "folder", `{"dst":"/影视","edit":{"child":"星川漫游·精选"}}`, 200)
			switch change {
			case "pause":
				if _, err := h.action(f, "pause", ""); err != nil {
					t.Fatal(err)
				}
			case "offline":
				h.panel.scenario.Store("empty")
			default:
				h.update(func(st *store.State) {
					target := &st.AgentRes.Grants[0].Target
					switch change {
					case "host":
						target.Host = "web-1"
					case "instance":
						target.Instance = "first"
					case "profile":
						target.Profile = ""
					}
				})
			}
			h.reviewPost(next, "approve", "", 409)
			if len(h.l.sent()) != 0 {
				t.Fatal("改目录不能脱离原订阅或主机、实例、账号权限")
			}
		})
	}
}
