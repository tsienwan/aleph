package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

const testIndexerKey = "indexer_test_key_only"

// fakeOffline 是提供目录权限和离线下载的假 Lumibox，记下收到了什么。
func fakeOffline(t *testing.T, h *harness) func() string {
	t.Helper()
	var mu sync.Mutex
	got := ""
	set := func(s string) { mu.Lock(); got = s; mu.Unlock() }
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("path") == "/保密" {
			w.Write([]byte(`{"items":[],"vault":{"path":"/保密","lock_after":60}}`))
			return
		}
		w.Write([]byte(`{"items":[]}`))
	})
	mux.HandleFunc("POST /api/v1/fs/offline", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		set("links " + string(b))
		w.Write([]byte(`{"tasks":[7]}`))
	})
	mux.HandleFunc("PUT /api/v1/fs/offline/torrent", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		set("torrent " + r.URL.Query().Get("dst") + " " + r.URL.Query().Get("name") + " " + string(b))
		w.Write([]byte(`{"task":8}`))
	})
	mux.HandleFunc("GET /api/v1/tasks", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":7,"kind":"offline","state":"running","title":"离线下载 magnet:?xt=urn:btih:aa"},{"id":9,"kind":"offline","state":"running","title":"离线下载 magnet:?xt=urn:btih:bb&dn=Own+Name"}]`))
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	h.st.SetLumibox(store.Lumibox{URL: s.URL, Token: "t"})
	return func() string { mu.Lock(); defer mu.Unlock(); return got }
}

func ids(t *testing.T, body string) map[string]string {
	t.Helper()
	var out struct {
		Items []struct{ ID, Title string }
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("%v：%s", err, body)
	}
	m := map[string]string{}
	for _, it := range out.Items {
		m[it.Title] = it.ID
	}
	return m
}

func TestResourcesProwlarr(t *testing.T) {
	h := newHarness(t)
	got := fakeOffline(t, h)
	var base string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/system/status", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"appName":"Prowlarr"}`)) })
	mux.HandleFunc("GET /api/v1/search", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[
			{"title":"片子 甲","size":100,"seeders":3,"indexer":"站一","publishDate":"2026-01-02T03:04:05Z","magnetUrl":"magnet:?xt=urn:btih:aa","infoHash":"AA","protocol":"torrent"},
			{"title":"片子 甲 重复","size":100,"seeders":1,"indexer":"站二","magnetUrl":"magnet:?xt=urn:btih:aa","infoHash":"aa","protocol":"torrent"},
			{"title":"片子 乙","size":200,"seeders":9,"indexer":"站一","downloadUrl":"%[1]s/1/download?apikey=%[2]s&link=x","protocol":"torrent"},
			{"title":"片子 丙","size":300,"seeders":2,"downloadUrl":"%[1]s/2/download?apikey=%[2]s","protocol":"torrent"},
			{"title":"网页","size":300,"seeders":2,"downloadUrl":"%[1]s/3/download","protocol":"torrent"},
			{"title":"别处的链接","size":1,"seeders":50,"downloadUrl":"http://other.example.com/x.torrent","protocol":"torrent"},
			{"title":"新闻组","size":1,"seeders":0,"downloadUrl":"%[1]s/9/download","protocol":"usenet"}]`, base, testIndexerKey)
	})
	mux.HandleFunc("GET /1/download", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("d4:infod4:name1:xee")) })
	mux.HandleFunc("GET /2/download", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "magnet:?xt=urn:btih:cc")
		w.WriteHeader(http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /3/download", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>登录</html>")) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get("X-Api-Key") != testIndexerKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	defer srv.Close()
	base = srv.URL

	if s := h.do("GET", "/api/v1/resources?q=片子", "").Body.String(); !strings.Contains(s, `"state":"off"`) {
		t.Fatalf("没接索引时应该是关着的：%s", s)
	}
	if s := h.do("PUT", "/api/v1/settings/indexer", `{"url":"`+srv.URL+`","key":"wrong"}`).Body.String(); !strings.Contains(s, "indexer_unauthorized") || strings.Contains(s, "wrong") {
		t.Fatalf("错的密钥应该被拒绝：%s", s)
	}
	if s := h.do("PUT", "/api/v1/settings/indexer", `{"url":"`+srv.URL+`","key":"`+testIndexerKey+`"}`).Body.String(); !strings.Contains(s, `"kind":"prowlarr"`) || strings.Contains(s, testIndexerKey) {
		t.Fatalf("应该认出 Prowlarr，不把密钥发回来：%s", s)
	}
	if b, _ := os.ReadFile(filepath.Join(h.dir, "config.json")); strings.Contains(string(b), testIndexerKey) {
		t.Fatal("密钥要加密后才落盘")
	}
	if s := h.do("PUT", "/api/v1/settings/indexer", `{"url":"http://192.0.2.1:9696","key":""}`).Body.String(); !strings.Contains(s, "indexer_") {
		t.Fatalf("公网地址不能用 http：%s", s)
	}

	body := h.do("GET", "/api/v1/resources?q=片子", "").Body.String()
	if strings.Contains(body, testIndexerKey) || strings.Contains(body, "magnet:") || strings.Contains(body, "/download") {
		t.Fatalf("下载链接不能给页面：%s", body)
	}
	m := ids(t, body)
	if len(m) != 4 || m["别处的链接"] != "" || m["新闻组"] != "" || m["片子 甲 重复"] != "" || strings.Index(body, "片子 乙") > strings.Index(body, "片子 甲") {
		t.Fatalf("结果不对：%s", body)
	}
	dl := func(title string) string {
		return h.do("POST", "/api/v1/resources/"+m[title]+"/download", `{"dst":"/视频"}`).Body.String()
	}
	if s := dl("片子 甲"); s != "{\"tasks\":[7]}\n" || !strings.Contains(got(), "btih:aa") || !strings.Contains(got(), "/视频") {
		t.Fatalf("磁力链：%s，Lumibox 收到 %s", s, got())
	}
	if s := dl("片子 乙"); s != "{\"tasks\":[8]}\n" || got() != "torrent /视频 片子 乙.torrent d4:infod4:name1:xee" {
		t.Fatalf("种子文件：%s，Lumibox 收到 %s", s, got())
	}
	if s := dl("片子 丙"); s != "{\"tasks\":[7]}\n" || !strings.Contains(got(), "btih:cc") {
		t.Fatalf("跳到磁力链的：%s，Lumibox 收到 %s", s, got())
	}
	if s := dl("网页"); !strings.Contains(s, "indexer_error") {
		t.Fatalf("不是种子的应该说清楚：%s", s)
	}
	// 任务列表里用当时的名字，磁力链自己带名字的也认
	if s := h.do("GET", "/api/v1/offline", "").Body.String(); !strings.Contains(s, "片子 丙") || !strings.Contains(s, "Own Name") {
		t.Fatalf("任务的名字不对：%s", s)
	}
	h.do("DELETE", "/api/v1/settings/indexer", "")
	if s := dl("片子 甲"); !strings.Contains(s, "resource_gone") {
		t.Fatalf("断开以后旧结果不能再用：%s", s)
	}
}

func TestResourcesTorznab(t *testing.T) {
	h := newHarness(t)
	got := fakeOffline(t, h)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2.0/indexers/all/results/torznab/api" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("apikey") != testIndexerKey {
			w.Write([]byte(`<?xml version="1.0"?><error code="100" description="Invalid API Key"/>`))
			return
		}
		if r.URL.Query().Get("t") == "caps" {
			w.Write([]byte(`<?xml version="1.0"?><caps><server title="Jackett"/></caps>`))
			return
		}
		w.Write([]byte(`<?xml version="1.0"?><rss xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><item><title>片子</title><jackettindexer id="a">站一</jackettindexer>
			<size>500</size><pubDate>Fri, 02 Jan 2026 03:04:05 +0000</pubDate><link>magnet:?xt=urn:btih:dd&amp;dn=x</link><torznab:attr name="seeders" value="12"/></item></channel></rss>`))
	}))
	defer srv.Close()
	if s := h.do("PUT", "/api/v1/settings/indexer", `{"url":"`+srv.URL+`/","key":"no"}`).Body.String(); !strings.Contains(s, "indexer_unauthorized") {
		t.Fatalf("错的密钥：%s", s)
	}
	if s := h.do("PUT", "/api/v1/settings/indexer", `{"url":"`+srv.URL+`/","key":"`+testIndexerKey+`"}`).Body.String(); !strings.Contains(s, `"kind":"torznab"`) {
		t.Fatalf("应该认出 Jackett：%s", s)
	}
	body := h.do("GET", "/api/v1/resources?q=片子", "").Body.String()
	if !strings.Contains(body, `"seeders":12`) || !strings.Contains(body, `"size":500`) || !strings.Contains(body, "站一") || !strings.Contains(body, `"at":17673`) {
		t.Fatalf("结果不对：%s", body)
	}
	if s := h.do("POST", "/api/v1/resources/"+ids(t, body)["片子"]+"/download", `{"dst":"/"}`).Body.String(); !strings.Contains(s, "[7]") || !strings.Contains(got(), "btih:dd") {
		t.Fatalf("下载：%s，Lumibox 收到 %s", s, got())
	}
}

// Lumibox 清空任务以后编号从头来：后来粘贴的链接用了同一个编号，不能顶着以前那个的名字，也不算 Agent 加的。
func TestTaskIDReused(t *testing.T) {
	e := newAgentEnv(t, "")
	e.seed(1)
	e.tool("save_resource", map[string]any{"id": e.find("片子")[0]})
	e.mu.Lock()
	e.tasks = nil
	e.mu.Unlock()
	if s := e.do("POST", "/api/v1/offline", `{"urls":["magnet:?xt=urn:btih:bb&dn=mine"],"dst":"/私人"}`).Body.String(); !strings.Contains(s, "[100]") {
		t.Fatalf("应该是同一个编号：%s", s)
	}
	if s, _ := e.tool("list_downloads", nil); !strings.Contains(s, "还没有你交出去的下载") {
		t.Errorf("Agent 看到了你自己加的：%s", s)
	}
	if s := e.do("GET", "/api/v1/offline", "").Body.String(); strings.Contains(s, `"agent"`) || strings.Contains(s, "片子") {
		t.Errorf("下载任务页认错了：%s", s)
	}
}

func TestPrivateFoldersNoPlainDownload(t *testing.T) {
	h := newHarness(t)
	got := fakeOffline(t, h)
	if err := h.st.Update(func(st *store.State) { st.Lumibox.Hidden = []string{"/隐藏"} }); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"/隐藏", "/保密"} {
		folderStatus(t, h, "POST", "/api/v1/offline", `{"dst":"`+dir+`","urls":["https://example.com/a.zip"]}`, 403)
	}
	if got() != "" {
		t.Fatal("未授权的下载不应交给网盘")
	}
}
