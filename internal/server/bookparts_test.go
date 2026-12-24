package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

// partsIn 列出库里一部作品的各个部分；novel 的库也放在 /漫画 旁边。
func partsIn(t *testing.T, kind, work string, inside ...string) []string {
	t.Helper()
	dir := map[string]string{"comic": "/漫画", "novel": "/小说"}[kind]
	l, h := newTree(t, map[string][]string{dir: {work + "/"}, dir + "/" + work: inside})
	_ = l
	lb := h.st.Lumibox()
	lb.Libraries.Novel = []string{"/小说"}
	h.st.SetLumibox(lb)
	return partList(itemOf(t, h, kind, work).Parts)
}

// TestBookOrder：漫画、小说按卷和话排，标题里不重复书名。
func TestBookOrder(t *testing.T) {
	for _, c := range []struct {
		what, kind, work string
		inside, want     []string
	}{
		{"卷、话、番外混在一起", "comic", "星港漫游 (林某)",
			[]string{"星港漫游 番外.cbz", "星港漫游 Vol.10.cbz", "第100话.cbz", "星港漫游 Vol.02 特装版.cbz", "星港漫游 Ch.101.cbz", "星港漫游 Vol.02.cbz", "第99话.cbz", "星港漫游 Vol.01.cbz", "poster.jpg"},
			[]string{"星港漫游 Vol.01.cbz|Vol.01", "星港漫游 Vol.02.cbz|Vol.02", "星港漫游 Vol.02 特装版.cbz|Vol.02 特装版", "星港漫游 Vol.10.cbz|Vol.10", "第99话.cbz|第99话", "第100话.cbz|第100话", "星港漫游 Ch.101.cbz|Ch.101", "星港漫游 番外.cbz|星港漫游 番外"}},
		{"只写数字的跟着别的算卷", "comic", "星港漫游",
			[]string{"星港漫游 Vol.13.cbz", "12.cbz", "02.cbz", "01.cbz"}, []string{"01.cbz|01", "02.cbz|02", "12.cbz|12", "星港漫游 Vol.13.cbz|Vol.13"}},
		{"只写数字的跟着别的算话", "comic", "星港漫游",
			[]string{"第13话/", "12/", "02/"}, []string{"02|02", "12|12", "第13话|第13话"}},
		{"中文数字", "novel", "长夜行 (某某)",
			[]string{"长夜行 第十卷.epub", "长夜行 第三卷 渡口.epub", "长夜行 第二卷.epub", "长夜行 第一卷.epub"},
			[]string{"长夜行 第一卷.epub|第一卷", "长夜行 第二卷.epub|第二卷", "长夜行 第三卷 渡口.epub|第三卷 渡口", "长夜行 第十卷.epub|第十卷"}},
		{"文件夹里的点不是扩展名", "comic", "星港漫游 (林某)",
			[]string{"星港漫游 Ch.007.5/", "星港漫游 Ch.010/", "星港漫游 Ch.007/", "Ch.001/"}, []string{"Ch.001|Ch.001", "星港漫游 Ch.007|Ch.007", "星港漫游 Ch.007.5|Ch.007.5", "星港漫游 Ch.010|Ch.010"}},
		{"都认不出的照旧", "comic", "星港漫游", []string{"10.cbz", "9.cbz", "归途.cbz"}, []string{"9.cbz|9", "10.cbz|10", "归途.cbz|归途"}},
		{"同一本的几种格式", "novel", "长夜行 (某某)",
			[]string{"长夜行 (某某).pdf", "长夜行 (某某).txt", "长夜行 (某某).epub", "长夜行 (某某) (2).epub", "简介.txt", "Description.txt"},
			[]string{"长夜行 (某某).epub|长夜行 (某某)", "长夜行 (某某).txt|长夜行 (某某) · TXT|同", "长夜行 (某某).pdf|长夜行 (某某) · PDF|同", "长夜行 (某某) (2).epub|长夜行 (某某) (2)|同"}},
		{"分卷的几种格式", "novel", "长夜行",
			[]string{"长夜行 Vol.02.txt", "长夜行 Vol.01.txt", "长夜行 Vol.01.epub", "长夜行 Vol.02.epub"},
			[]string{"长夜行 Vol.01.epub|Vol.01", "长夜行 Vol.01.txt|Vol.01 · TXT|同", "长夜行 Vol.02.epub|Vol.02", "长夜行 Vol.02.txt|Vol.02 · TXT|同"}},
		{"编号不是另一份", "novel", "长夜行", []string{"长夜行 (2).txt", "长夜行 (1).txt"}, []string{"长夜行 (1).txt|长夜行 (1)", "长夜行 (2).txt|长夜行 (2)"}},
		{"外传的卷不当成正传的", "comic", "星港漫游", []string{"星港漫游外传 第01卷.cbz", "星港漫游 第02卷.cbz"}, []string{"星港漫游 第02卷.cbz|第02卷", "星港漫游外传 第01卷.cbz|星港漫游外传 第01卷"}},
	} {
		if got := partsIn(t, c.kind, c.work, c.inside...); !slices.Equal(got, c.want) {
			t.Errorf("%s：\n%s\n想要：\n%s", c.what, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
}

// 并排放的“第二部”文件夹另算一部，“第07话”照旧并进来；继续看里的标题是完整的。
func TestBookSeries(t *testing.T) {
	_, h := newTree(t, map[string][]string{
		"/漫画":      {"星港漫游/", "星港漫游 第二部/", "星港漫游 第07话/", "星港漫游 第08话.cbz"},
		"/漫画/星港漫游": {"星港漫游 Ch.001/", "星港漫游 Ch.007.5/"},
	})
	want := []string{"星港漫游 Ch.001|Ch.001", "^星港漫游 第07话|第07话", "星港漫游 Ch.007.5|Ch.007.5", "^星港漫游 第08话.cbz|第08话"}
	if got := partList(itemOf(t, h, "comic", "星港漫游").Parts); !slices.Equal(got, want) {
		t.Fatalf("得到 %q", got)
	}
	for part, title := range map[string]string{"星港漫游 Ch.007.5": "Ch.007.5", "^星港漫游 第07话": "第07话"} {
		b, _ := json.Marshal(map[string]any{"kind": "comic", "name": "星港漫游", "part": part, "pos": 3, "total": 9})
		if rec := h.do("PUT", "/api/v1/progress", string(b)); rec.Code != http.StatusOK {
			t.Fatalf("记进度：%d %s", rec.Code, rec.Body)
		}
		if s := h.do("GET", "/api/v1/home", "").Body.String(); !strings.Contains(s, `"subtitle":"`+title+`"`) {
			t.Errorf("继续看里该写 %s：%s", title, s)
		}
	}
	if rec := h.do("GET", "/api/v1/item?kind=comic&name="+url.QueryEscape("星港漫游 第二部"), ""); rec.Code == http.StatusNotFound {
		t.Error("第二部该单独打得开")
	}
	if g := groupEntries("comic", entries("星港漫游/", "星港漫游 第二部/", "星港漫游 第3季/", "星港漫游 第07话/")); g.hidden["星港漫游 第二部"] || g.hidden["星港漫游 第3季"] || g.series["星港漫游 第07话"] != "星港漫游" {
		t.Errorf("%+v", g)
	}
}

// 又多了一种格式不算更新，看完一种就算看完。
func TestBookFormatsQuiet(t *testing.T) {
	l, h := newTree(t, map[string][]string{"/漫画": {"星港漫游/"}, "/漫画/星港漫游": {"星港漫游 Vol.01.cbz"}})
	h.st.Update(func(s *store.State) {
		s.Favorites = []store.Favorite{{Kind: "comic", Dir: "/漫画", Name: "星港漫游"}}
	})
	a := newLB(Options{Store: h.st})
	look := func() int {
		a.cache.reset()
		a.follow(t.Context())
		n := 0
		for _, u := range a.updateItems() {
			n += u.Count
		}
		return n
	}
	look()
	l.set("/漫画/星港漫游", "星港漫游 Vol.01.cbz", "星港漫游 Vol.01.pdf", "poster.jpg")
	if n := look(); n != 0 {
		t.Errorf("多一种格式不算更新：%d", n)
	}
	l.set("/漫画/星港漫游", "星港漫游 Vol.01.cbz", "星港漫游 Vol.01.pdf", "poster.jpg", "星港漫游 Vol.02.cbz")
	if n := look(); n != 1 {
		t.Errorf("多了一卷要说一次：%d", n)
	}
}
