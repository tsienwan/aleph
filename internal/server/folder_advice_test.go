package server

import (
	"encoding/json"
	"maps"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

func TestSaveKind(t *testing.T) {
	for _, c := range []struct {
		title string
		cats  []int
		want  string
	}{
		{"雾港来信.2021.2160p.HDR.HEVC", []int{2000}, "movie"},
		{"异国漫游.夏日漫步.2021.1080p", []int{2000}, "movie"},
		{"Nova.S02E08.1080p.WEB-DL", nil, "series"},
		{"群星渡口 第三季 全12集 1080p", []int{5000}, "series"},
		{"[新番] 纸鸢来信 - 05 [1080p]", nil, "anime"},
		{"[日漫] 纸鸢来信.S02E03", nil, "anime"},
		{"[動畫電影] 蓝湾.2021.1080p", []int{2000}, "anime"},
		{"星门.OVA.1080p", []int{5000}, "anime"},
		{"ANIME_星门.S01E01.1080p", []int{5000}, "anime"},
		{"星门.S01E01.1080p", []int{5000, 5070}, "anime"},
		{"[Comic][林某][星港漫游][第03卷].cbz", []int{7030}, "comic"},
		{"《长夜行》（精校版全本）作者：某某.txt", []int{7020}, "novel"},
		{"渡口.epub", []int{7020}, "novel"},
		{"离线地图工具 v2.3 x64", []int{4000}, ""},
		{"未标明类型", nil, ""},
		{"05.mp4", nil, ""},
	} {
		t.Run(c.title, func(t *testing.T) {
			g := names.Parse(c.title, c.cats)
			if got := saveKind(g, c.title, c.cats); got != c.want {
				t.Fatalf("分类得到 %q，希望 %q，解析为 %s，疑点 %v", got, c.want, g.Kind, g.Doubts)
			}
		})
	}
	if k := saveKind(names.Guess{Kind: names.Series, Doubts: []string{names.DoubtKind}}, "动漫", []int{5070}); k != "" {
		t.Fatal("类型不确定时不应推荐")
	}
	for _, book := range []names.Kind{names.Comic, names.Novel} {
		if k := saveKind(names.Guess{Kind: book}, "动画原作", []int{5070}); k != string(book) {
			t.Fatal("不应把已经识别的书籍当成动漫视频")
		}
	}
}

func TestFolderAdviceLibraries(t *testing.T) {
	for _, c := range []struct {
		name string
		libs store.Libraries
		want map[string]string
	}{
		{"对应类型优先", store.Libraries{Video: []string{"/收藏", "/影片", "/剧", "/动画"}, Comic: []string{"/连载"}, Novel: []string{"/书房"}}, map[string]string{"movie": "/影片", "series": "/剧", "anime": "/动画", "comic": "/连载", "novel": "/书房"}},
		{"通用影视库", store.Libraries{Video: []string{"/影视"}}, map[string]string{"movie": "/影视", "series": "/影视", "anime": "/影视"}},
		{"同类型多根不猜", store.Libraries{Video: []string{"/甲/电影", "/乙/电影", "/甲/TV Series", "/乙/Anime", "/备用一", "/备用二"}, Comic: []string{"/甲/漫画", "/乙/漫画"}, Novel: []string{"/小说"}}, map[string]string{"series": "/甲/TV Series", "anime": "/乙/Anime", "novel": "/小说"}},
		{"只能用对应媒体库", store.Libraries{Video: []string{"/漫画"}, Comic: []string{"/电影"}, Novel: []string{"/动画"}}, nil},
		{"空库不填", store.Libraries{}, nil},
		{"忽略根目录", store.Libraries{Video: []string{"/"}, Comic: []string{"/"}, Novel: []string{"/"}}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := libraryRecommendations(c.libs); !maps.Equal(got, c.want) {
				t.Fatalf("推荐目录 %v，希望 %v", got, c.want)
			}
		})
	}
	libs := store.Libraries{Video: []string{"/媒体/电影", "/助手/电影", "/剧集"}, Comic: []string{"/漫画"}}
	allowed := []string{"/助手/电影", "/收件箱"}
	if d := recommendFolder("movie", allowed, map[string]string{"movie": "/媒体/电影"}, libs); d != "/助手/电影" {
		t.Fatal("推荐不能越过助手的目录范围")
	}
	if d := recommendFolder("movie", allowed, map[string]string{"movie": "/收件箱"}, libs); d != "/收件箱" {
		t.Fatal("优先推荐授权中明确设置的目录")
	}
	if d := recommendFolder("novel", allowed, nil, libs); d != "" {
		t.Fatal("不能用别的媒体库代替小说库")
	}
	if d := recommendFolder("", allowed, nil, libs); d != "" {
		t.Fatal("未知类型不指定目录")
	}
}

// 走同一份索引和同一个登录用户。网页按媒体库建议，助手只能看获准的目录。
func TestResourceWebRecommendations(t *testing.T) {
	e := newAgentEnv(t, `["/助手/电影","/助手/动漫"]`)
	e.seed(4)
	for i, v := range []struct {
		title string
		cat   int
	}{
		{"雾港来信.2021.2160p.HDR.HEVC", 2000},
		{"纸鸢来信.S01E01.1080p", 5070},
		{"星港漫游.第03卷.cbz", 7030},
		{"离线地图工具 v2.3 x64", 4000},
	} {
		e.items[i]["title"] = v.title
		e.items[i]["categories"] = []map[string]int{{"id": v.cat}}
	}
	if err := e.st.Update(func(st *store.State) {
		st.Lumibox.Libraries = store.Libraries{Video: []string{"/媒体/电影", "/媒体/动漫"}, Comic: []string{"/媒体/漫画"}}
	}); err != nil {
		t.Fatal(err)
	}
	rec := e.do("GET", "/api/v1/resources?q=片子", "")
	var all struct{ Items []resourceView }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &all) != nil || len(all.Items) != 4 {
		t.Fatal("网页查找失败")
	}
	for i, want := range []string{"/媒体/电影", "/媒体/动漫", "/媒体/漫画", ""} {
		if got := all.Items[i].Recommended; got != want {
			t.Fatalf("第 %d 项建议 %q，希望 %q", i, got, want)
		}
	}
	if strings.Count(rec.Body.String(), `"recommended":`) != 3 || strings.Contains(rec.Body.String(), "/助手/") {
		t.Fatal("网页不给未识别资源推荐，不采用助手的偏好")
	}
	items, err := e.again().rs.lookFor(t.Context(), "片子", true, e.st.AgentRes().Active()[0])
	if err != nil || len(items) != 4 {
		t.Fatal("助手查找失败")
	}
	for _, item := range items {
		if item.Recommended != "" {
			t.Fatal("助手的查找结果不能附带网页的建议")
		}
	}
	reply, ok := e.tool("find_resources", map[string]any{"query": "片子"})
	if !ok || strings.Contains(reply, "/媒体/") || !strings.Contains(reply, `推荐目录 "/助手/动漫"`) || !strings.Contains(reply, `推荐目录 "/助手/电影"`) {
		t.Fatal("助手应分别推荐授权内的目录")
	}
	// 建议不是下载时的强制目标，也不会因为查找就发起下载。
	if e.sent() != 0 || e.do("POST", "/api/v1/resources/"+all.Items[0].ID+"/download", `{"dst":"/用户选择"}`).Code != 200 ||
		e.sent() != 1 || !strings.HasPrefix(e.got[0], "/用户选择 ") {
		t.Fatal("用户手工选择优先")
	}
}

func TestResourceDemoRecommendations(t *testing.T) {
	st, err := store.Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	rs := resources{a: newLB(Options{Store: st, Demo: true})}
	w := httptest.NewRecorder()
	rs.search(w, httptest.NewRequest("GET", "/api/v1/resources?q=片子", nil))
	var all struct{ Items []resourceView }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &all) != nil || len(all.Items) != len(demoResources) {
		t.Fatal("演示搜索失败")
	}
	seen := map[string]string{}
	for i, v := range all.Items {
		kind := saveKind(v.Guess, v.Title, demoResources[i].Cats)
		seen[kind] = v.Recommended
	}
	if !maps.Equal(seen, map[string]string{"movie": "/影视", "series": "/影视", "anime": "/影视", "comic": "/漫画", "novel": "/小说", "": ""}) {
		t.Fatalf("演示推荐目录不符合媒体库设置 %v", seen)
	}
}
