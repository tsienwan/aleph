package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/memory"
	"github.com/tsienwan/aleph/internal/store"
)

// fakeRenames 给假的 Lumibox 加上批量改名：照目录树真的改，可以让它慢、让它失败、只做一半。
type fakeRenames struct {
	l     *treeLumibox
	old   bool              // 旧版：不认 inside
	hold  bool              // 任务一直在跑
	mute  bool              // 收下了，但是没有回话
	deny  bool              // 令牌的主人没有改名的权限
	fail  map[string]string // 这些名字改不成，和原因
	both  bool              // 文件夹改到一半：新旧都在
	sent  []string          // 收到的请求
	tasks []lumibox.Task
	jobs  []func()
	busy  []lumibox.Task // 别的任务
	older []lumibox.Task // 挤出最近任务列表的老任务，按编号还能找到
}

func (f *fakeRenames) move(dir, from, to string) string {
	if why := f.fail[from]; why != "" {
		return why
	}
	names := f.l.dirs[dir]
	for i, n := range names {
		if strings.TrimSuffix(n, "/") != from {
			continue
		}
		names = slices.Clone(names)
		names[i] = to + n[len(from):]
		if f.both {
			names = append(names, n)
		}
		f.l.dirs[dir] = names
		for d, inside := range f.l.dirs {
			if rest, ok := strings.CutPrefix(d+"/", path.Join(dir, from)+"/"); ok && from != to {
				f.l.dirs[path.Join(dir, to, rest)] = inside
				if !f.both {
					delete(f.l.dirs, d)
				}
			}
		}
		return ""
	}
	return "文件或目录不存在"
}

func (f *fakeRenames) finish() {
	f.l.mu.Lock()
	defer f.l.mu.Unlock()
	for _, j := range f.jobs {
		j()
	}
	f.jobs, f.hold = nil, false
}

func newRenames(t *testing.T, dirs map[string][]string) (*fakeRenames, *harness, *lb) {
	t.Helper()
	l, h := newTree(t, dirs)
	f := &fakeRenames{l: l, fail: map[string]string{}}
	reply := func(w http.ResponseWriter, status int, v any) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	l.mux.HandleFunc("GET /api/v1/token", func(w http.ResponseWriter, r *http.Request) {
		inside := 1
		if f.old {
			inside = 0
		}
		reply(w, 200, map[string]any{"user": map[string]string{"name": "tester"}, "paths": []string{"/"}, "rename_inside": inside})
	})
	l.mux.HandleFunc("POST /api/v1/fs/batch-rename", func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		var in struct {
			Dir   string
			Pairs []lumibox.Rename
		}
		json.NewDecoder(r.Body).Decode(&in)
		if f.deny {
			reply(w, 403, map[string]any{"error": map[string]string{"code": "forbidden", "message": "没有权限"}})
			return
		}
		for _, p := range in.Pairs {
			f.sent = append(f.sent, p.From+" → "+p.To)
			for _, x := range p.Inside {
				f.sent = append(f.sent, "  "+x.From+" → "+x.To)
			}
		}
		id := int64(len(f.tasks) + 1)
		f.tasks = append(f.tasks, lumibox.Task{ID: id, Kind: "rename", State: "running", CreatedAt: time.Now().Unix() + 3600}) // 两边的时钟差一小时
		do := func() {
			tk := &f.tasks[id-1]
			tk.State = "succeeded"
			for _, p := range in.Pairs {
				why := f.fail[p.From]
				for _, x := range p.Inside {
					if why == "" {
						why = f.fail[path.Base(x.From)]
					}
				}
				if why == "" { // 一对要么全改好，要么没动过
					for _, x := range p.Inside {
						f.move(path.Join(in.Dir, p.From, path.Dir(x.From)), path.Base(x.From), x.To)
					}
					if p.From != p.To {
						why = f.move(in.Dir, p.From, p.To)
					}
				}
				if why != "" {
					tk.State, tk.Failures = "failed", append(tk.Failures, lumibox.Failure{Path: path.Join(in.Dir, p.From), Error: why})
				}
			}
		}
		if f.hold {
			f.jobs = append(f.jobs, do)
		} else {
			do()
		}
		if f.mute {
			panic(http.ErrAbortHandler)
		}
		reply(w, 200, map[string]int64{"task": id})
	})
	l.mux.HandleFunc("GET /api/v1/tasks", func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		reply(w, 200, append(slices.Clone(f.tasks), f.busy...))
	})
	l.mux.HandleFunc("GET /api/v1/tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, x := range append(slices.Clone(f.tasks), f.older...) {
			if fmt.Sprint(x.ID) == r.PathValue("id") {
				reply(w, 200, x)
				return
			}
		}
		reply(w, 404, map[string]any{})
	})
	l.mux.HandleFunc("POST /api/v1/fs/rename", func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		var in struct{ Path, Name string }
		json.NewDecoder(r.Body).Decode(&in)
		f.move(path.Dir(in.Path), path.Base(in.Path), in.Name)
		reply(w, 200, map[string]any{})
	})
	wait, poll, silent := renameWait, renamePoll, renameSilent
	renameWait, renamePoll, renameSilent = 5*time.Second, 5*time.Millisecond, 0
	t.Cleanup(func() { renameWait, renamePoll, renameSilent = wait, poll, silent })
	infos, err := store.OpenInfos(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	return f, h, newLB(Options{Store: h.st, Infos: infos})
}

type renameOut struct {
	ID, State, Name, To string
	Kept                []store.Kept
	Error               struct{ Code, Message, Detail string }
}

func retitle(t *testing.T, a *lb, kind, dir, name, title, year string) (int, renameOut) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"kind": kind, "dir": dir, "name": name, "title": title, "year": year})
	rec := httptest.NewRecorder()
	a.titleRename(rec, httptest.NewRequest("POST", "/api/v1/title/rename", strings.NewReader(string(b))))
	var out renameOut
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (f *fakeRenames) names(dir string) []string {
	f.l.mu.Lock()
	defer f.l.mu.Unlock()
	return slices.Sorted(slices.Values(f.l.dirs[dir]))
}

func eq(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got = slices.Sorted(slices.Values(got)); !slices.Equal(got, want) {
		t.Fatalf("%s：\n%s\n应该是：\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// 一部剧改名：文件夹、里面以旧名字开头的、旁边同系列的一起改，按名字记着的东西都跟着走。
func TestTitleRename(t *testing.T) {
	f, h, a := newRenames(t, map[string][]string{
		"/影视":                   {"群星渡口 全集/", "群星渡口 全集 第07话.mkv", "群星渡口 全集-poster.jpg", "群星渡口外传/", "别的.mp4"},
		"/影视/群星渡口 全集":           {"Season 01/", "Other/", "群星渡口 全集 第06话.mp4", "群星渡口外传.mp4", "群星渡口2.mp4", "说明.txt", "poster.jpg"},
		"/影视/群星渡口 全集/Season 01": {"群星渡口 S01E01.mkv", "群星渡口 S01E01.chs.srt", "Ferry.S01E02.mkv"},
		"/影视/群星渡口 全集/Other":     {"群星渡口 花絮.mkv"},
		"/影视/群星渡口外传":            {"群星渡口外传 第1集.mp4"},
	})
	const old, next = "群星渡口 全集", "星海摆渡人 (2023)"
	ref := func(name, part string) store.Progress {
		return store.Progress{Kind: "video", Dir: "/影视", Name: name, Part: part, Pos: 5, Total: 9}
	}
	h.st.Update(func(s *store.State) {
		s.Progress = []store.Progress{ref(old, "Season 01/群星渡口 S01E01.mkv"), ref("群星渡口外传", "群星渡口外传 第1集.mp4")}
		s.Favorites = []store.Favorite{{Kind: "video", Dir: "/影视", Name: old}}
		s.Tweaks = []store.Tweak{{Dir: "/影视", Name: old, Intro: 80}}
		s.AgentRes.Dirs = []string{"/影视", "/影视/群星渡口 全集"}
	})
	a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: old, Title: "群星渡口", Source: "tmdb", SourceID: "7"})
	a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影视", Name: next, Title: "早就删掉的那部"})
	a.foot.h.Add("video", "/影视", old, "2026-05-20", 60, false, time.Now())
	a.news.Observe(store.Followed{Kind: "video", Dir: "/影视", Name: old, Parts: []store.FollowedPart{{ID: "甲"}}}, time.Now())
	a.news.Observe(store.Followed{Kind: "video", Dir: "/影视", Name: old, Parts: []store.FollowedPart{{ID: "甲"}, {ID: "乙"}}}, time.Now())
	a.news.SetPlan(3, store.Plan{URL: a.o.Store.Lumibox().URL, Connection: a.o.Store.Lumibox().Connection, Created: 9, Dst: "/影视", Folder: old, Done: true})
	key := workKey("video", "/影视", old)
	var saved []byte
	book, _ := memory.Open([]byte(`{"version":1,"items":[{"id":"a","kind":"thought","text":"x","work":"`+key+`","part":"^群星渡口 全集 第07话.mkv"}],"works":[{"key":"`+key+`","title":"群星渡口","part":"Season 01/群星渡口 S01E01.mkv"}]}`), func(b []byte) error { saved = b; return nil })
	a.onRename = book.Renamed

	code, out := retitle(t, a, "video", "/影视", old, " 星海摆渡人 ", "2023")
	if code != 200 || out.State != "done" || out.Name != next || len(out.Kept) != 0 {
		t.Fatalf("应该改好了：%d %+v", code, out)
	}
	eq(t, "交给 Lumibox 的", f.sent, old+" → "+next, "  群星渡口 全集 第06话.mp4 → 星海摆渡人 第06话.mp4", "  Season 01/群星渡口 S01E01.mkv → 星海摆渡人 S01E01.mkv",
		"  Season 01/群星渡口 S01E01.chs.srt → 星海摆渡人 S01E01.chs.srt", "群星渡口 全集 第07话.mkv → 星海摆渡人 (2023) 第07话.mkv", "群星渡口 全集-poster.jpg → 星海摆渡人 (2023)-poster.jpg")
	eq(t, "旁边的", f.names("/影视"), next+"/", next+" 第07话.mkv", next+"-poster.jpg", "群星渡口外传/", "别的.mp4")
	eq(t, "里面的", f.names("/影视/"+next), "Season 01/", "Other/", "星海摆渡人 第06话.mp4", "群星渡口外传.mp4", "群星渡口2.mp4", "说明.txt", "poster.jpg")
	st := h.st.Get()
	if st.Progress[0] != ref(next, "Season 01/星海摆渡人 S01E01.mkv") || st.Progress[1].Name != "群星渡口外传" || st.Favorites[0].Name != next || st.Tweaks[0].Name != next || st.AgentRes.Dirs[1] != "/影视/"+next {
		t.Fatalf("进度、收藏这些没跟上：%+v", st)
	}
	if in, ok := a.o.Infos.Get("video", "/影视", next); !ok || in.SourceID != "7" || in.Title != "星海摆渡人" || in.Year != "2023" {
		t.Fatalf("资料没跟上：%+v", in)
	}
	if _, works, _ := a.foot.h.View(); works[0].Name != next {
		t.Fatalf("足迹没跟上：%+v", works)
	}
	if u := a.news.Updates(); len(u) != 1 || u[0].Name != next || a.news.Plans()["3"].Folder != next {
		t.Fatalf("追更和下载计划没跟上：%+v %+v", u, a.news.Plans())
	}
	now := workKey("video", "/影视", next)
	if v := book.View(); v.Items[0].Work != now || v.Items[0].Part != "^"+next+" 第07话.mkv" || v.Works[0].Key != now || v.Works[0].Part != "Season 01/星海摆渡人 S01E01.mkv" || saved == nil {
		t.Fatalf("记忆没跟上：%+v", v)
	}
	rec := httptest.NewRecorder()
	a.item(rec, httptest.NewRequest("GET", "/api/v1/item?kind=video&name="+url.QueryEscape(next), nil))
	if !strings.Contains(rec.Body.String(), `"part":"Season 01/星海摆渡人 S01E01.mkv"`) {
		t.Fatalf("改名后的详情页：%s", rec.Body)
	}

	// 名字一样，没有要改的：不去麻烦 Lumibox
	f.sent = nil
	if code, out := retitle(t, a, "video", "/影视", next, "星海摆渡人", "2023"); code != 200 || out.State != "done" || f.sent != nil {
		t.Fatalf("没有要改的：%d %+v %v", code, out, f.sent)
	}
}

func TestTitleRenameFanart(t *testing.T) {
	files := []lumibox.Entry{{Name: "归途-fanart.mkv"}, {Name: "归途-fanart.jpg"}, {Name: "归途.mkv"}}
	if plan := renamePlan(target{kind: "video", e: files[0]}, "归航", "", "", "", files, nil); len(plan.Beside) != 0 {
		t.Errorf("同名图片不能跟错影片：%+v", plan.Beside)
	}
	f, _, a := newRenames(t, map[string][]string{
		"/影视": {"雾港.mkv", "雾港-Fanart.PNG", "雾港-backdrop.jpg", "雾港外传-fanart.jpg", "fanart.jpg", "归途.mkv", "归途-fanart.mkv", "归途-fanart.jpg"},
	})
	if code, out := retitle(t, a, "video", "/影视", "雾港.mkv", "星港", "2021"); code != 200 || out.State != "done" {
		t.Fatalf("带横图改名：%d %+v", code, out)
	}
	if code, out := retitle(t, a, "video", "/影视", "归途.mkv", "归航", ""); code != 200 || out.State != "done" {
		t.Fatalf("重名横图：%d %+v", code, out)
	}
	eq(t, "只改自己的横图", f.names("/影视"), "星港 (2021).mkv", "星港 (2021)-Fanart.PNG", "星港 (2021)-backdrop.jpg", "雾港外传-fanart.jpg", "fanart.jpg", "归航.mkv", "归途-fanart.mkv", "归途-fanart.jpg")
}

func TestTitleRenameFile(t *testing.T) {
	f, h, a := newRenames(t, map[string][]string{
		"/影视": {"雾港.mkv", "雾港.mp4", "雾港.chs.srt", "雾港-poster.jpg", "雾港.jpg", "雾港.nfo", "雾港.2.mkv", "雾港来信.mkv", "雾港来信.srt", "雾港 花絮.mkv", "旧城 (2020)/", "归途.webm"},
	})
	h.st.Update(func(s *store.State) {
		s.Progress = []store.Progress{{Kind: "video", Dir: "/影视", Name: "雾港.mp4", Pos: 3}}
	})
	if code, out := retitle(t, a, "video", "", "雾港.mkv", "雾港: 归航?", "2021"); code != 200 || out.State != "done" || out.Name != "雾港 - 归航？ (2021).mkv" {
		t.Fatalf("单个文件：%d %+v", code, out)
	}
	const n = "雾港 - 归航？ (2021)"
	eq(t, "改完", f.names("/影视"), n+".mkv", n+".mp4", n+".chs.srt", n+"-poster.jpg", n+".jpg", n+".nfo", "雾港.2.mkv", "雾港来信.mkv", "雾港来信.srt", "雾港 花絮.mkv", "旧城 (2020)/", "归途.webm")
	if got := h.st.Get().Progress[0].Name; got != n+".mp4" {
		t.Fatalf("别的格式的进度没跟上：%s", got)
	}
	// 重名：同名的文件夹、去掉扩展名以后同名的都算
	for _, title := range []string{"旧城|2020", "归途|"} {
		title, year, _ := strings.Cut(title, "|")
		if code, _ := retitle(t, a, "video", "", "雾港来信.mkv", title, year); code != http.StatusConflict {
			t.Fatalf("改成 %s 应该说重名：%d", title, code)
		}
	}
	for _, c := range [][2]string{{"", ""}, {" ^. ", ""}, {strings.Repeat("长", 31), ""}, {"雾", "21"}, {"雾", "20211"}} {
		if code, _ := retitle(t, a, "video", "", "雾港来信.mkv", c[0], c[1]); code != http.StatusBadRequest {
			t.Errorf("%v 应该不收：%d", c, code)
		}
	}
	if code, _ := retitle(t, a, "video", "/别处", "雾港来信.mkv", "雾", ""); code != http.StatusNotFound {
		t.Fatalf("库以外的不能改：%d", code)
	}
	if code, _ := retitle(t, a, "video", "", "../雾港来信.mkv", "雾", ""); code != http.StatusNotFound {
		t.Fatalf("名字里不能带路径：%d", code)
	}
}

// 没改成的：记录和实际的名字一致，说得出原因。
func TestTitleRenamePartly(t *testing.T) {
	tree := func() map[string][]string {
		return map[string][]string{"/影视": {"雾港来信/", "雾港来信 第2话.mkv"}, "/影视/雾港来信": {"雾港来信 第1话.mkv", "雾港来信 第3话.mkv", "归航 第3话.mkv"}}
	}
	start := func(t *testing.T) (*fakeRenames, *harness, *lb) {
		f, h, a := newRenames(t, tree())
		h.st.Update(func(s *store.State) {
			s.Progress = []store.Progress{{Kind: "video", Dir: "/影视", Name: "雾港来信", Part: "^雾港来信 第2话.mkv"}, {Kind: "video", Dir: "/影视", Name: "雾港来信", Part: "雾港来信 第3话.mkv"}}
		})
		return f, h, a
	}
	parts := func(h *harness) (out []string) {
		for _, p := range h.st.Get().Progress {
			out = append(out, p.Name+"|"+p.Part)
		}
		return out
	}
	t.Run("旁边的一个没改成", func(t *testing.T) {
		f, h, a := start(t)
		f.fail["雾港来信 第2话.mkv"] = "网盘拒绝了"
		_, out := retitle(t, a, "video", "", "雾港来信", "归航", "")
		if out.State != "partial" || out.Name != "归航" || len(out.Kept) != 2 || out.Kept[0] != (store.Kept{Name: "雾港来信 第3话.mkv", Code: "exists"}) || out.Kept[1] != (store.Kept{Name: "雾港来信 第2话.mkv", Code: "failed", Detail: "网盘拒绝了"}) {
			t.Fatalf("要说清哪个没改成：%+v", out)
		}
		eq(t, "进度", parts(h), "归航|^雾港来信 第2话.mkv", "归航|雾港来信 第3话.mkv")
	})
	t.Run("文件夹没改成", func(t *testing.T) {
		f, h, a := start(t)
		f.fail["雾港来信"] = "没有权限"
		_, out := retitle(t, a, "video", "", "雾港来信", "归航", "")
		if out.State != "failed" || out.Name != "雾港来信" || out.Error.Code != "rename_failed" || out.Error.Detail != "没有权限" {
			t.Fatalf("没改成：%+v", out)
		}
		eq(t, "进度", parts(h), "雾港来信|^归航 第2话.mkv", "雾港来信|雾港来信 第3话.mkv")
	})
	t.Run("新旧都在", func(t *testing.T) {
		f, h, a := start(t)
		f.both = true
		_, out := retitle(t, a, "video", "", "雾港来信", "归航", "")
		if out.State != "failed" || out.Error.Code != "rename_both" || out.Name != "雾港来信" {
			t.Fatalf("两个都在不算改成：%+v", out)
		}
		eq(t, "进度", parts(h), "雾港来信|^雾港来信 第2话.mkv", "雾港来信|雾港来信 第3话.mkv")
	})
	t.Run("旧版的 Lumibox", func(t *testing.T) {
		f, _, a := start(t)
		f.old = true
		code, _ := retitle(t, a, "video", "", "雾港来信", "归航", "")
		if code != http.StatusConflict || len(a.news.Renames()) != 0 {
			t.Fatalf("旧版要说清楚，什么都不动：%d %+v", code, a.news.Renames())
		}
		eq(t, "目录", f.names("/影视"), tree()["/影视"]...)
		eq(t, "发出去的", f.sent)
	})
	t.Run("没有权限", func(t *testing.T) {
		f, _, a := start(t)
		f.deny = true
		rec := httptest.NewRecorder()
		a.titleRename(rec, httptest.NewRequest("POST", "/api/v1/title/rename", strings.NewReader(`{"kind":"video","dir":"","name":"雾港来信","title":"归航","year":""}`)))
		if !strings.Contains(rec.Body.String(), "lumibox_forbidden") || len(a.news.Renames()) != 0 {
			t.Fatalf("要说没有权限，也不留着这次改名：%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("没有回话", func(t *testing.T) {
		f, h, a := start(t)
		f.mute = true
		if _, out := retitle(t, a, "video", "", "雾港来信", "归航", ""); out.State != "partial" || out.Name != "归航" {
			t.Fatalf("收下了没回话的，照实际的名字看：%+v", out)
		}
		eq(t, "进度", parts(h), "归航|^归航 第2话.mkv", "归航|雾港来信 第3话.mkv")
	})
}

// 改得很久：先回 running；期间不能再改、不能追更；Aleph 重启以后接着跟。
func TestTitleRenameResume(t *testing.T) {
	f, h, a := newRenames(t, map[string][]string{"/影视": {"雾港来信/", "别的/"}, "/影视/雾港来信": {"雾港来信 第1集.mkv"}, "/影视/别的": {"a.mkv"}})
	h.st.Update(func(s *store.State) {
		s.Progress = []store.Progress{{Kind: "video", Dir: "/影视", Name: "雾港来信", Part: "雾港来信 第1集.mkv", Updated: time.Now().Unix()}}
	})
	renameWait, f.hold = 30*time.Millisecond, true
	_, out := retitle(t, a, "video", "", "雾港来信", "归航", "2021")
	if out.State != "running" || out.Name != "雾港来信" || out.To != "归航 (2021)" || out.ID == "" {
		t.Fatalf("还在改：%+v", out)
	}
	if code, _ := retitle(t, a, "video", "", "雾港来信", "又改", ""); code != http.StatusConflict {
		t.Fatalf("没做完不能再改：%d", code)
	}
	files := func(a *lb, p, name string) string {
		rec := httptest.NewRecorder()
		a.rename(rec, httptest.NewRequest("POST", "/api/v1/files/rename", strings.NewReader(`{"path":"`+p+`","name":"`+name+`"}`)))
		return rec.Body.String()
	}
	if s := files(a, "/影视/雾港来信/雾港来信 第1集.mkv", "x.mkv"); !strings.Contains(s, "rename_busy") {
		t.Fatalf("文件页也不能改：%s", s)
	}
	if s := files(a, "/影视/别的", "别的呀"); strings.Contains(s, "error") {
		t.Fatalf("别的不受影响：%s", s)
	}

	// 保留任务还在跑时的快照。等原来的跟踪退出才恢复快照，避免两个实例同时改写同一份记录。
	pending, progress := a.news.Renames()[0], h.st.Get().Progress
	f.finish()
	for i := 0; a.news.Renames()[0].Ended == 0 && i < 400; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if a.news.Renames()[0].Ended == 0 || pending.State != "running" {
		t.Fatal("没有等到原来的任务结束，或快照里已经不是运行中的任务")
	}
	if err := h.st.Update(func(s *store.State) { s.Progress = progress }); err != nil {
		t.Fatal(err)
	}
	if err := a.news.PutRename(pending); err != nil {
		t.Fatal(err)
	}

	// 重启：只从盘上的未完成记录恢复，远端已经改完。
	b := newLB(Options{Store: h.st})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go b.renameLoop(ctx)
	state := func() (o renameOut) {
		req := httptest.NewRequest("GET", "/x", nil)
		req.SetPathValue("id", out.ID)
		rec := httptest.NewRecorder()
		b.titleRenameState(rec, req)
		json.Unmarshal(rec.Body.Bytes(), &o)
		return o
	}
	for i := 0; state().State == "running" && i < 400; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if o := state(); o.State != "done" || o.Name != "归航 (2021)" {
		t.Fatalf("接着跟完：%+v", o)
	}
	if p := h.st.Get().Progress[0]; p.Name != "归航 (2021)" || p.Part != "归航 第1集.mkv" {
		t.Fatalf("进度没跟上：%+v", p)
	}
}

// 有下载正往里存时不让改；任务号重用的、下完的不算。
func TestTitleRenameDownloading(t *testing.T) {
	f, _, a := newRenames(t, map[string][]string{"/影视": {"雾港来信/"}, "/影视/雾港来信": {"雾港来信 第1集.mkv"}})
	f.busy = []lumibox.Task{{ID: 70, Kind: "offline", State: "running", CreatedAt: 100}}
	a.news.SetPlan(70, store.Plan{URL: a.o.Store.Lumibox().URL, Connection: a.o.Store.Lumibox().Connection, Created: 100, Dst: "/影视", Folder: "雾港来信"})
	if code, _ := retitle(t, a, "video", "", "雾港来信", "归航", ""); code != http.StatusConflict {
		t.Fatalf("正在往里存，不能改：%d", code)
	}
	rec := httptest.NewRecorder()
	a.rename(rec, httptest.NewRequest("POST", "/api/v1/files/rename", strings.NewReader(`{"path":"/影视/雾港来信","name":"归航"}`)))
	if !strings.Contains(rec.Body.String(), "rename_downloading") {
		t.Fatalf("文件页也一样：%s", rec.Body)
	}
	f.older, f.busy = f.busy, nil
	if code, _ := retitle(t, a, "video", "", "雾港来信", "归航", ""); code != http.StatusConflict {
		t.Fatalf("任务不在最近列表里但还在下，不能改：%d", code)
	}
	f.older[0].CreatedAt = 200 // 编号给了别的任务
	if code, out := retitle(t, a, "video", "", "雾港来信", "归航", ""); code != 200 || out.State != "done" || a.news.Plans()["70"].Folder != "归航" {
		t.Fatalf("不是那个任务，可以改：%d %+v", code, out)
	}
}

// 里面的文件叫什么：旧文件夹写了年份的照旧带着，没写的集不加、电影加；片名换了年份没换的也对。
func TestRenamePlanInside(t *testing.T) {
	for _, c := range [][5]string{ // 旧文件夹、资料里的片名、在哪一层、旧文件、新文件
		{"雾港", "", "", "雾港.mkv", "归航 (2021).mkv"},
		{"雾港", "", "", "雾港 - 2160p.mkv", "归航 (2021) - 2160p.mkv"},
		{"雾港", "", "Season 01", "雾港 S01E02.chs.srt", "归航 S01E02.chs.srt"},
		{"雾港", "", "", "雾港 第3集.mp4", "归航 第3集.mp4"},
		{"雾港 (2020)", "", "", "雾港 (2020).mkv", "归航 (2021).mkv"},
		{"雾港 (2020)", "", "Season 01", "雾港 S01E02.mkv", "归航 S01E02.mkv"},
		{"Fog.Harbor.2020", "雾港", "", "雾港-poster.jpg", "归航-poster.jpg"},
		{"Fog.Harbor.2020", "雾港", "", "Fog.Harbor.2020.1080p.mkv", "归航 (2021).1080p.mkv"},
		{"雾港", "", "", "雾港2.mkv", ""},
	} {
		in := map[string][]lumibox.Entry{c[2]: {{Name: c[3]}}}
		r := renamePlan(target{kind: "video", dir: "/影视", e: lumibox.Entry{Name: c[0], IsDir: true}}, "归航", "2021", "", c[1], nil, in)
		got := ""
		if len(r.Inside) > 0 {
			got = r.Inside[0].To
		}
		if got != c[4] || r.New != "归航 (2021)" {
			t.Errorf("%v → %q", c, got)
		}
	}
}

// 漫画、小说：文件夹是“书名 (作者)”，里面的卷和话只写书名，整本的和文件夹同名。
func TestRenamePlanBook(t *testing.T) {
	for _, c := range [][6]string{ // 类型、旧文件夹、资料里的书名、新作者、旧文件、新文件
		{"novel", "长夜行", "", "某某", "长夜行.epub", "归航 (某某).epub"},
		{"novel", "长夜行", "", "某某", "长夜行 Vol.01.epub", "归航 Vol.01.epub"},
		{"novel", "长夜行", "", "某某", "长夜行 番外.txt", "归航 番外.txt"},
		{"novel", "长夜行 (甲某)", "", "某某", "长夜行 (甲某).txt", "归航 (某某).txt"},
		{"novel", "长夜行 (甲某)", "", "某某", "长夜行 (甲某) (2).txt", "归航 (某某) (2).txt"},
		{"novel", "长夜行 (甲某)", "", "某某", "长夜行 第3卷 渡口.txt", "归航 第3卷 渡口.txt"},
		{"novel", "长夜行 (甲某)", "", "", "长夜行.txt", "归航.txt"},
		{"novel", "长夜行 (甲某)", "", "某某", "长夜行外传.txt", ""},
		{"novel", "长夜行 (甲某)", "", "某某", "简介.txt", ""},
		{"comic", "星港漫游 (甲某)", "", "某某", "星港漫游 Ch.007.5/", "归航 Ch.007.5"},
		{"comic", "星港漫游 (甲某)", "", "某某", "第07话/", ""},
		{"comic", "[某组] 星港漫游", "星港漫游", "某某", "星港漫游 Vol.01.cbz", "归航 Vol.01.cbz"},
		{"comic", "[某组] 星港漫游", "星港漫游", "某某", "[某组] 星港漫游 Vol.01.cbz", "归航 Vol.01.cbz"},
	} {
		name, isDir := strings.CutSuffix(c[4], "/")
		r := renamePlan(target{kind: c[0], dir: "/书", e: lumibox.Entry{Name: c[1], IsDir: true}}, "归航", "", c[3], c[2], nil, map[string][]lumibox.Entry{"": {{Name: name, IsDir: isDir}}})
		got := ""
		if len(r.Inside) > 0 {
			got = r.Inside[0].To
		}
		want := "归航"
		if c[3] != "" {
			want += " (" + c[3] + ")"
		}
		if got != c[5] || r.New != want {
			t.Errorf("%v → %q，文件夹 %q", c, got, r.New)
		}
	}
	r := renamePlan(target{kind: "novel", dir: "/书", e: lumibox.Entry{Name: "长夜行.epub"}}, "归航", "", "某某", "", []lumibox.Entry{{Name: "长夜行.epub"}, {Name: "长夜行.txt"}, {Name: "长夜行外传.txt"}}, nil)
	if r.New != "归航 (某某).epub" || len(r.Beside) != 1 || r.Beside[0].To != "归航 (某某).txt" {
		t.Errorf("单独的一个文件：%+v", r)
	}
}

// 一部漫画改名：话的文件夹、进度、收藏一起跟着走；作者重新清理过。
func TestTitleRenameComic(t *testing.T) {
	f, h, a := newRenames(t, map[string][]string{
		"/漫画":      {"星港漫游/", "星港漫游 第08话.cbz", "星港漫游外传/"},
		"/漫画/星港漫游": {"星港漫游 Ch.007.5/", "星港漫游 Vol.01.cbz", "poster.jpg"},
		"/漫画/星港漫游/星港漫游 Ch.007.5": {"001.jpg"},
	})
	h.st.Update(func(s *store.State) {
		s.Progress = []store.Progress{{Kind: "comic", Dir: "/漫画", Name: "星港漫游", Part: "星港漫游 Ch.007.5", Pos: 1, Total: 9}}
		s.Favorites = []store.Favorite{{Kind: "comic", Dir: "/漫画", Name: "星港漫游"}}
	})
	rec := httptest.NewRecorder()
	a.titleRename(rec, httptest.NewRequest("POST", "/api/v1/title/rename", strings.NewReader(`{"kind":"comic","dir":"","name":"星港漫游","title":"归航","author":"林某×陈某"}`)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"state":"done"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	eq(t, "漫画库", f.names("/漫画"), "归航 (林某)/", "归航 (林某) 第08话.cbz", "星港漫游外传/")
	eq(t, "里面", f.names("/漫画/归航 (林某)"), "归航 Ch.007.5/", "归航 Vol.01.cbz", "poster.jpg")
	eq(t, "一话", f.names("/漫画/归航 (林某)/归航 Ch.007.5"), "001.jpg")
	st := h.st.Get()
	if p := st.Progress[0]; p.Name != "归航 (林某)" || p.Part != "归航 Ch.007.5" || st.Favorites[0].Name != "归航 (林某)" {
		t.Errorf("记录没跟着走：%+v %+v", p, st.Favorites)
	}
}

// “会改成”和真的改算出来的一样，而且什么都不动。
func TestTitleRenamePreview(t *testing.T) {
	f, _, a := newRenames(t, map[string][]string{
		"/影视":           {"movie/", "旧城 (2020)/", "movie-poster.jpg"},
		"/影视/movie":     {"movie.mkv", "movie.chs.srt", "movie.nfo", "poster.jpg"},
		"/影视/旧城 (2020)": {"旧城 (2020).mkv"},
		"/漫画":           {"星港漫游/"},
		"/漫画/星港漫游":      {"星港漫游 Vol.01.cbz", "cover.jpg"},
	})
	ask := func(in map[string]string) (int, string) {
		rec := call(a.titleRenamePreview, "POST", "/x", in)
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}
	for _, c := range []struct {
		in   map[string]string
		code int
		want string
	}{
		{map[string]string{"kind": "video", "name": "movie", "title": "雾港: 来信", "year": "2021"}, 200, `{"files":3,"kept":0,"state":"ok","to":"雾港 - 来信 (2021)"}`},
		{map[string]string{"kind": "video", "name": "movie", "title": "旧城", "year": "2020"}, 200, `{"files":3,"kept":0,"state":"exists","to":"旧城 (2020)"}`},
		{map[string]string{"kind": "video", "name": "旧城 (2020)", "title": "旧城", "year": "2020"}, 200, `{"files":0,"kept":0,"state":"same","to":"旧城 (2020)"}`},
		{map[string]string{"kind": "comic", "name": "星港漫游", "title": "星港漫游", "author": "林某"}, 200, `{"files":0,"kept":0,"state":"ok","to":"星港漫游 (林某)"}`},
		{map[string]string{"kind": "video", "name": "movie", "title": " "}, 400, `bad_work_title`},
		{map[string]string{"kind": "video", "name": "movie", "title": "雾", "year": "21"}, 400, `bad_year`},
		{map[string]string{"kind": "video", "name": "没有的", "title": "雾"}, 404, `not_found`},
	} {
		if code, s := ask(c.in); code != c.code || !strings.Contains(s, c.want) {
			t.Errorf("%v：%d %s", c.in, code, s)
		}
	}
	if len(f.sent) != 0 || len(a.news.Renames()) != 0 {
		t.Fatalf("只是看看，不能动：%v", f.sent)
	}
	// 作品正好叫 movie：里面固定叫 movie.nfo、poster.jpg 的不动
	if code, out := retitle(t, a, "video", "/影视", "movie", "雾港来信", "2021"); code != 200 || out.State != "done" {
		t.Fatalf("%d %+v", code, out)
	}
	eq(t, "里面的", f.names("/影视/雾港来信 (2021)"), "雾港来信 (2021).mkv", "雾港来信 (2021).chs.srt", "movie.nfo", "poster.jpg")

	// 文件夹的名字不用改、只是资料里的标题不一样：标题也换成写的
	a.o.Infos.Put(store.Info{Kind: "comic", Dir: "/漫画", Name: "星港漫游", Title: "Harbor Roam", Author: "旧的", SourceID: "5"})
	if code, _ := retitle(t, a, "comic", "/漫画", "星港漫游", "星港漫游", ""); code != 200 {
		t.Fatal(code)
	}
	if in, _ := a.o.Infos.Get("comic", "/漫画", "星港漫游"); in.Title != "星港漫游" || in.Author != "旧的" || in.SourceID != "5" {
		t.Fatalf("资料里的标题：%+v", in)
	}
}
