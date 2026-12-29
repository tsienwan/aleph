package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

// connectFake 连上假的 Lumibox，把 /视频、/漫画 选成媒体库。
func connectFake(t *testing.T, h *harness) {
	t.Helper()
	lb := fakeLumibox(t)
	t.Cleanup(lb.Close)
	if rec := h.do("PUT", "/api/v1/settings/lumibox", `{"url":"`+lb.URL+`","token":"`+testToken+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接假 Lumibox：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("PUT", "/api/v1/settings/libraries", `{"video":["/视频"],"comic":["/漫画"],"novel":[]}`); rec.Code != http.StatusOK {
		t.Fatalf("选媒体库：%d %s", rec.Code, rec.Body)
	}
}

func TestFilePlaybackKey(t *testing.T) {
	h := newHarness(t)
	connectFake(t, h)
	rec := h.do("GET", "/api/v1/files?path=/视频", "")
	var listing struct{ Items []fileEntry }
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range listing.Items {
		_, ext := splitExt(entry.Name)
		if !videoExt[ext] || entry.IsDir {
			if entry.PlaybackKey != "" {
				t.Fatal("非视频不该有播放标识")
			}
			continue
		}
		count++
		if entry.PlaybackKey != jobID(videoKey(h.st.Lumibox().Connection, "/视频/"+entry.Name, entry.Size, entry.Mtime)) {
			t.Fatal("本地续播点没有绑定到当前连接和文件版本")
		}
	}
	if count == 0 {
		t.Fatal("没有可检验的文件播放标识")
	}
}

func TestFileRenameRemove(t *testing.T) {
	h := newHarness(t)
	connectFake(t, h)
	h.st.Update(func(s *store.State) {
		s.Progress = []store.Progress{{Kind: "comic", Dir: "/漫画", Name: "星港漫游", Part: "第1话/上.cbz", Pos: 3}, {Kind: "video", Dir: "/视频", Name: "电影.mkv"}}
		s.Favorites = []store.Favorite{{Kind: "comic", Dir: "/漫画", Name: "星港漫游"}}
		s.Bookmarks = []store.Bookmark{{Kind: "comic", Dir: "/漫画", Name: "星港漫游", Part: "第1话/上.cbz"}}
	})
	if rec := h.do("POST", "/api/v1/files/rename", `{"path":"/漫画/星港漫游","name":"星港"}`); rec.Code != http.StatusOK {
		t.Fatalf("改名：%d %s", rec.Code, rec.Body)
	}
	if got, _ := lastImage.Load().(string); !strings.Contains(got, `rename{"name":"星港","path":"/漫画/星港漫游"}`) {
		t.Fatalf("发给 Lumibox 的改名不对：%s", got)
	}
	s := h.st.Get()
	if s.Progress[0].Name != "星港" || s.Favorites[0].Name != "星港" || s.Bookmarks[0].Name != "星港" || s.Progress[1].Name != "电影.mkv" {
		t.Fatalf("改名后进度、收藏、书签没跟上：%+v", s)
	}
	// 改里面装着几话的文件夹
	if rec := h.do("POST", "/api/v1/files/rename", `{"path":"/漫画/星港/第1话","name":"第01话"}`); rec.Code != http.StatusOK {
		t.Fatalf("改名：%d %s", rec.Code, rec.Body)
	}
	if got := h.st.Get().Progress[0].Part; got != "第01话/上.cbz" {
		t.Fatalf("里面的文件夹改名后进度没跟上：%s", got)
	}
	for body, code := range map[string]string{
		`{"path":"/","name":"x"}`:        "bad_path",
		`{"path":"/漫画","name":"x"}`:      "file_library",
		`{"path":"/漫画/星港","name":"a/b"}`: "bad_name",
	} {
		if rec := h.do("POST", "/api/v1/files/rename", body); !strings.Contains(rec.Body.String(), code) {
			t.Fatalf("%s 应该是 %s，得到 %d %s", body, code, rec.Code, rec.Body)
		}
	}
	if rec := h.do("POST", "/api/v1/files/remove", `{"path":"/漫画/星港"}`); rec.Code != http.StatusOK {
		t.Fatalf("删除：%d %s", rec.Code, rec.Body)
	}
	if got, _ := lastImage.Load().(string); got != `remove{"paths":["/漫画/星港"]}` {
		t.Fatalf("发给 Lumibox 的删除不对：%s", got)
	}
	if s = h.st.Get(); len(s.Progress) != 1 || s.Progress[0].Name != "电影.mkv" || len(s.Favorites) != 0 || len(s.Bookmarks) != 0 {
		t.Fatal("删除漫画后仍有记录或误删电影")
	}
	if rec := h.do("PUT", "/api/v1/progress", `{"kind":"comic","dir":"/漫画","name":"星港","part":"第01话","pos":4,"total":8}`); rec.Code != 200 || len(h.st.Get().Progress) != 1 {
		t.Fatalf("补报重新创建了已删除的漫画或没有确认补报：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", "/api/v1/files/remove", `{"path":"/视频"}`); rec.Code != http.StatusConflict {
		t.Fatalf("媒体库的目录不该能删，得到 %d", rec.Code)
	}
	if err := h.st.Update(func(s *store.State) {
		s.Progress = append(s.Progress, store.Progress{Dir: "/", Name: "删不掉", Kind: "comic"})
	}); err != nil {
		t.Fatal(err)
	}
	if rec := h.do("POST", "/api/v1/files/remove", `{"path":"/删不掉"}`); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "网盘拒绝了") {
		t.Fatalf("Lumibox 报的失败要说出来，得到 %d %s", rec.Code, rec.Body)
	}
	if len(h.st.Get().Progress) != 2 {
		t.Fatal("上游拒绝删除不应该清理本地记录")
	}
}
