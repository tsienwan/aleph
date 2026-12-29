package server

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

func mediaRemovalFixture(t *testing.T, url string) (*lb, store.Lumibox) {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetLumibox(store.Lumibox{URL: url, Token: rand.Text(), Libraries: store.Libraries{Video: []string{"/影片"}, Comic: []string{"/漫画"}, Novel: []string{"/图书"}}}); err != nil {
		t.Fatal(err)
	}
	infos, err := store.OpenInfos(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := newLB(Options{Store: s, Infos: infos})
	return a, s.Lumibox()
}

func TestForgetMediaByPartAndDrive(t *testing.T) {
	a, cfg := mediaRemovalFixture(t, "https://example.com")
	s := a.o.Store
	id := cfg.Connection
	other := rand.Text()
	if err := s.Update(func(st *store.State) {
		st.Progress = []store.Progress{
			{Kind: "video", Dir: "/影片", Name: "星港", Part: "Season 01/01.mkv"},
			{Kind: "comic", Dir: "/漫画", Name: "星港", Part: store.SeriesMark + "星港01.cbz"},
			{Kind: "novel", Dir: "/图书", Name: "星港.txt"},
			{Kind: "novel", Dir: "/图书", Name: "星港.txt.bak"},
		}
		st.Bookmarks = []store.Bookmark{{Kind: "comic", Dir: "/漫画", Name: "星港", Part: store.SeriesMark + "星港01.cbz"}, {Kind: "comic", Dir: "/漫画", Name: "星港", Part: store.SeriesMark + "星港010.cbz"}}
		st.Tweaks = []store.Tweak{{Dir: "/影片", Name: "星港", Intro: 65}}
		st.Favorites = []store.Favorite{{Connection: id, Dir: "/图书", Name: "星港.txt", Kind: "novel"}, {Connection: other, Dir: "/图书", Name: "星港.txt", Kind: "novel"}, {Dir: "/影片", Name: "星港", Kind: "video"}}
		st.BookImports.ComicTitles = map[string]string{"/漫画/星港01.cbz": "星港"}
		st.BookImports.Files = []store.ImportedBook{{Drive: id, Path: "/漫画/星港01.cbz"}, {Drive: other, Path: "/漫画/星港01.cbz"}}
		st.BookImports.Positions = []store.BookPosition{{Drive: id, Position: st.Progress[2]}, {Drive: other, Position: st.Progress[2]}}
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.o.Infos.Put(store.Info{Kind: "video", Dir: "/影片", Name: "星港", Connection: id}); err != nil {
		t.Fatal(err)
	}
	a.foot.h.Add("video", "/影片", "星港", "2026-01-02", 42, false, time.Now())
	for _, p := range []string{"/漫画/星港01.cbz", "/影片/星港/Season 01/01.mkv", "/图书/星港.txt"} {
		if !a.mediaFiles(cfg)[p] {
			t.Fatalf("未收集 %s", p)
		}
	}
	a.forgetMedia(cfg, store.MediaPaths{"/影片/星港/Season 01": true, "/漫画/星港01.cbz": true, "/图书/星港.txt": true})
	st := s.Get()
	if len(st.Progress) != 1 || st.Progress[0].Name != "星港.txt.bak" || len(st.Bookmarks) != 1 || st.Bookmarks[0].Part != store.SeriesMark+"星港010.cbz" || len(st.Tweaks) != 1 || len(st.Favorites) != 2 || st.Favorites[0].Connection != other || len(st.BookImports.ComicTitles) != 0 || len(st.BookImports.Files) != 1 || st.BookImports.Files[0].Drive != other || len(st.BookImports.Positions) != 1 || st.BookImports.Positions[0].Drive != other {
		t.Fatal("分卷、同名前缀或其他连接清理范围不正确")
	}
	if _, ok := a.o.Infos.Get("video", "/影片", "星港"); !ok {
		t.Fatal("单季删除影响整部剧的资料")
	}
	a.forgetMedia(cfg, store.MediaPaths{"/影片/星港": true})
	if _, ok := a.o.Infos.Get("video", "/影片", "星港"); ok {
		t.Fatal("资料残留")
	}
	if _, works, _ := a.foot.h.View(); len(works) != 0 {
		t.Fatal("足迹残留")
	}
	if !a.removedMedia("/影片", "星港", "") {
		t.Fatal("未挡住旧页补报")
	}
	a.observeMedia(cfg, "/影片", []lumibox.Entry{{Name: "星港"}}, time.Now())
	if a.removedMedia("/影片", "星港", "") {
		t.Fatal("重新入库后不能记录进度")
	}
	again, err := store.Open(s.Dir(), "")
	if err != nil {
		t.Fatal(err)
	}
	st = again.Get()
	if len(st.Tweaks) != 0 || len(st.Favorites) != 1 || len(st.Progress) != 1 {
		t.Fatal("重启后进度、收藏或片头设置回来了")
	}
}

func TestExternalMediaRemoval(t *testing.T) {
	for _, test := range []struct {
		mode   string
		remove bool
	}{
		{"接口不可用", false}, {"网盘超时", false}, {"隐藏仍存在", false}, {"无权访问", false}, {"已重新上传", false}, {"缺少列表", false}, {"确认不存在", true},
	} {
		t.Run(test.mode, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				w.Header().Set("Content-Type", "application/json")
				if test.mode == "接口不可用" {
					http.NotFound(w, r)
					return
				}
				switch r.URL.Path {
				case "/api/v1/fs/list":
					if q.Get("refresh") != "1" {
						t.Error("没有强制刷新")
					}
					switch test.mode {
					case "已重新上传":
						fmt.Fprint(w, `{"items":[{"name":"星港.txt"}]}`)
					case "缺少列表":
						fmt.Fprint(w, `{}`)
					default:
						fmt.Fprint(w, `{"items":[]}`)
					}
				case "/api/v1/fs/stat":
					if q.Get("path") == "/图书" {
						fmt.Fprint(w, `{"name":"图书","is_dir":true}`)
						return
					}
					switch test.mode {
					case "网盘超时":
						w.WriteHeader(504)
					case "无权访问":
						w.WriteHeader(403)
					case "隐藏仍存在":
						fmt.Fprint(w, `{"name":"星港.txt"}`)
					default:
						w.WriteHeader(404)
						fmt.Fprint(w, `{"error":{"code":"not_found","message":"文件不存在"}}`)
					}
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			a, cfg := mediaRemovalFixture(t, srv.URL)
			if err := a.o.Store.Update(func(st *store.State) {
				st.Progress = []store.Progress{{Kind: "novel", Dir: "/图书", Name: "星港.txt"}}
			}); err != nil {
				t.Fatal(err)
			}
			if len(missingFrom(mediaListing{dir: "/图书"}, a.mediaFiles(cfg))) != 0 {
				t.Fatal("无效列表不应算作删除")
			}
			a.confirmMissing(t.Context(), cfg, "/图书", store.MediaPaths{"/图书/星港.txt": true})
			if (len(a.o.Store.Get().Progress) == 0) != test.remove {
				t.Fatal("外部删除核对结果不正确")
			}
		})
	}
}

func TestRemoveMediaCacheAfterRestart(t *testing.T) {
	dir := t.TempDir()
	r := newRemuxer(RemuxOptions{})
	r.o.Dir = dir
	conn := rand.Text()
	id, other, active := jobID("clip"), jobID("other"), jobID("pending")
	file := "/影片/星港/第1集.mkv"
	r.recordOwner(id, conn, file)
	r.recordOwner(other, rand.Text(), file)
	if b, err := os.ReadFile(r.ownerPath(id)); err != nil || strings.Contains(string(b), "星港") || strings.Contains(string(b), conn) {
		t.Fatal("缓存归属缺失或含明文")
	}
	for _, s := range []string{id + ".mp4", id + ".s2.vtt", id + ".txt", other + ".mp4"} {
		if err := os.WriteFile(filepath.Join(dir, s), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	j := &remuxJob{ID: active, videoSource: videoSource{connection: conn, file: file}, ctx: ctx, cancel: cancel, State: "running", live: &liveIndex{}}
	r.jobs[j.ID] = j
	r.removeMedia(conn, store.MediaPaths{"/影片/星港": true})
	if _, ok := r.get(active); ok || ctx.Err() == nil {
		t.Fatal("原片消失后仍在转换")
	}
	r.finishRemoved(j)
	for _, s := range []string{id + ".mp4", id + ".s2.vtt", id + ownerSuffix} {
		if _, err := os.Stat(filepath.Join(dir, s)); !os.IsNotExist(err) {
			t.Fatalf("残留 %s", s)
		}
	}
	for _, s := range []string{id + ".txt", other + ".mp4"} {
		if _, err := os.Stat(filepath.Join(dir, s)); err != nil {
			t.Fatalf("误删 %s", s)
		}
	}
}
