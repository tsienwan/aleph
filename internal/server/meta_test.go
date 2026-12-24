package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tsienwan/aleph/internal/lumibox"
)

func TestFavorites(t *testing.T) {
	lb := fakeLumibox(t)
	defer lb.Close()
	h := newHarness(t)
	h.connect(lb.URL)

	if rec := h.do("PUT", "/api/v1/favorites", `{"kind":"comic","dir":"/secret","name":"cover.jpg","on":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("库以外的目录不能收藏，得到 %d", rec.Code)
	}
	if rec := h.do("PUT", "/api/v1/favorites", `{"kind":"comic","dir":"/漫画","name":"../x","on":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("带路径的名字不能收藏，得到 %d", rec.Code)
	}
	if rec := h.do("PUT", "/api/v1/favorites", `{"kind":"comic","dir":"/漫画","name":"星港漫游","on":true}`); rec.Code != http.StatusOK {
		t.Fatalf("收藏失败：%d %s", rec.Code, rec.Body)
	}
	var media struct{ Items []Item }
	json.Unmarshal(h.do("GET", "/api/v1/media?kind=comic", "").Body.Bytes(), &media)
	fav := 0
	for _, it := range media.Items {
		if it.Favorite {
			fav++
			if it.ID != "星港漫游" {
				t.Fatalf("收藏标记打错了：%s", it.ID)
			}
		}
	}
	if fav != 1 {
		t.Fatalf("应该有一项收藏，得到 %d", fav)
	}
	var home struct{ Favorites []Item }
	json.Unmarshal(h.do("GET", "/api/v1/home", "").Body.Bytes(), &home)
	if len(home.Favorites) != 1 || home.Favorites[0].Title != "星港漫游" {
		t.Fatalf("首页的收藏不对：%+v", home.Favorites)
	}
	if got := h.do("GET", "/api/v1/item?kind=comic&dir=/漫画&name=星港漫游", "").Body.String(); !strings.Contains(got, `"favorite":true`) {
		t.Fatalf("详情里应该标着收藏：%s", got)
	}
	h.do("PUT", "/api/v1/favorites", `{"kind":"comic","dir":"/漫画","name":"星港漫游","on":false}`)
	json.Unmarshal(h.do("GET", "/api/v1/home", "").Body.Bytes(), &home)
	if len(home.Favorites) != 0 {
		t.Fatal("取消收藏之后首页不该再有")
	}
}

// fakeMeta 是假的 TMDB、Bangumi、Open Library 和图片服务器，都在一个地址上。
func fakeMeta(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("GET /3/configuration", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "good-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("GET /3/search/multi", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "good-key" || r.URL.Query().Get("language") != "zh-CN" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"results":[{"id":7,"media_type":"movie","title":"电影七","original_title":"Seven","release_date":"2001-02-03","overview":"简介七","poster_path":"/p7.png"},{"id":9,"media_type":"person","name":"某人"}]}`))
	})
	mux.HandleFunc("GET /3/movie/7", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("append_to_response") != "credits" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Write([]byte(`{"id":7,"title":"电影七","original_title":"Seven","release_date":"2001-02-03","overview":"完整的简介七","poster_path":"/p7.png",
			"tagline":"一句话","vote_average":8.04,"genres":[{"name":"剧情"},{"name":"科幻"}],
			"credits":{"cast":[{"name":"演员甲","id":11,"character":"船长","profile_path":"/a.png"},{"name":"演员乙","id":12,"character":"领航员","profile_path":"/../x.png"}],
			"crew":[{"name":"导演丙","id":13,"job":"Director","profile_path":""},{"name":"灯光丁","job":"Gaffer"}]}}`))
	})
	mux.HandleFunc("POST /v0/search/subjects", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), `"type":[1]`) || r.Header.Get("User-Agent") == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Write([]byte(`{"data":[{"id":42,"name":"Star Port","name_cn":"星港","summary":"漫画简介","date":"2010-01-01","images":{"large":"` + srv.URL + `/img/b.png"}}]}`))
	})
	mux.HandleFunc("GET /v0/subjects/42", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":42,"name":"Star Port","name_cn":"星港","summary":"漫画的完整简介","date":"2010-01-01","images":{"large":"` + srv.URL + `/img/b.png"}}`))
	})
	png := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("\x89PNG\r\n\x1a\nmeta"))
	}
	mux.HandleFunc("GET /t/p/w500/p7.png", png)
	mux.HandleFunc("GET /t/p/w185/a.png", png)
	mux.HandleFunc("GET /v0/subjects/42/persons", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":21,"name":"画师","relation":"作者","images":{"medium":"` + srv.URL + `/img/b.png"}},{"name":"编辑","relation":"责任编辑"}]`))
	})
	mux.HandleFunc("GET /img/b.png", png)
	mux.HandleFunc("GET /img/evil.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<script>"))
	})
	srv = httptest.NewServer(mux)
	return srv
}

func TestMeta(t *testing.T) {
	lb := fakeLumibox(t)
	defer lb.Close()
	m := fakeMeta(t)
	defer m.Close()
	saved := []string{tmdbAPI, tmdbImage, bgmAPI}
	savedHosts := imageHosts
	tmdbAPI, tmdbImage, bgmAPI, imageHosts, testMeta = m.URL+"/3", m.URL+"/t/p/", m.URL, []string{"127.0.0.1"}, true
	defer func() {
		tmdbAPI, tmdbImage, bgmAPI, imageHosts, testMeta = saved[0], saved[1], saved[2], savedHosts, false
	}()
	h := newHarness(t)
	h.connect(lb.URL)

	// TMDB 要先填密钥，填错的不保存，密钥本身不返回。
	if rec := h.do("GET", "/api/v1/meta/search?kind=video&source=tmdb&q=七", ""); !strings.Contains(rec.Body.String(), "tmdb_key_required") {
		t.Fatalf("没有密钥时应该提示先填：%s", rec.Body)
	}
	if rec := h.do("PUT", "/api/v1/settings/meta", `{"tmdb_key":"bad-key"}`); rec.Code == http.StatusOK {
		t.Fatal("错的密钥不该保存")
	}
	if rec := h.do("PUT", "/api/v1/settings/meta", `{"tmdb_key":"good-key"}`); rec.Code != http.StatusOK {
		t.Fatalf("保存密钥失败：%d %s", rec.Code, rec.Body)
	}
	if got := h.do("GET", "/api/v1/settings/meta", "").Body.String(); strings.Contains(got, "good-key") || !strings.Contains(got, `"tmdb":true`) {
		t.Fatalf("设置里不该出现密钥本身：%s", got)
	}

	var res struct{ Results []metaResult }
	json.Unmarshal(h.do("GET", "/api/v1/meta/search?kind=video&source=tmdb&q=七&lang=zh", "").Body.Bytes(), &res)
	if len(res.Results) != 1 || res.Results[0].ID != "movie:7" || res.Results[0].Year != "2001" || !strings.HasPrefix(res.Results[0].Poster, "/api/v1/meta/poster?u=") {
		t.Fatalf("TMDB 的搜索结果不对：%+v", res.Results)
	}
	if rec := h.do("GET", res.Results[0].Poster, ""); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("转发搜索结果的封面失败：%d", rec.Code)
	}
	if rec := h.do("GET", "/api/v1/meta/poster?u="+m.URL+"/img/evil.html", ""); rec.Code == http.StatusOK {
		t.Fatal("不是图片的不该转发")
	}
	if rec := h.do("GET", "/api/v1/meta/poster?u=https://example.com/a.png", ""); rec.Code == http.StatusOK {
		t.Fatal("不认识的主机不该转发")
	}
	if rec := h.do("GET", "/api/v1/meta/search?kind=comic&source=tmdb&q=x", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("漫画不能查 TMDB，得到 %d", rec.Code)
	}
	// 来源要整个对上，不能只是来源名的一部分。
	if rec := h.do("GET", "/api/v1/meta/search?kind=video&source=tm&q=x", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("不认识的来源应该被拒绝，得到 %d", rec.Code)
	}

	// 选定一条：资料按编号重新取，封面存在 Aleph 这边，标题、封面、简介都换成查来的。
	if rec := h.do("POST", "/api/v1/meta", `{"kind":"video","dir":"/视频","name":"电影.mkv","source":"tmdb","id":"movie:7/../x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("编号格式不对应该拒绝，得到 %d", rec.Code)
	}
	if rec := h.do("POST", "/api/v1/meta", `{"kind":"video","dir":"/视频","name":"电影.mkv","source":"tmdb","id":"movie:7","lang":"zh"}`); rec.Code != http.StatusOK {
		t.Fatalf("选定资料失败：%d %s", rec.Code, rec.Body)
	}
	body := h.do("GET", "/api/v1/item?kind=video&dir=/视频&name=电影.mkv", "").Body.Bytes()
	if !strings.Contains(string(body), `"title":"电影七"`) || !strings.Contains(string(body), `"description":"完整的简介七"`) || !strings.Contains(string(body), `"description_source":"tmdb"`) || !strings.Contains(string(body), "v=m") {
		t.Fatalf("详情没有换成查来的资料：%s", body)
	}
	var detail struct {
		Info struct {
			Genres  []string
			Rating  float64
			Tagline string
			People  []struct{ Name, Role, Job, Photo string }
		}
	}
	json.Unmarshal(body, &detail)
	ppl := detail.Info.People
	if detail.Info.Rating != 8 || detail.Info.Tagline != "一句话" || len(detail.Info.Genres) != 2 || len(ppl) != 3 ||
		ppl[0].Name != "导演丙" || ppl[0].Job != "director" || ppl[0].Photo != "" ||
		ppl[1].Name != "演员甲" || ppl[1].Role != "船长" || ppl[1].Photo == "" || ppl[2].Photo != "" {
		t.Fatalf("演职人员、类型、评分不对：%s", body)
	}
	if rec := h.do("GET", ppl[1].Photo, ""); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("演员的照片应该存在 Aleph 这边：%d", rec.Code)
	}
	if rec := h.do("GET", "/api/v1/meta/image?f=../index.json", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("不是资料里的图片应该 404，得到 %d", rec.Code)
	}
	var media struct{ Items []Item }
	json.Unmarshal(h.do("GET", "/api/v1/media?kind=video", "").Body.Bytes(), &media)
	var cover string
	for _, it := range media.Items {
		if it.ID == "电影.mkv" {
			cover = it.Cover
			if it.Title != "电影七" {
				t.Fatalf("媒体页的标题没换：%s", it.Title)
			}
		}
	}
	if rec := h.do("GET", cover, ""); rec.Code != http.StatusOK || rec.Body.String() != "\x89PNG\r\n\x1a\nmeta" {
		t.Fatalf("封面应该是查来的那张：%d %q", rec.Code, rec.Body)
	}

	// Bangumi 查漫画。
	json.Unmarshal(h.do("GET", "/api/v1/meta/search?kind=comic&source=bangumi&q=星港&lang=zh", "").Body.Bytes(), &res)
	if len(res.Results) != 1 || res.Results[0].Title != "星港" || res.Results[0].Original != "Star Port" {
		t.Fatalf("Bangumi 的搜索结果不对：%+v", res.Results)
	}
	if rec := h.do("POST", "/api/v1/meta", `{"kind":"comic","dir":"/漫画","name":"星港漫游","source":"bangumi","id":"42"}`); rec.Code != http.StatusOK {
		t.Fatalf("选定 Bangumi 的资料失败：%d %s", rec.Code, rec.Body)
	}
	if got := h.do("GET", "/api/v1/item?kind=comic&dir=/漫画&name=星港漫游", "").Body.String(); !strings.Contains(got, "漫画的完整简介") ||
		!strings.Contains(got, `"name":"画师"`) || !strings.Contains(got, `"job":"author"`) || strings.Contains(got, "编辑") {
		t.Fatalf("Bangumi 的简介或作者没用上：%s", got)
	}

	// 不用查来的资料了：回到 Lumibox 里的。
	if rec := h.do("DELETE", "/api/v1/meta?kind=video&dir=/视频&name=电影.mkv", ""); rec.Code != http.StatusOK {
		t.Fatalf("清掉资料失败：%d", rec.Code)
	}
	if got := h.do("GET", "/api/v1/item?kind=video&dir=/视频&name=电影.mkv", "").Body.String(); strings.Contains(got, "电影七") {
		t.Fatalf("清掉之后不该再用查来的资料：%s", got)
	}
	if rec := h.do("GET", ppl[1].Photo, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("清掉之后照片也该删掉，得到 %d", rec.Code)
	}
}

// TestCoverBeside 检查选定资料后封面写回 Lumibox：放在作品旁边、用播放器都认的名字、只新建不覆盖。
func TestCoverBeside(t *testing.T) {
	m := fakeMeta(t)
	defer m.Close()
	saved := []string{tmdbAPI, tmdbImage, bgmAPI}
	savedHosts := imageHosts
	tmdbAPI, tmdbImage, bgmAPI, imageHosts, testMeta = m.URL+"/3", m.URL+"/t/p/", m.URL, []string{"127.0.0.1"}, true
	defer func() {
		tmdbAPI, tmdbImage, bgmAPI, imageHosts, testMeta = saved[0], saved[1], saved[2], savedHosts, false
	}()

	// 一个能写的假 Lumibox：上传的文件会出现在目录里，同名的拒绝。
	var mu sync.Mutex
	dirs := map[string][]lumibox.Entry{
		"/":        {{Name: "视频", IsDir: true}, {Name: "漫画", IsDir: true}},
		"/视频":      {{Name: "电影.mkv", Size: 9}, {Name: "已有.mkv", Size: 9}, {Name: "已有.jpg", Size: 3}, {Name: "剧集", IsDir: true}},
		"/视频/剧集":   {{Name: "第1集.mp4", Size: 9}},
		"/漫画":      {{Name: "星港漫游", IsDir: true}},
		"/漫画/星港漫游": {{Name: "001.jpg", Size: 3}},
	}
	uploads := map[string]string{}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/token", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"user":{"id":1,"name":"tester","role":"user"},"paths":["/"],"read_only":false}`))
	})
	mux.HandleFunc("/api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		items, ok := dirs[r.URL.Query().Get("path")]
		b, _ := json.Marshal(items)
		mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":{"code":"not_found","message":"目录不存在"}}`))
			return
		}
		w.Write([]byte(`{"path":"","write":true,"items":` + string(b) + `}`))
	})
	mux.HandleFunc("PUT /api/v1/fs/upload", func(w http.ResponseWriter, r *http.Request) {
		dir, name := r.URL.Query().Get("dir"), r.URL.Query().Get("name")
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		for _, e := range dirs[dir] {
			if e.Name == name {
				w.WriteHeader(http.StatusConflict)
				w.Write([]byte(`{"error":{"code":"exists","message":"已存在"}}`))
				return
			}
		}
		dirs[dir] = append(dirs[dir], lumibox.Entry{Name: name, Size: int64(len(b))})
		uploads[dir+"/"+name] = string(b)
		w.Write([]byte(`{}`))
	})
	lbx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	defer lbx.Close()

	h := newHarness(t)
	if rec := h.do("PUT", "/api/v1/settings/lumibox", `{"url":"`+lbx.URL+`","token":"`+testToken+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接失败：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("PUT", "/api/v1/settings/libraries", `{"video":["/视频"],"comic":["/漫画"],"novel":[]}`); rec.Code != http.StatusOK {
		t.Fatalf("设置库目录失败：%d %s", rec.Code, rec.Body)
	}
	h.do("PUT", "/api/v1/settings/meta", `{"tmdb_key":"good-key"}`)

	apply := func(body string) (out struct{ Saved, Skipped string }) {
		t.Helper()
		rec := h.do("POST", "/api/v1/meta", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("选定资料失败：%d %s", rec.Code, rec.Body)
		}
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	const poster = "\x89PNG\r\n\x1a\nmeta"

	// 单个视频文件：旁边写一张 电影-poster.png。
	if got := apply(`{"kind":"video","dir":"/视频","name":"电影.mkv","source":"tmdb","id":"movie:7"}`); got.Saved != "电影-poster.png" || uploads["/视频/电影-poster.png"] != poster {
		t.Fatalf("电影的封面没写到旁边：%+v %v", got, uploads)
	}
	// 再选一次：已经有了，不覆盖。
	if got := apply(`{"kind":"video","dir":"/视频","name":"电影.mkv","source":"tmdb","id":"movie:7"}`); got.Saved != "" || got.Skipped != "exists" {
		t.Fatalf("已经写过的不该再写：%+v", got)
	}
	// 旁边本来就有同名封面图（已有.jpg）：不另写一张。
	if got := apply(`{"kind":"video","dir":"/视频","name":"已有.mkv","source":"tmdb","id":"movie:7"}`); got.Skipped != "exists" || uploads["/视频/已有-poster.png"] != "" {
		t.Fatalf("已有封面的不该再写：%+v", got)
	}
	// 视频文件夹：写在文件夹里面，叫 poster.png，和视频在一起。
	if got := apply(`{"kind":"video","dir":"/视频","name":"剧集","source":"tmdb","id":"movie:7"}`); got.Saved != "剧集/poster.png" || uploads["/视频/剧集/poster.png"] != poster {
		t.Fatalf("剧集的封面没写进文件夹：%+v %v", got, uploads)
	}
	// 漫画文件夹：写在旁边，免得变成漫画的一页。
	if got := apply(`{"kind":"comic","dir":"/漫画","name":"星港漫游","source":"bangumi","id":"42"}`); got.Saved != "星港漫游-poster.png" || uploads["/漫画/星港漫游-poster.png"] == "" {
		t.Fatalf("漫画的封面没写到文件夹旁边：%+v %v", got, uploads)
	}
	if len(uploads) != 3 {
		t.Fatalf("应该只写了 3 张封面：%v", uploads)
	}

	// 写进去的封面图不会变成片库里的一项。
	var media struct{ Items []Item }
	json.Unmarshal(h.do("GET", "/api/v1/media?kind=video", "").Body.Bytes(), &media)
	for _, it := range media.Items {
		if strings.Contains(it.ID, "poster") {
			t.Fatalf("封面图不该出现在片库里：%s", it.ID)
		}
	}
}

func TestBesideCover(t *testing.T) {
	entries := []lumibox.Entry{{Name: "甲-poster.jpg"}, {Name: "乙.png"}, {Name: "乙-poster.jpg"}, {Name: "丙-poster", IsDir: true}, {Name: "丁-poster.txt"}}
	cases := map[string]string{"甲": "甲-poster.jpg", "乙": "乙.png", "丙": "", "丁": ""}
	for stem, want := range cases {
		e, ok := besideCover(entries, stem)
		if (want == "") == ok || (ok && e.Name != want) {
			t.Errorf("%s 的封面应该是 %q，得到 %q %v", stem, want, e.Name, ok)
		}
	}
	file := lumibox.Entry{Name: "电影.2001.mkv"}
	if into, name := coverBeside("video", "/视频", file, "image/jpeg"); into != "/视频" || name != "电影.2001-poster.jpg" {
		t.Errorf("视频文件的封面位置不对：%s %s", into, name)
	}
	if into, name := coverBeside("video", "/视频", lumibox.Entry{Name: "剧.S01", IsDir: true}, "image/webp"); into != "/视频/剧.S01" || name != "poster.webp" {
		t.Errorf("视频文件夹的封面位置不对：%s %s", into, name)
	}
	if into, name := coverBeside("novel", "/书", lumibox.Entry{Name: "书.v2", IsDir: true}, "image/png"); into != "/书" || name != "书.v2-poster.png" {
		t.Errorf("小说文件夹的封面位置不对：%s %s", into, name)
	}
	if _, name := coverBeside("video", "/视频", file, "image/svg+xml"); name != "" {
		t.Errorf("不认识的图片格式不该写：%s", name)
	}
}
