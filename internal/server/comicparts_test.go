package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"
)

type pagesOut struct {
	Count   int
	Version string
}

func pagesOf(t *testing.T, h *harness, name, part string) (out pagesOut) {
	t.Helper()
	rec := h.do("GET", "/api/v1/pages?kind=comic&name="+url.QueryEscape(name)+"&part="+url.QueryEscape(part), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("%s 的 %q 翻不开：%d %s", name, part, rec.Code, rec.Body)
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

// TestPosterNotPage：写进作品文件夹的封面不算一页，也不会多出一话。
func TestPosterNotPage(t *testing.T) {
	const dir, name = "/漫画/星港漫游", "星港漫游"
	tree := func(dirs map[string][]string) *harness {
		t.Helper()
		dirs["/漫画"] = []string{name + "/"}
		_, h := newTree(t, dirs)
		return h
	}
	for _, c := range []struct {
		what   string
		inside []string
		want   []string
	}{
		{"有卷，加海报", []string{"第01卷.cbz", "poster.jpg"}, []string{"第01卷.cbz|第01卷"}},
		{"有卷，加原来的封面", []string{"第01卷.cbz", "Cover.png", "folder.jpg", "front.webp", "封面.jpg"}, []string{"第01卷.cbz|第01卷"}},
		{"有话的文件夹，加封面", []string{"第01话/", "poster.webp", "cover.jpg"}, []string{"第01话|第01话"}},
		{"只有海报和打不开的格式", []string{"第01卷.cbr", "poster.jpg"}, nil},
		{"只有封面和打不开的格式", []string{"第01卷.cbr", "cover.jpg"}, nil},
		{"只有海报", []string{"poster.jpg"}, nil},
		{"招募图排在最后", []string{"第01卷.cbz", "第02卷.cbz", "poster.jpg", "招募.jpg", "a.jpg"}, []string{"第01卷.cbz|第01卷", "第02卷.cbz|第02卷", "|星港漫游|同"}},
		{"散图多的照旧是第一话", []string{"001.jpg", "002.jpg", "003.jpg", "004.jpg", "第02话.cbz"}, []string{"|星港漫游", "第02话.cbz|第02话"}},
		{"全是散图，张数再少也是它自己", []string{"001.jpg", "poster.jpg"}, []string{"|星港漫游"}},
	} {
		h := tree(map[string][]string{dir: c.inside})
		if got := partList(itemOf(t, h, "comic", name).Parts); !slices.Equal(got, c.want) {
			t.Errorf("%s：得到 %q，想要 %q", c.what, got, c.want)
		}
	}

	pages := func(part string, dirs map[string][]string) pagesOut {
		t.Helper()
		return pagesOf(t, tree(dirs), name, part)
	}
	// 全是散图：加海报以后页数和版本号都不变，cover.jpg 照旧是第一页
	loose := []string{"001.jpg", "002.jpg", "cover.jpg"}
	before := pages("", map[string][]string{dir: loose})
	after := pages("", map[string][]string{dir: append(slices.Clone(loose), "poster.jpg")})
	if before.Count != 3 || before != after {
		t.Errorf("散图加海报：之前 %+v，之后 %+v", before, after)
	}
	// 旁边有别的话时，封面不混进散图里
	if got := pages("", map[string][]string{dir: {"001.jpg", "招募.jpg", "cover.jpg", "poster.jpg", "第02话/"}}); got.Count != 2 {
		t.Errorf("散图应该是 2 页：%+v", got)
	}
	// 一话的文件夹里，叫 poster、cover 的照样是一页
	if got := pages("第01话", map[string][]string{dir: {"第01话/"}, dir + "/第01话": {"01.jpg", "poster.jpg", "cover.jpg"}}); got.Count != 3 {
		t.Errorf("一话里面的 poster 也是一页：%+v", got)
	}
}

// TestFinishedWithExtraImage：看完最后一卷就算看完，后面那张招募图不算下一话。
func TestFinishedWithExtraImage(t *testing.T) {
	_, h := newTree(t, map[string][]string{"/漫画": {"星港漫游/"}, "/漫画/星港漫游": {"第01卷.cbz", "第02卷.cbz", "招募.jpg", "poster.jpg"}})
	body, _ := json.Marshal(map[string]any{"kind": "comic", "name": "星港漫游", "part": "第02卷.cbz", "pos": 200, "total": 200})
	if rec := h.do("PUT", "/api/v1/progress", string(body)); rec.Code != http.StatusOK {
		t.Fatalf("记进度：%d %s", rec.Code, rec.Body)
	}
	if !itemOf(t, h, "comic", "星港漫游").Finished {
		t.Error("看完最后一卷应该算看完了")
	}
}
