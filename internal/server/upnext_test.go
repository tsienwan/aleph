package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// showLumibox 模拟一个有一部剧（三集）、一本大封面漫画的 Lumibox。
func showLumibox(t *testing.T, archives, images *atomic.Int32) *httptest.Server {
	t.Helper()
	// 一张 1600×2400 的噪点图，存成 jpg 有好几兆，像真的漫画第一页
	im := image.NewRGBA(image.Rect(0, 0, 1600, 2400))
	seed := uint32(1)
	for i := range im.Pix {
		seed = seed*1664525 + 1013904223
		im.Pix[i] = byte(seed >> 24)
	}
	im.Set(0, 0, color.White)
	var page bytes.Buffer
	if err := jpeg.Encode(&page, im, nil); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/token", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"user":{"id":1,"name":"tester","role":"user"},"paths":["/"],"read_only":true}`))
	})
	mux.HandleFunc("/api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
		body, ok := map[string]string{
			"/视频":    `[{"name":"深海","is_dir":true,"mtime":"1970-01-01T00:00:05Z"}]`,
			"/视频/深海": `[{"name":"第1集.mp4","size":1},{"name":"第2集.mp4","size":1},{"name":"第10集.mp4","size":1}]`,
			"/漫画":    `[{"name":"单行本.cbz","size":2048,"mtime":"1970-01-01T00:00:06Z"}]`,
		}[r.URL.Query().Get("path")]
		if !ok {
			body = `[]`
		}
		w.Write([]byte(`{"path":"","items":` + body + `}`))
	})
	mux.HandleFunc("/api/v1/fs/archive", func(w http.ResponseWriter, r *http.Request) {
		archives.Add(1)
		w.Write([]byte(`{"entries":[{"path":"p/01.jpg"}]}`))
	})
	mux.HandleFunc("/ad/", func(w http.ResponseWriter, r *http.Request) {
		images.Add(1)
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(page.Bytes())
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func showHarness(t *testing.T) (h *harness, archives, images *atomic.Int32) {
	t.Helper()
	archives, images = &atomic.Int32{}, &atomic.Int32{}
	lbx := showLumibox(t, archives, images)
	h = newHarness(t)
	h.connect(lbx.URL)
	return h, archives, images
}

func TestComicUpNext(t *testing.T) {
	const first, last = "星海 Vol.01.azw3", "星海 Vol.02.mobi"
	_, h := newTree(t, map[string][]string{"/漫画": {"星海/"}, "/漫画/星海": {first, last}})
	save := func(part string, page int) {
		t.Helper()
		body := fmt.Sprintf(`{"kind":"comic","name":"星海","part":%q,"pos":%d,"total":1600}`, part, page)
		if rec := h.do("PUT", "/api/v1/progress", body); rec.Code != http.StatusOK {
			t.Fatalf("保存第 %d 页失败：%s", page, rec.Body)
		}
	}
	check := func(part string, page int, next, done bool) {
		t.Helper()
		var item struct {
			Progress *store.Progress
			Finished bool
		}
		rec := h.do("GET", "/api/v1/item?kind=comic&name=星海", "")
		if json.Unmarshal(rec.Body.Bytes(), &item) != nil || item.Finished != done || item.Progress == nil ||
			item.Progress.Part != part || item.Progress.Pos != float64(page) {
			t.Fatalf("第 %d 页续读位置不对：%s", page, rec.Body)
		}
		for _, path := range []string{"/api/v1/home", "/api/v1/media?kind=comic"} {
			var shelf struct{ Continue []Item }
			res := h.do("GET", path, "")
			if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &shelf) != nil {
				t.Fatalf("读取 %s 失败：%s", path, res.Body)
			}
			if done && len(shelf.Continue) == 0 {
				continue
			}
			if done || len(shelf.Continue) != 1 || shelf.Continue[0].Next != next || shelf.Continue[0].Progress != float64(page)/1600 {
				t.Fatalf("%s 第 %d 页进度不对：%+v", path, page, shelf.Continue)
			}
		}
	}
	for _, page := range []int{1, 2, 31, 1552, 1599} {
		save(first, page)
		check(first, page, false, false)
	}
	save(first, 1600)
	check(last, 0, true, false)
	save(last, 1599)
	check(last, 1599, false, false)
	save(last, 1600)
	check(last, 1600, false, true)
}

func TestUpNext(t *testing.T) {
	h, _, _ := showHarness(t)
	put := func(target, body string, want int) {
		t.Helper()
		if rec := h.do("PUT", target, body); rec.Code != want {
			t.Fatalf("%s %s：%d %s，应该是 %d", target, body, rec.Code, rec.Body, want)
		}
	}
	home := func() []Item {
		t.Helper()
		var out struct{ Continue []Item }
		json.Unmarshal(h.do("GET", "/api/v1/home", "").Body.Bytes(), &out)
		return out.Continue
	}
	item := func() (out struct {
		Progress *struct {
			Part       string
			Pos, Total float64
		}
		Finished bool
		Tweak    struct{ Intro, Outro, Sub float64 }
	}) {
		t.Helper()
		json.Unmarshal(h.do("GET", "/api/v1/item?kind=video&name=深海", "").Body.Bytes(), &out)
		return
	}

	// 看完第 1 集：继续看里换成第 2 集，从头开始
	put("/api/v1/progress", `{"kind":"video","name":"深海","part":"第1集.mp4","pos":1190,"total":1200}`, 200)
	if got := home(); len(got) != 1 || !got[0].Next || got[0].Subtitle != "第2集" || got[0].Progress != 0 {
		t.Fatalf("看完一集应该接着下一集：%+v", got)
	}
	if got := item(); got.Finished || got.Progress == nil || got.Progress.Part != "第2集.mp4" || got.Progress.Pos != 0 {
		t.Fatalf("详情页应该从下一集接着：%+v", got.Progress)
	}
	if got := h.do("GET", "/api/v1/media?kind=video", "").Body.String(); !strings.Contains(got, `"subtitle":"第2集"`) || !strings.Contains(got, `"next":true`) {
		t.Fatalf("片库里的继续看也要接着下一集：%s", got)
	}
	// 没看完的照旧
	put("/api/v1/progress", `{"kind":"video","name":"深海","part":"第2集.mp4","pos":600,"total":1200}`, 200)
	if got := home(); len(got) != 1 || got[0].Next || got[0].Progress != 0.5 {
		t.Fatalf("没看完的这一集：%+v", got)
	}
	// 从继续看里拿掉：位置还在，再打开看又会出现
	put("/api/v1/progress/mark", `{"kind":"video","name":"深海","state":"hidden"}`, 200)
	if got := home(); len(got) != 0 {
		t.Fatalf("拿掉以后不该还在：%+v", got)
	}
	if got := h.do("GET", "/api/v1/media?kind=video", "").Body.String(); !strings.Contains(got, `"continue":[]`) {
		t.Fatalf("片库里也不该还在：%s", got)
	}
	if got := item(); got.Progress == nil || got.Progress.Pos != 600 {
		t.Fatalf("位置应该还留着：%+v", got.Progress)
	}
	put("/api/v1/progress", `{"kind":"video","name":"深海","part":"第2集.mp4","pos":620,"total":1200}`, 200)
	if got := home(); len(got) != 1 {
		t.Fatalf("接着看了应该又出现：%+v", got)
	}
	// 最后一集看完、手动标成看完，都算整部看完
	put("/api/v1/progress", `{"kind":"video","name":"深海","part":"第10集.mp4","pos":1200,"total":1200}`, 200)
	if got := item(); !got.Finished || len(home()) != 0 {
		t.Fatalf("最后一集看完就是整部看完：%+v", got)
	}
	put("/api/v1/progress/mark", `{"kind":"video","name":"深海","state":"none"}`, 200)
	if got := item(); got.Finished || got.Progress != nil {
		t.Fatalf("当作没看过：%+v", got)
	}
	put("/api/v1/progress/mark", `{"kind":"video","name":"深海","state":"done"}`, 200)
	if got := item(); !got.Finished || got.Progress.Part != "第10集.mp4" || len(home()) != 0 {
		t.Fatalf("标成看完：%+v", got)
	}
	put("/api/v1/progress/mark", `{"kind":"video","name":"深海","state":"别的"}`, 400)
	put("/api/v1/progress/mark", `{"kind":"video","name":"../x","state":"none"}`, 400)
	put("/api/v1/progress/mark", `{"kind":"video","name":"没有这部","state":"done"}`, 404)

	// 片头片尾和字幕偏移：每部剧记一份，改名跟着走，全是 0 就去掉
	put("/api/v1/tweaks", `{"dir":"","name":"深海","intro":85,"outro":90,"sub":-1.5}`, 200)
	if got := item().Tweak; got.Intro != 85 || got.Outro != 90 || got.Sub != -1.5 {
		t.Fatalf("没记住：%+v", got)
	}
	put("/api/v1/tweaks", `{"name":"深海","intro":-1,"outro":0,"sub":0}`, 400)
	put("/api/v1/tweaks", `{"name":"深海","intro":0,"outro":901,"sub":0}`, 400)
	put("/api/v1/tweaks", `{"name":"a/b","intro":1,"outro":0,"sub":0}`, 400)
	if err := h.st.Renamed(store.Move{Dir: "/视频", Old: "深海", New: "深海纪录"}); err != nil {
		t.Fatal(err)
	}
	if st := h.st.Get(); len(st.Tweaks) != 1 || st.Tweaks[0].Name != "深海纪录" || st.Tweaks[0].Dir != "/视频" {
		t.Fatalf("改名以后应该跟着走：%+v", st.Tweaks)
	}
	put("/api/v1/tweaks", `{"name":"深海纪录","intro":0,"outro":0,"sub":0}`, 200)
	if st := h.st.Get(); len(st.Tweaks) != 0 {
		t.Fatalf("全是 0 就该去掉：%+v", st.Tweaks)
	}
}

// 压缩包里的大封面只取一次：缩小以后存在本机，内存里的记录过期、程序重启都不用再打开压缩包。
func TestCoverStore(t *testing.T) {
	h, archives, images := showHarness(t)
	get := func(srv http.Handler) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8660/api/v1/cover?kind=comic&name=单行本.cbz&v=6", nil)
		req.AddCookie(h.cookie)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}
	first := get(h.h)
	conf, _, err := image.DecodeConfig(bytes.NewReader(first.Body.Bytes()))
	if first.Code != 200 || err != nil || conf.Width != coverWidth || conf.Height != 1200 || first.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("封面应该缩到 800 宽：%d %+v %v", first.Code, conf, err)
	}
	// 换一个新的服务，数据目录还是那个
	_, _, again := build(Options{Version: "test", Store: h.st})
	second := get(again)
	if second.Code != 200 || !bytes.Equal(first.Body.Bytes(), second.Body.Bytes()) {
		t.Fatalf("第二次应该从本机拿到同一张：%d", second.Code)
	}
	if archives.Load() != 1 || images.Load() != 1 {
		t.Fatalf("压缩包只该打开一次、图只该取一次：%d %d", archives.Load(), images.Load())
	}

	// 写坏的一份会被丢掉重取
	files, _ := filepath.Glob(filepath.Join(h.dir, "covers", "*"))
	if len(files) != 1 {
		t.Fatalf("应该只存了一张：%v", files)
	}
	os.WriteFile(files[0], []byte("坏的"), 0o600)
	if rec := get(again); rec.Code != http.StatusBadGateway {
		t.Fatalf("内存里还记着旧结果时先报取不到：%d", rec.Code)
	}
	if rec := get(again); rec.Code != 200 || !bytes.Equal(first.Body.Bytes(), rec.Body.Bytes()) {
		t.Fatalf("再来一次应该重新取到：%d", rec.Code)
	}
}

func TestCoverPrune(t *testing.T) {
	s := &coverStore{dir: t.TempDir()}
	for i := range 10 {
		p := filepath.Join(s.dir, fmt.Sprint(i))
		os.WriteFile(p, make([]byte, 100), 0o600)
		at := time.Now().Add(time.Duration(i-100) * time.Hour)
		os.Chtimes(p, at, at)
	}
	s.pruneTo(1000)
	if list, _ := os.ReadDir(s.dir); len(list) != 10 {
		t.Fatalf("没超过上限不该删：%d", len(list))
	}
	s.pruneTo(600)
	list, _ := os.ReadDir(s.dir)
	if len(list) != 4 || list[0].Name() != "6" {
		t.Fatalf("应该从最旧的删到上限的八成：%v", list)
	}
}
