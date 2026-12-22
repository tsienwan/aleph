package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

func TestBookmarks(t *testing.T) {
	lbx := fakeLumibox(t)
	defer lbx.Close()
	h := newHarness(t)
	h.connect(lbx.URL)

	list := func(body string) []store.Bookmark {
		t.Helper()
		var out struct{ Bookmarks []store.Bookmark }
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatalf("书签列表不对：%s", body)
		}
		return out.Bookmarks
	}
	add := func(body string) []store.Bookmark {
		t.Helper()
		rec := h.do("POST", "/api/v1/bookmarks", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("加书签失败：%d %s", rec.Code, rec.Body)
		}
		return list(rec.Body.String())
	}

	add(`{"kind":"comic","dir":"/漫画","name":"星港漫游","part":"第10话","pos":3,"total":20}`)
	add(`{"kind":"comic","dir":"/漫画","name":"星港漫游","part":"第2话","pos":7,"total":20,"note":"  这里\n很好看  "}`)
	got := add(`{"kind":"comic","dir":"/漫画","name":"星港漫游","part":"第2话","pos":1,"total":20}`)
	// 按章节的自然顺序（第 2 话在第 10 话前面）和页码排好；摘录去掉多余的空白。
	if len(got) != 3 || got[0].Pos != 1 || got[1].Pos != 7 || got[2].Part != "第10话" || got[1].Note != "这里 很好看" || got[0].ID == "" {
		t.Fatalf("书签顺序不对：%+v", got)
	}
	// 同一处不重复加。
	if got := add(`{"kind":"comic","dir":"/漫画","name":"星港漫游","part":"第2话","pos":7,"total":20}`); len(got) != 3 {
		t.Fatalf("同一处不该再加一个：%d", len(got))
	}
	// 摘录太长时截断。
	long := strings.Repeat("字", 200)
	got = add(`{"kind":"comic","dir":"/漫画","name":"星港漫游","part":"第3话","pos":1,"total":20,"note":"` + long + `"}`)
	for _, b := range got {
		if b.Part == "第3话" && len([]rune(b.Note)) != maxBookmarkNote+1 {
			t.Fatalf("摘录应该截到 %d 字：%d", maxBookmarkNote, len([]rune(b.Note)))
		}
	}

	q := "/api/v1/bookmarks?kind=comic&dir=" + url.QueryEscape("/漫画") + "&name=" + url.QueryEscape("星港漫游")
	rec := h.do("GET", q, "")
	if got := list(rec.Body.String()); rec.Code != http.StatusOK || len(got) != 4 {
		t.Fatalf("查书签不对：%d %s", rec.Code, rec.Body)
	}
	// 别的作品看不到这些书签。
	rec = h.do("GET", "/api/v1/bookmarks?kind=comic&dir="+url.QueryEscape("/漫画")+"&name="+url.QueryEscape("单行本.cbz"), "")
	if got := list(rec.Body.String()); len(got) != 0 {
		t.Fatalf("别的作品不该有书签：%s", rec.Body)
	}

	// 删掉一个，返回这部作品剩下的。
	rec = h.do("DELETE", "/api/v1/bookmarks/"+got[0].ID, "")
	if got := list(rec.Body.String()); rec.Code != http.StatusOK || len(got) != 3 {
		t.Fatalf("删书签不对：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("DELETE", "/api/v1/bookmarks/"+got[0].ID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("删过的再删应该是 404，得到 %d", rec.Code)
	}

	// 只认漫画、小说和选定的库目录，名字不能带路径。
	for _, bad := range []string{
		`{"kind":"video","dir":"/视频","name":"电影.mkv","pos":1}`,
		`{"kind":"comic","dir":"/secret","name":"x","pos":1}`,
		`{"kind":"comic","dir":"/漫画","name":"../secret","pos":1}`,
		`{"kind":"comic","dir":"/漫画","name":"星港漫游","part":"a/b","pos":1}`,
		`{"kind":"comic","dir":"/漫画","name":"星港漫游","pos":-1}`,
	} {
		if rec := h.do("POST", "/api/v1/bookmarks", bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s 应该被拒绝，得到 %d", bad, rec.Code)
		}
	}
}
