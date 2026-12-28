package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

const (
	existingSeries  = "群星渡口 (2023)"
	existingDir     = "/影视/" + existingSeries
	existingEpisode = "群星渡口.S01E02.1080p.mkv"
	existingShow    = `<tvshow><title>群星渡口</title><year>2023</year><plot>港口的旅人。</plot><thumb>https://example.com/ignored.jpg</thumb><uniqueid type="tmdb">99</uniqueid></tvshow>`
)

func checkExistingPreview(t *testing.T, v *saving, got matchView, beside bool) {
	t.Helper()
	if got.State != matchOK || !got.Existing || !got.Joined || got.Save.Folder != existingSeries || got.Save.Season == nil || *got.Save.Season != 1 || got.Save.Episode == nil || *got.Save.Episode != 2 {
		t.Fatalf("复用资料时应保留本次的季集和已有目录：%+v", got)
	}
	u, err := url.Parse(got.Poster)
	if err != nil || u.IsAbs() || u.Host != "" || u.Path != "/api/v1/cover" || strings.Contains(got.Poster, "example.com") {
		t.Fatal("封面只应使用 Aleph 内部地址")
	}
	q := u.Query()
	if q.Get("dir") != "/影视" || q.Get("name") != existingSeries || q.Get("kind") != "video" || q.Get("scope") != namingScope(v.a.o.Store.Lumibox()) || (q.Get("beside") == "1") != beside {
		t.Fatal("封面必须绑定本次连接和作品目录")
	}
	w := httptest.NewRecorder()
	v.a.cover(w, httptest.NewRequest("GET", got.Poster, nil))
	if w.Code != 200 || !strings.HasPrefix(w.Body.String(), pngHead) {
		t.Fatalf("不能读取已有封面：%d", w.Code)
	}
}

func TestExistingWorkFromDirectory(t *testing.T) {
	quickTidy(t)
	v, site := newSaving(t, &shelfOfWorks{})
	v.l.landed(existingDir, "Season 01/群星渡口 S01E01.mkv")
	v.d.put(existingDir, "tvshow.nfo", existingShow)
	v.d.put(existingDir, "poster.jpg", pngHead)
	v.d.mux.HandleFunc("GET /t/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/t"+existingDir+"/poster.jpg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte(pngHead))
	})
	got := v.ask(existingEpisode, "/影视", nil)
	checkExistingPreview(t, v, got, true)
	if got.Overview != "港口的旅人。" || got.Save.Source != "" || got.Save.ID != "" || site.count("") != 0 {
		t.Fatal("直接读取简介和封面，不信任 NFO 的外部编号或图片地址")
	}
	id := v.found(existingEpisode, testMagnet)
	if rec := v.get(id, map[string]any{"dst": "/影视", "save": got.Save}); rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body)
	}
	v.l.landed(existingDir, "Season 01/群星渡口 S01E02.mkv")
	v.l.end(1, "succeeded", 1, 1)
	v.a.tidyAll(t.Context())
	if !v.plan(1).Done || site.count("") != 0 || len(v.d.over) != 0 || v.d.files[existingDir+"/tvshow.nfo"] != existingShow || v.d.files[existingDir+"/poster.jpg"] != pngHead {
		t.Fatal("已有海报和简介时，下载完成后不能重新检索或覆盖资料")
	}
}

func TestExistingSeasonDirectory(t *testing.T) {
	v, _ := newSaving(t, &shelfOfWorks{})
	const seasonDir = "/影视/群星渡口 第二季"
	for _, dir := range []string{seasonDir, existingDir} {
		v.l.landed(dir, "群星渡口 S02E01.mkv")
		v.d.put(dir, "Season.nfo", "<season><title>群星渡口</title><plot>重逢。</plot></season>")
		v.d.put(dir, "poster.jpg", pngHead)
	}
	tg, err := v.a.lookup(t.Context(), "video", "/影视", "群星渡口 第二季")
	if err != nil {
		t.Fatal(err)
	}
	work := names.Target{Kind: names.Series, Title: "群星渡口", Season: new(2)}
	if doc, ok := v.a.savedVideo(t.Context(), tg.c, seasonDir, work); !ok || doc.Plot != "重逢。" {
		t.Fatal("独立的季目录应复用本季海报和简介")
	}
	if _, ok := v.a.savedVideo(t.Context(), tg.c, existingDir, work); ok {
		t.Fatal("不能把一季的简介当成整剧资料")
	}
	work.Season = new(1)
	if _, ok := v.a.savedVideo(t.Context(), tg.c, seasonDir, work); ok {
		t.Fatal("不能跨季复用季简介")
	}
}

func TestExistingWorkRequiresEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, nfo          string
		noImage, ambiguous bool
	}{
		{"ambiguous", existingShow, false, true},
		{"other title", strings.Replace(existingShow, "群星渡口", "雨夜航线", 1), false, false},
		{"movie", strings.ReplaceAll(existingShow, "tvshow", "movie"), false, false},
		{"empty plot", strings.Replace(existingShow, "港口的旅人。", " ", 1), false, false},
		{"no image", existingShow, true, false},
		{"no NFO", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, site := newSaving(t, &shelfOfWorks{})
			v.l.landed(existingDir, "Season 01/群星渡口 S01E01.mkv")
			if !tc.noImage {
				v.d.put(existingDir, "poster.jpg", pngHead)
			}
			if tc.nfo != "" {
				v.d.put(existingDir, "tvshow.nfo", tc.nfo)
			}
			if tc.ambiguous {
				v.l.landed("/影视/群星渡口 (2012)", "Season 01/群星渡口 S01E01.mkv")
			}
			got := v.ask(existingEpisode, "/影视", nil)
			if got.Existing || got.Overview != "" || got.Poster != "" || site.count("") == 0 {
				t.Fatalf("作品有歧义或资料不全时应继续普通核对：%+v", got)
			}
		})
	}
}

func TestExistingWorkBoundInfo(t *testing.T) {
	for _, tc := range []string{"same", "other connection", "unbound", "missing image", "removed", "movie"} {
		t.Run(tc, func(t *testing.T) {
			v, site := newSaving(t, &shelfOfWorks{})
			v.l.landed(existingDir, "Season 01/群星渡口 S01E01.mkv")
			info := store.Info{Connection: v.a.o.Store.Lumibox().Connection, Kind: "video", Dir: "/影视", Name: existingSeries, Title: "群星渡口", Year: "2023", Source: "tmdb", SourceID: "tv:22", Overview: "从前的星港。", Cover: "https://example.com/cover.jpg", Updated: 1}
			switch tc {
			case "other connection":
				info.Connection = store.NewID()
			case "unbound":
				info.Connection = ""
			case "removed":
				info.Gone = 1
			case "movie":
				info.SourceID = "movie:22"
			}
			if err := v.a.o.Infos.Put(info); err != nil {
				t.Fatal(err)
			}
			if tc != "missing image" {
				if err := v.a.o.Infos.PutImage(info.CoverFile(), []byte(pngHead)); err != nil {
					t.Fatal(err)
				}
			}
			got := v.ask(existingEpisode, "/影视", nil)
			if tc != "same" {
				if got.Existing || got.Poster != "" || got.Overview != "" || got.Save.ID != "" || site.count("") == 0 {
					t.Fatal("不能套用不属于当前网盘、当前作品或缺失的资料", got)
				}
				return
			}
			checkExistingPreview(t, v, got, false)
			if got.Overview != info.Overview || got.Save.Source != info.Source || got.Save.ID != info.SourceID || site.count("") != 0 {
				t.Fatalf("应复用本地信息：%+v", got)
			}
			if err := v.a.o.Store.Update(func(st *store.State) { st.Lumibox.Connection = store.NewID() }); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			v.a.cover(w, httptest.NewRequest("GET", got.Poster, nil))
			if w.Code != 404 {
				t.Fatal("切换连接后旧封面地址应失效", w.Code)
			}
		})
	}
}
