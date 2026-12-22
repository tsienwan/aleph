package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

func TestFollow(t *testing.T) {
	h := newHarness(t)
	var mu sync.Mutex
	eps := []string{"第1集.mp4", "第2集.mp4"}
	down := false
	now := time.Now().Unix()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		items := []lumibox.Entry{{Name: "海边的信", IsDir: true}, {Name: "没在看的", IsDir: true}, {Name: "电影.mp4"}}
		if r.URL.Query().Get("path") != "/视频" {
			items = nil
			for _, e := range eps {
				items = append(items, lumibox.Entry{Name: e})
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"items": items})
	})
	mux.HandleFunc("GET /api/v1/tasks", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[{"id":1,"kind":"offline","state":"succeeded","title":"离线下载 旧的","finished_at":%d},{"id":2,"kind":"offline","state":"succeeded","title":"离线下载 新的","finished_at":%d}]`, now-3600, now+60)
	})
	s := httptest.NewServer(mux)
	defer s.Close()
	h.st.SetLumibox(store.Lumibox{URL: s.URL, Token: "t", Libraries: store.Libraries{Video: []string{"/视频"}}})
	h.st.Update(func(st *store.State) {
		st.Favorites = []store.Favorite{{Kind: "video", Dir: "/视频", Name: "海边的信"}}
		st.Progress = []store.Progress{{Kind: "video", Dir: "/视频", Name: "电影.mp4", Updated: now}}
	})
	a := newLB(Options{Store: h.st})
	look := func() []InboxItem { a.cache.reset(); a.follow(context.Background()); return a.updateItems() }
	set := func(d bool, e ...string) { mu.Lock(); down, eps = d, e; mu.Unlock() }

	if got := look(); len(got) != 0 {
		t.Fatalf("第一次看到的不算更新：%v", got)
	}
	set(false, "第1集.mp4", "第2集.mp4", "第3集.mp4")
	got := look()
	if len(got) != 1 || got[0].Title != "海边的信" || got[0].Detail != "第3集" || got[0].Count != 1 || got[0].Link != "/title/video/"+url.PathEscape("海边的信")+"?dir="+url.QueryEscape("/视频") {
		t.Fatalf("应该有一条更新：%+v", got)
	}
	set(true)
	look() // 网盘掉线：不能把记录清空，也不能算成更新
	set(false, "第1集.mp4", "第2集.mp4", "第3集.mp4", "第4集.mp4", "第5集.mp4")
	if got = look(); len(got) != 1 || got[0].Count != 3 || got[0].Detail != "第5集" {
		t.Fatalf("没看过的更新应该合成一条：%+v", got)
	}
	// 铃铛：更新和刚完成的下载都在，开始记录之前就完成的不算
	b := newInbox(Options{Store: h.st}, newHO(Options{Store: h.st}), newChat(Options{Store: h.st}), a)
	items, _ := b.collect(context.Background())
	if len(items) != 2 || items[0].Kind != "update" || items[1].Kind != "download_done" || items[1].Title != "新的" {
		t.Fatalf("铃铛里不对：%+v", items)
	}
	// 重新打开也还在；打开详情页以后就没了，再看一遍也不会又冒出来
	a = newLB(Options{Store: h.st})
	if len(a.updateItems()) != 1 {
		t.Fatal("更新记录应该存在盘上")
	}
	rec := httptest.NewRecorder()
	a.item(rec, httptest.NewRequest("GET", "/api/v1/item?kind=video&dir="+url.QueryEscape("/视频")+"&name="+url.QueryEscape("海边的信"), nil))
	if rec.Code != http.StatusOK || len(look()) != 0 {
		t.Fatalf("打开过详情页就不该再提：%d %v", rec.Code, a.updateItems())
	}
	// 改名、换版本：集数没变多，不提醒
	set(false, "S01E1.mp4", "S01E2.mp4", "S01E3.mp4", "S01E4.mp4", "S01E5.mp4")
	if got = look(); len(got) != 0 {
		t.Fatalf("改名不算更新：%+v", got)
	}
	if rec := h.do("POST", "/api/v1/inbox/read", `{"what":"all"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("标成看过：%d %s", rec.Code, rec.Body)
	}
	if s := h.do("POST", "/api/v1/inbox/read", `{"what":"x"}`).Body.String(); !strings.Contains(s, "bad_request") {
		t.Fatalf("不认识的应该拒绝：%s", s)
	}
}
