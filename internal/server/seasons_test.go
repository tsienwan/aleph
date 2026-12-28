package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

func TestVideoSetCards(t *testing.T) {
	d := newDrive(t, map[string][]lumibox.Entry{
		"/影视":              files("雾港/", "长剧/"),
		"/影视二":             {},
		"/影视/雾港":           files("雾港.mkv", "雾港.mp4", "雾港 - 2160p.mp4", "poster.jpg", "movie.nfo"),
		"/影视/长剧":           files("Season 01/"),
		"/影视/长剧/Season 01": files("长剧 S01E01.mkv", "长剧 S01E02.mkv"),
	})
	a := infoHarness(t, d)
	if err := a.o.Store.Update(func(st *store.State) {
		st.Progress = []store.Progress{
			{Kind: "video", Dir: "/影视", Name: "雾港", Part: "雾港.mkv", Pos: 300, Total: 1200},
			{Kind: "video", Dir: "/影视", Name: "长剧", Part: "Season 01/长剧 S01E01.mkv", Pos: 300, Total: 1200},
		}
	}); err != nil {
		t.Fatal(err)
	}
	check := func(known bool) []Item {
		t.Helper()
		var library struct{ Items, Continue []Item }
		rec := call(a.media, "GET", "/api/v1/media?kind=video", nil)
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &library) != nil || len(library.Items) != 2 || len(library.Continue) != 2 {
			t.Fatalf("片库或续看错误：%s", rec.Body)
		}
		for _, it := range slices.Concat(library.Items, library.Continue, a.recents(t.Context(), 12)) {
			if it.Multiple != (known && it.ID == "长剧") {
				t.Fatalf("叠层判断错误：%+v", it)
			}
		}
		return library.Items
	}
	items := check(false)
	if len(d.lists) != 2 {
		t.Fatalf("片库不应额外列出子目录：%v", d.lists)
	}
	for _, it := range items {
		target, err := a.lookup(t.Context(), it.Kind, it.Dir, it.ID)
		if err != nil || !it.Folder {
			t.Fatalf("目录识别错误：%+v %v", it, err)
		}
		if _, err := a.parts(t.Context(), target); err != nil {
			t.Fatal(err)
		}
	}
	check(true)
	cfg := a.o.Store.Lumibox()
	if err := a.o.Infos.Put(store.Info{Kind: "video", Connection: cfg.Connection, Dir: "/影视", Name: "雾港", Source: "tmdb", SourceID: "movie:1", Title: "雾港"}); err != nil {
		t.Fatal(err)
	}
	film, err := a.lookup(t.Context(), "video", "/影视", "雾港")
	if err != nil {
		t.Fatal(err)
	}
	a.rememberVideoSet(film, []part{{ID: "雾港.mkv"}, {ID: "雾港 预告片.mp4"}})
	check(true)
	cfg.User = "other"
	if err := a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	check(false)
}

func TestSeasonDir(t *testing.T) {
	for name, want := range map[string]int{"Season 1": 1, "Season 01": 1, "season 12": 12, "S01": 1, "s2": 2, "第一季": 1, "第1季": 1, "第 十二 季": 12, "Specials": 0, "Season 00": 0,
		"Other": -1, "Subs": -1, "Season": -1, "第二季 花絮": -1, "S": -1, "Season 1 Extras": -1, "群星渡口 第二季": -1, "..": -1, "": -1} {
		n, ok := names.ReadSeasonFolder(name)
		if ok != (want >= 0) || ok && n != want {
			t.Errorf("%q：%d %v，应该是 %d", name, n, ok, want)
		}
	}
	for id, want := range map[string]bool{"": true, "第1集.mp4": true, "Season 01/群星渡口 S01E01.mkv": true, "Specials/a.mkv": true,
		"Season 01/": false, "Season 01/..": false, "../a.mkv": false, "Season 01/x/a.mkv": false, "Other/a.mkv": false, "/a.mkv": false, "Season 01\\a.mkv": false, "Season 01/a\\b.mkv": false} {
		if validPart("video", id) != want {
			t.Errorf("编号 %q 应该是 %v", id, want)
		}
	}
	if validPart("comic", "Season 01/a.cbz") || validPart("novel", "Season 01/a.txt") {
		t.Error("只有视频认季文件夹")
	}
}

func TestEpisodeOf(t *testing.T) {
	no := epNo{}
	for stem, want := range map[string]epNo{
		"群星渡口 S01E02": {1, 2, 2}, "Ferry.of.Stars.S01.E02.1080p": {1, 2, 2}, "群星渡口S01EP02": {1, 2, 2}, "Ferry 1x02": {1, 2, 2},
		"S01E01-E02": {1, 1, 2}, "S01E01E02": {1, 1, 2}, "S01E01-02": {1, 1, 2}, "S01E01-1080p": {1, 1, 1}, "群星渡口 S00E01": {0, 1, 1}, "群星渡口 S01E07 - 2160p": {1, 7, 7},
		"第十二集": {-1, 12, 12}, "群星渡口 第二季 第05集": {2, 5, 5}, "第１２话": {-1, 12, 12}, "EP05": {-1, 5, 5}, "群星渡口 E05": {-1, 5, 5},
		"[某组][纸鸢物语][05v2][1080P]": {-1, 5, 5}, "[某组][纸鸢物语][12 END]": {-1, 12, 12}, "[某组] 纸鸢物语 - 05 [1080p]": {-1, 5, 5}, "[某组] 纸鸢物语 - 1085": {-1, 1085, 1085}, "05": {-1, 5, 5},
		"07.5": no, "第07.5集": no, "纸鸢物语 - 07.5": no, "[1080p]": no, "1920x1080": no, "[2021]": no, "群星渡口 花絮": no,
		// 和下载时起名字的规则一样：连着的两集是双集；文件夹是“群星渡口”时，“群星渡口2”是第 2 集
		"S01E01 S01E02": {1, 1, 2}, "群星渡口2": {-1, 2, 2}, "群星渡口 01-12": no, "群星渡口 番外 01": no, "群星渡口 2023": no,
	} {
		e, _, ok := episodeOf("群星渡口 (2023)", stem+".mkv")
		if ok != (want != no) || ok && e != want {
			t.Errorf("%q：%+v %v，应该是 %+v", stem, e, ok, want)
		}
	}
	for id, want := range map[string]string{
		"Season 01/群星渡口 S01E07.mkv": "S01E07", "Season 01/群星渡口 S01E07 - 2160p.mkv": "S01E07 · 2160p", "Season 01/群星渡口 S01E07 - 2160p (2).mkv": "S01E07 · 2160p (2)",
		"Season 01/Ferry.of.Stars.S01E07.1080p.WEB-DL.x264-GRP.mkv": "S01E07", "Season 02/05.mkv": "S02E05", "第二季/第05集 归途.mp4": "S02E05 · 归途",
		"Season 01/群星渡口 S01E01-E02.mkv": "S01E01-E02", "Season 01/群星渡口 花絮.mkv": "群星渡口 花絮",
	} {
		if got := partTitle("群星渡口 (2023)", id); got != want {
			t.Errorf("%q 的标题是 %q，应该是 %q", id, got, want)
		}
	}
	if got := partTitle("群星渡口", "群星渡口 S01E07.mkv"); got != "群星渡口 S01E07" {
		t.Errorf("平铺的文件标题照旧：%q", got)
	}
}

// treeLumibox 是一个目录树可以随时改的假 Lumibox：键是目录，值是里面的名字，以 / 结尾的是文件夹。
type treeLumibox struct {
	mu   sync.Mutex
	dirs map[string][]string
	down map[string]bool // 读不到的目录
	seen []string        // 列过哪些目录
	file atomic.Value    // 最近一次取的文件
	mux  *http.ServeMux
}

func (l *treeLumibox) set(dir string, names ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dirs[dir] = names
}

func (l *treeLumibox) lists() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.seen
	l.seen = nil
	return out
}

func newTree(t *testing.T, dirs map[string][]string) (*treeLumibox, *harness) {
	t.Helper()
	l := &treeLumibox{dirs: dirs, down: map[string]bool{}, mux: http.NewServeMux()}
	l.mux.HandleFunc("GET /api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		dir := r.URL.Query().Get("path")
		l.seen = append(l.seen, dir)
		names, ok := l.dirs[dir]
		switch {
		case l.down[dir]:
			w.WriteHeader(http.StatusBadGateway)
			return
		case !ok:
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":{"code":"not_found","message":"目录不存在"}}`))
			return
		}
		items := []lumibox.Entry{}
		for _, n := range names {
			name, isDir := strings.CutSuffix(n, "/")
			items = append(items, lumibox.Entry{Name: name, IsDir: isDir, Size: 5, Mtime: 9})
		}
		json.NewEncoder(w).Encode(map[string]any{"items": items, "write": true})
	})
	l.mux.HandleFunc("GET /d/", func(w http.ResponseWriter, r *http.Request) {
		l.file.Store(r.URL.Path)
		w.Write([]byte("WHOLE"))
	})
	s := httptest.NewServer(l.mux)
	t.Cleanup(s.Close)
	h := newHarness(t)
	h.st.SetLumibox(store.Lumibox{URL: s.URL, Token: testToken, Libraries: store.Libraries{Video: []string{"/影视"}, Comic: []string{"/漫画"}}})
	return l, h
}

type itemOut struct {
	Parts    []part
	Progress *struct{ Part string }
	Finished bool
}

func itemOf(t *testing.T, h *harness, kind, name string) (out itemOut) {
	t.Helper()
	rec := h.do("GET", "/api/v1/item?kind="+kind+"&name="+url.QueryEscape(name), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("打开 %s：%d %s", name, rec.Code, rec.Body)
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func watched(t *testing.T, h *harness, name, part string) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"kind": "video", "name": name, "part": part, "pos": 1200, "total": 1200})
	if rec := h.do("PUT", "/api/v1/progress", string(b)); rec.Code != http.StatusOK {
		t.Fatalf("记 %s 的进度：%d %s", part, rec.Code, rec.Body)
	}
}

func partList(list []part) (out []string) {
	for _, p := range list {
		s := p.ID + "|" + p.Title
		if p.Same {
			s += "|同"
		}
		out = append(out, s)
	}
	return out
}

func TestSeasonFolders(t *testing.T) {
	l, h := newTree(t, map[string][]string{
		"/影视":                          {"群星渡口 (2023)/", "群星渡口 (2023) 第99话.mkv"},
		"/影视/群星渡口 (2023)":              {"Specials/", "Season 02/", "Season 01/", "Other/", "Subs/", "第10集.mp4", "预告.mp4", "poster.jpg"},
		"/影视/群星渡口 (2023)/Season 01":    {"群星渡口 S01E11.mkv", "群星渡口 S01E02 - 2160p.mkv", "群星渡口 S01E02.mkv", "群星渡口 S01E01.mkv", "群星渡口 S01E01.chs.srt", ".tmp.mkv"},
		"/影视/群星渡口 (2023)/Season 02":    {"01.mkv"},
		"/影视/群星渡口 (2023)/Specials":     {"群星渡口 S00E01.mkv"},
		"/影视/群星渡口 (2023)/Other":        {"花絮.mkv"},
		"/影视/群星渡口 (2023)/Season 01/深处": {"a.mkv"},
	})
	const work = "群星渡口 (2023)"
	want := []string{
		"Season 01/群星渡口 S01E01.mkv|S01E01", "Season 01/群星渡口 S01E02.mkv|S01E02", "Season 01/群星渡口 S01E02 - 2160p.mkv|S01E02 · 2160p|同", "第10集.mp4|第10集", "Season 01/群星渡口 S01E11.mkv|S01E11",
		"^群星渡口 (2023) 第99话.mkv|第99话", "Season 02/01.mkv|S02E01", "Specials/群星渡口 S00E01.mkv|S00E01", "预告.mp4|预告",
	}
	if got := partList(itemOf(t, h, "video", work).Parts); !slices.Equal(got, want) {
		t.Fatalf("列出来的集不对：\n%s\n应该是：\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// 截封面用第一季的，不用排在前面的特别篇
	a := newLB(Options{Store: h.st})
	cl := lumibox.New(h.st.Lumibox().URL, testToken)
	inside, err := a.list(context.Background(), cl, "/影视/"+work)
	if err != nil {
		t.Fatal(err)
	}
	if dir, list, err := a.firstEpisodes(context.Background(), cl, "/影视/"+work, inside); err != nil || dir != "Season 01" || len(list) != 6 {
		t.Fatalf("截封面该看第一季：%q %d %v", dir, len(list), err)
	}

	// 放一集：只列这一集所在的目录
	stream := func(part string) int {
		rec := httptest.NewRecorder()
		a.stream(rec, httptest.NewRequest("GET", "/api/v1/stream?"+url.Values{"kind": {"video"}, "name": {work}, "part": {part}}.Encode(), nil))
		return rec.Code
	}
	l.lists()
	a.cache.reset()
	if code := stream("Season 01/群星渡口 S01E02.mkv"); code != http.StatusOK || l.file.Load() != "/d/影视/群星渡口 (2023)/Season 01/群星渡口 S01E02.mkv" {
		t.Fatalf("放不了季文件夹里的一集：%d %v", code, l.file.Load())
	}
	if got := l.lists(); !slices.Equal(got, []string{"/影视", "/影视/群星渡口 (2023)/Season 01"}) {
		t.Fatalf("放一集不该把每一季都列一遍：%v", got)
	}
	for _, id := range []string{"第10集.mp4", "^群星渡口 (2023) 第99话.mkv"} {
		if code := stream(id); code != http.StatusOK {
			t.Fatalf("平铺和并排的照样能放：%s %d", id, code)
		}
	}
	for _, id := range []string{"", "Other/花絮.mkv", "Season 01/../../秘密.mkv", "../秘密.mkv", "Season 01/深处/a.mkv", "Season 01/没有.mkv", "Season 09/a.mkv", "Season 01/群星渡口 S01E01.chs.srt", "Season 01/.tmp.mkv", "poster.jpg"} {
		if code := stream(id); code != http.StatusNotFound {
			t.Errorf("%q 不该能放：%d", id, code)
		}
	}
	rec := h.do("GET", "/api/v1/subtitles?"+url.Values{"kind": {"video"}, "name": {work}, "part": {"Season 01/群星渡口 S01E01.mkv"}}.Encode(), "")
	if !strings.Contains(rec.Body.String(), `"label":"chs"`) {
		t.Fatalf("旁边的字幕要认得：%s", rec.Body)
	}

	// 进度：跳过同一集的另一个版本，跨季接着，S00 之后是认不出的那个
	for _, c := range [][2]string{{"Season 01/群星渡口 S01E01.mkv", "Season 01/群星渡口 S01E02.mkv"}, {"Season 01/群星渡口 S01E02.mkv", "第10集.mp4"}, {"Season 01/群星渡口 S01E02 - 2160p.mkv", "第10集.mp4"}, {"^群星渡口 (2023) 第99话.mkv", "Season 02/01.mkv"}} {
		watched(t, h, work, c[0])
		if got := itemOf(t, h, "video", work); got.Progress == nil || got.Progress.Part != c[1] {
			t.Fatalf("看完 %s 应该接着 %s：%+v", c[0], c[1], got.Progress)
		}
	}
	if s := h.do("GET", "/api/v1/home", "").Body.String(); !strings.Contains(s, `"subtitle":"S02E01"`) {
		t.Fatalf("首页写看到哪一集：%s", s)
	}
	for _, bad := range []string{"Season 01/../x.mkv", "Season 01/深处/a.mkv", "Other/花絮.mkv", "../x.mkv"} {
		b, _ := json.Marshal(map[string]any{"kind": "video", "name": work, "part": bad, "pos": 1, "total": 2})
		if rec := h.do("PUT", "/api/v1/progress", string(b)); rec.Code != http.StatusBadRequest {
			t.Errorf("进度不该收 %q：%d", bad, rec.Code)
		}
	}

	// 有一季读不到：整个报错，追更不记
	b := newLB(Options{Store: h.st})
	h.st.Update(func(s *store.State) {
		s.Favorites = []store.Favorite{{Kind: "video", Dir: "/影视", Name: work}}
	})
	b.follow(context.Background())
	l.down["/影视/群星渡口 (2023)/Season 01"] = true
	b.cache.reset()
	rec = httptest.NewRecorder()
	b.item(rec, httptest.NewRequest("GET", "/api/v1/item?kind=video&name="+url.QueryEscape(work), nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("少一季时不能给少了几集的列表：%d %s", rec.Code, rec.Body)
	}
	b.follow(context.Background())
	l.mu.Lock()
	l.down = map[string]bool{}
	l.mu.Unlock()
	b.cache.reset()
	b.follow(context.Background())
	if got := b.updateItems(); len(got) != 0 {
		t.Fatalf("网盘掉线又回来不算更新：%+v", got)
	}
	// 又下了一个版本不算更新，新的一集才算
	l.set("/影视/群星渡口 (2023)/Season 02", "01.mkv", "01 - 2160p.mkv")
	b.cache.reset()
	b.follow(context.Background())
	if got := b.updateItems(); len(got) != 0 {
		t.Fatalf("另一个版本不算更新：%+v", got)
	}
	l.set("/影视/群星渡口 (2023)/Season 02", "01.mkv", "01 - 2160p.mkv", "群星渡口 S02E02.mkv")
	b.cache.reset()
	b.follow(context.Background())
	if got := b.updateItems(); len(got) != 1 || got[0].Detail != "S02E02" || got[0].Count != 1 {
		t.Fatalf("季文件夹里多了一集要说：%+v", got)
	}
}

// 没有季文件夹的作品，编号、标题、顺序都和以前一样。
func TestFlatFolderUnchanged(t *testing.T) {
	_, h := newTree(t, map[string][]string{
		"/影视":                {"群星渡口/", "雾港来信 (2021)/"},
		"/影视/群星渡口":           {"Season 01/", "S00E01.mkv", "花絮.mkv", "群星渡口 S01E02.mkv", "群星渡口 S01E01.mkv", "群星渡口 第10集.mp4", "群星渡口 第9集.mp4", "01.mp4", "01.mkv"},
		"/影视/群星渡口/Season 01": {"说明.txt"},
		"/影视/雾港来信 (2021)":    {"雾港来信 (2021) - 2160p.mp4", "雾港来信 (2021).mkv", "雾港来信 (2021) - 2160p (2).mkv", "poster.jpg"},
		"/漫画":                {"纸鸢物语/"},
		"/漫画/纸鸢物语":           {"Season 01/", "第1话.cbz"},
		"/漫画/纸鸢物语/Season 01": {"001.jpg"},
	})
	want := []string{"01.mkv|01", "01.mp4|01", "S00E01.mkv|S00E01", "群星渡口 S01E01.mkv|群星渡口 S01E01", "群星渡口 S01E02.mkv|群星渡口 S01E02", "群星渡口 第9集.mp4|群星渡口 第9集", "群星渡口 第10集.mp4|群星渡口 第10集", "花絮.mkv|花絮"}
	if got := partList(itemOf(t, h, "video", "群星渡口").Parts); !slices.Equal(got, want) {
		t.Fatalf("平铺的文件夹变了：\n%s", strings.Join(got, "\n"))
	}
	if got := partList(itemOf(t, h, "comic", "纸鸢物语").Parts); !slices.Equal(got, []string{"Season 01|Season 01", "第1话.cbz|第1话"}) {
		t.Fatalf("漫画里的文件夹还是一话：%v", got)
	}
	// 同一部电影两个版本：看完一个就算看完
	want = []string{"雾港来信 (2021).mkv|雾港来信 (2021)", "雾港来信 (2021) - 2160p.mp4|雾港来信 (2021) - 2160p|同", "雾港来信 (2021) - 2160p (2).mkv|雾港来信 (2021) - 2160p (2)|同"}
	if got := partList(itemOf(t, h, "video", "雾港来信 (2021)").Parts); !slices.Equal(got, want) {
		t.Fatalf("电影的几个版本不对：\n%s", strings.Join(got, "\n"))
	}
	watched(t, h, "雾港来信 (2021)", "雾港来信 (2021).mkv")
	if got := itemOf(t, h, "video", "雾港来信 (2021)"); !got.Finished {
		t.Fatalf("看完一个版本就算看完：%+v", got)
	}
	if s := h.do("GET", "/api/v1/home", "").Body.String(); !strings.Contains(s, `"continue":[]`) {
		t.Fatalf("看完了不该还在继续看里：%s", s)
	}
	h.do("PUT", "/api/v1/progress/mark", `{"kind":"video","name":"雾港来信 (2021)","state":"done"}`)
	if got := itemOf(t, h, "video", "雾港来信 (2021)"); !got.Finished || got.Progress.Part != "雾港来信 (2021).mkv" {
		t.Fatalf("标成看完记在第一个版本上：%+v", got)
	}
}

// 升级之前就在追的剧，第一次看见季文件夹里的集只记下，不提醒。
func TestSeasonUpgradeQuiet(t *testing.T) {
	_, h := newTree(t, map[string][]string{
		"/影视":                {"群星渡口/"},
		"/影视/群星渡口":           {"第1集.mp4", "Season 02/"},
		"/影视/群星渡口/Season 02": {"群星渡口 S02E01.mkv", "群星渡口 S02E02.mkv"},
	})
	h.st.Update(func(s *store.State) {
		s.Favorites = []store.Favorite{{Kind: "video", Dir: "/影视", Name: "群星渡口"}}
	})
	os.WriteFile(filepath.Join(h.dir, "news.json"), []byte(`{"version":2,"known":{"video\u0000/影视\u0000群星渡口":["第1集.mp4"]},"updates":[],"downloads_seen":5,"names":{"7":"片子"},"agent":{"7":9}}`), 0o600)
	a := newLB(Options{Store: h.st})
	for range 2 {
		a.cache.reset()
		a.follow(context.Background())
	}
	if got := a.updateItems(); len(got) != 0 {
		t.Fatalf("升级后不该说更新了：%+v", got)
	}
	if a.news.TaskName("", 7) != "片子" || len(a.news.AgentTasks()) != 1 || a.news.DownloadsSeen() != 5 {
		t.Fatal("别的记录要留着")
	}
}
