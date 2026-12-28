package server

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// states 把写的结果排成“cover=saved info=exists”。
func states(files any) string {
	var out []string
	switch list := files.(type) {
	case []fileState:
		for _, f := range list {
			out = append(out, f.Kind+"="+f.State)
		}
	case []any:
		for _, f := range list {
			m := f.(map[string]any)
			out = append(out, fmt.Sprint(m["kind"], "=", m["state"]))
		}
	}
	return strings.Join(out, " ")
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s：网盘里有 %q，应该是 %q", what, got, want)
	}
}

const nastyText = "一封 <b>信</b> & \"引号\" ]]> 'x'\n第二段 a < b &amp;"

// 电影：海报和 movie.nfo 一起写，目录只列一次；内容能被读回，特殊字符不坏；清掉 Aleph 的资料以后自己也读得回来。
func TestWriteMovie(t *testing.T) {
	s := newSite(t)
	s.body("/3/movie/900001", fogMovie)
	s.png("/t/p/w500/fog.png")
	const name = "雾港来信 (2021)"
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files(name + "/"), "/影视/" + name: files(name+".mkv", name+" - 2160p.mkv")})
	a := infoHarness(t, d)
	if got := states(a.choose(t, "video", "/影视", name, "tmdb", "movie:900001")["files"]); got != "cover=saved info=saved" {
		t.Fatalf("应该都写了：%s", got)
	}
	same(t, "电影", d.wrote(), []string{"/影视/" + name + "/movie.nfo", "/影视/" + name + "/poster.png"})
	body := d.files["/影视/"+name+"/movie.nfo"]
	var doc struct {
		Title    string   `xml:"title"`
		Original string   `xml:"originaltitle"`
		Plot     string   `xml:"plot"`
		Runtime  int      `xml:"runtime"`
		Director []string `xml:"director"`
		ID       struct {
			Type  string `xml:"type,attr"`
			Value string `xml:",chardata"`
		} `xml:"uniqueid"`
		Actors []struct {
			Name, Role, Thumb string
			TMDB              string `xml:"tmdbid"`
		} `xml:"actor"`
	}
	if err := xml.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("读不回来：%v\n%s", err, body)
	}
	if doc.Title != "雾港来信" || doc.Original != "Fog Harbor Letters" || doc.Plot != "一封信。" || doc.Runtime != 112 || len(doc.Director) != 2 || doc.ID.Type != "tmdb" || doc.ID.Value != "900001" || len(doc.Actors) != 2 || doc.Actors[0].TMDB != "900101" {
		t.Fatalf("内容不对：%+v\n%s", doc, body)
	}
	if !strings.Contains(body, "[scrape url]") || !strings.HasSuffix(body, "</movie>\nhttps://www.themoviedb.org/movie/900001\n") || !strings.Contains(body, "/h632/lin.png") {
		t.Fatalf("缺了给 Kodi 看的几样：%s", body)
	}

	// 写的这一步只列一次目录
	tg, _ := a.lookup(t.Context(), "video", "/影视", name)
	a.parts(t.Context(), tg)
	d.lists = map[string]int{}
	it, _ := a.o.Infos.Get("video", "/影视", name)
	a.writeBeside(t.Context(), tg, a.withCover(t.Context(), it), true)
	if d.lists["/影视/"+name] != 1 || len(d.over) != 0 {
		t.Fatalf("应该只列一次、内容没变不重写：%v %v", d.lists, d.over)
	}

	rec := call(a.metaClear, "DELETE", "/api/v1/meta?"+urlOf("video", "/影视", name), nil)
	if !strings.Contains(rec.Body.String(), `"left":true`) || len(d.wrote()) != 2 {
		t.Fatalf("清掉资料不动网盘里的，但要说一声：%s", rec.Body)
	}
	a.cache.reset()
	if got := a.openItem(t, "video", "/影视", name); got.Description != "一封信。" {
		t.Fatalf("应该读得回自己写的简介：%q", got.Description)
	}
}

func urlOf(kind, dir, name string) string {
	return url.Values{"kind": {kind}, "dir": {dir}, "name": {name}}.Encode()
}

// 哪些写、叫什么名字、放在哪；放进去以后集数、话数、章数、媒体库里的项目都不变。
func TestInfoFiles(t *testing.T) {
	d := newDrive(t, map[string][]lumibox.Entry{
		"/影视":             files("剧/", "两部电影/", "散放.mkv", "散放的一集 S01E01.mkv", "番剧/", "movie/"),
		"/影视/剧":           files("Season 01/"),
		"/影视/剧/Season 01": files("剧 S01E01.mkv", "剧 S01E02.mkv"),
		"/影视/两部电影":        files("甲.mkv", "乙.mkv"),
		"/影视/番剧":          files("01.mkv", "02.mkv"),
		"/影视/movie":       files("movie.mkv"),
		"/漫画":             files("星港漫游/", "散图/", "单行本.cbz"),
		"/漫画/星港漫游":        files("Vol.01.cbz", "Vol.02.cbz"),
		"/漫画/散图":          files("001.jpg", "002.jpg"),
		"/小说":             files("长夜行/", "多卷/", "单本.epub"),
		"/小说/长夜行":         files("长夜行.epub", "长夜行.txt"),
		"/小说/多卷":          files("多卷 Vol.01.epub", "多卷 Vol.02.epub"),
	})
	a := infoHarness(t, d)
	count := func() string {
		a.cache.reset()
		out := ""
		for _, k := range []string{"video", "comic", "novel"} {
			out += fmt.Sprint(strings.Count(call(a.media, "GET", "/api/v1/media?kind="+k, nil).Body.String(), `"id":`), " ")
			for _, dir := range []string{"/影视", "/漫画", "/小说"} {
				for _, e := range d.dirs[dir] {
					if tg, err := a.lookup(t.Context(), k, dir, e.Name); err == nil {
						list, _ := a.parts(t.Context(), tg)
						out += fmt.Sprint(k, e.Name, len(list), " ")
						if k == "comic" && len(list) > 0 {
							_, _, pages, _ := a.pageList(t.Context(), tg, list[0].ID)
							out += fmt.Sprint(pages)
						}
					}
				}
			}
		}
		return out
	}
	before := count()
	for _, c := range []struct{ kind, dir, name, source, id, want string }{
		{"video", "/影视", "剧", "tmdb", "tv:1", "/影视/剧/tvshow.nfo"},
		{"video", "/影视", "两部电影", "tmdb", "movie:1", ""},
		{"video", "/影视", "散放.mkv", "tmdb", "movie:1", "/影视/散放.nfo"},
		{"video", "/影视", "散放的一集 S01E01.mkv", "tmdb", "tv:1", ""},
		{"video", "/影视", "番剧", "bangumi", "1", "/影视/番剧/tvshow.nfo"},
		{"video", "/影视", "movie", "bangumi", "2", "/影视/movie/movie.nfo"},
		{"comic", "/漫画", "星港漫游", "bangumi", "3", "/漫画/星港漫游/ComicInfo.xml"},
		{"comic", "/漫画", "散图", "bangumi", "3", "/漫画/散图/ComicInfo.xml"},
		{"comic", "/漫画", "单行本.cbz", "bangumi", "3", ""},
		{"novel", "/小说", "长夜行", "bangumi", "4", "/小说/长夜行/metadata.opf"},
		{"novel", "/小说", "多卷", "bangumi", "4", ""},
		{"novel", "/小说", "单本.epub", "bangumi", "4", ""},
	} {
		tg, err := a.lookup(t.Context(), c.kind, c.dir, c.name)
		if err != nil {
			t.Fatal(err)
		}
		x := applied{info: store.Info{Kind: c.kind, Dir: c.dir, Name: c.name, Connection: a.o.Store.Lumibox().Connection, Source: c.source, SourceID: c.id, Title: "标题", Author: "某某", Overview: nastyText + strings.Repeat("长", 2900), Lang: "zh-CN", Genres: []string{"科幻"}}}
		for i := range 16 {
			x.cast = append(x.cast, store.Shown{Credit: store.Credit{Name: strings.Repeat("名", 80), Role: strings.Repeat("角", 80), Ref: fmt.Sprint("tmdb:", i), Photo: "https://image.tmdb.org/t/p/w185/x.jpg"}})
		}
		d.files = map[string]string{}
		got := a.writeBeside(t.Context(), tg, x, false)
		want := []string{}
		if c.want != "" {
			want = append(want, c.want)
		}
		same(t, c.name, d.wrote(), want)
		if c.want == "" {
			if len(got) != 0 {
				t.Errorf("%s 不该写的不用提：%+v", c.name, got)
			}
			continue
		}
		body := d.files[c.want]
		if err := xml.Unmarshal([]byte(body), new(struct{ X string })); err != nil || len(body) >= maxDesc {
			t.Errorf("%s 的资料文件不对（%d 字节）：%v", c.name, len(body), err)
		}
		if strings.Contains(body, "themoviedb.org/tv/1") != (c.id == "tv:1") {
			t.Errorf("%s 末尾的网址不对", c.name)
		}
		if desc := a.description(t.Context(), tg); !strings.HasPrefix(desc, "一封 ") || !strings.Contains(desc, "& \"引号\" ]]> 'x'\n第二段 a < b") {
			t.Errorf("%s 的简介读回来不对：%.60q", c.name, desc)
		}
	}
	if after := count(); strings.ReplaceAll(after, "video散放.nfo0 ", "") != before {
		t.Errorf("放进资料文件以后，内容变了：\n%s\n%s", before, after)
	}
}

// 有实际海报时也只往整剧或单独一季的目录写，不能按集写，不能污染媒体库根目录。
func TestSeriesSidecars(t *testing.T) {
	for _, tc := range []struct {
		name, file, source, id, want string
	}{
		{"散放 S01E01.mkv", "", "tmdb", "tv:1", ""},
		{"散放 第2集.mp4", "", "bangumi", "2", ""},
		{"散放 EP03", "03.mkv", "bangumi", "2", ""},
		{"散放 S01E04", "本集.mp4", "tmdb", "tv:1", ""},
		{"第一季", "01.mkv", "bangumi", "2", "tvshow.nfo"},
		{"群星渡口 第二季", "01.mkv", "bangumi", "2", "tvshow.nfo"},
		{"群星渡口", "群星渡口 S01E01.mkv", "bangumi", "2", "tvshow.nfo"},
		{"电影 2", "电影 2.mkv", "bangumi", "3", "movie.nfo"},
		{"电影 2.mkv", "", "tmdb", "movie:2", "电影 2.nfo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := "/影视"
			top := tc.name
			if tc.file != "" {
				top += "/"
			}
			d := newDrive(t, map[string][]lumibox.Entry{root: files(top), root + "/" + tc.name: files(tc.file)})
			a := infoHarness(t, d)
			tg, err := a.lookup(t.Context(), "video", root, tc.name)
			if err != nil {
				t.Fatal(err)
			}
			x := applied{info: store.Info{Connection: a.o.Store.Lumibox().Connection, Source: tc.source, SourceID: tc.id, Title: "示例", CoverOld: "cover.img", Overview: "整部的简介"}, img: []byte("cover"), ctype: "image/jpeg"}
			got := a.writeBeside(t.Context(), tg, x, true)
			if tc.want == "" {
				if len(got) != 0 || len(d.wrote()) != 0 {
					t.Fatalf("散集不写海报或资料：%+v %v", got, d.wrote())
				}
				if _, err := a.frameCover(t.Context(), tg.c, root, tg.e); err != errNoCover {
					t.Fatalf("散集不应自动截帧：%v", err)
				}
				return
			}
			prefix, poster := root+"/", "电影 2-poster.jpg"
			if tg.e.IsDir {
				prefix, poster = prefix+top, "poster.jpg"
			}
			same(t, tc.name, d.wrote(), []string{prefix + poster, prefix + tc.want})
		})
	}
}

func TestSeriesDescription(t *testing.T) {
	const dir = "/影视/星港"
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("星港/"), dir: files("星港 S01E01.mkv")})
	a := infoHarness(t, d)
	tg, err := a.lookup(t.Context(), "video", "/影视", "星港")
	if err != nil {
		t.Fatal(err)
	}
	d.put(dir, "A S01E01.nfo", "<episodedetails><plot>单集</plot></episodedetails>")
	d.put(dir, "01.nfo", "<episodedetails><plot>旧分集</plot></episodedetails>")
	if got := a.description(t.Context(), tg); got != "" {
		t.Fatalf("不应把单集简介当作整剧：%s", got)
	}
	d.put(dir, "Season.nfo", "<season><plot>一季</plot></season>")
	a.cache.reset()
	if got := a.description(t.Context(), tg); got != "一季" {
		t.Fatalf("应使用这一季的简介：%s", got)
	}
	x := applied{info: store.Info{Connection: a.o.Store.Lumibox().Connection, Source: "tmdb", SourceID: "tv:1", Title: "星港", Overview: "来自资料库"}}
	before := d.wrote()
	if got := a.writeBeside(t.Context(), tg, x, false); states(got) != "info=exists" || len(d.over) != 0 {
		t.Fatalf("已有季简介，不应再写一份：%s", states(got))
	}
	same(t, "保留原有资料文件", d.wrote(), before)
	d.put(dir, "TVSHOW.NFO", "<tvshow><plot>整剧</plot></tvshow>")
	a.cache.reset()
	if got := a.description(t.Context(), tg); got != "整剧" {
		t.Fatalf("应优先读取整剧简介：%s", got)
	}
}

// 不写的几种：令牌只读；有人自己放的（不分大小写）；目录里有别人写的资料文件；自动的写过一次就不再写。
func TestWriteRefused(t *testing.T) {
	s := newSite(t)
	s.body("/3/movie/900001", fogMovie)
	s.png("/t/p/w500/fog.png")
	setup := func(more map[string]string) (*drive, *lb, target) {
		d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("甲/"), "/影视/甲": files("甲.mkv")})
		for n, b := range more {
			d.put("/影视/甲", n, b)
		}
		a := infoHarness(t, d)
		tg, err := a.lookup(t.Context(), "video", "/影视", "甲")
		if err != nil {
			t.Fatal(err)
		}
		return d, a, tg
	}
	auto := pick{kind: "video", dir: "/影视", name: "甲", source: "tmdb", id: "movie:900001"}
	for _, c := range []struct {
		name string
		more map[string]string
		want string
	}{
		{"资源里带的说明", map[string]string{"说明.nfo": "发布组 & 说明"}, "cover=saved info=saved"},
		{"自己放的 Movie.NFO", map[string]string{"Movie.NFO": "x"}, "cover=saved info=exists"},
		{"别人写的资料文件", map[string]string{"甲.nfo": "<?xml?><Movie><title>x</title></Movie>"}, "cover=saved info=exists"},
		{"已有封面", map[string]string{"Cover.jpg": "x"}, "cover=exists info=saved"},
	} {
		for _, manual := range []bool{false, true} {
			d, a, tg := setup(c.more)
			p := auto
			p.manual = manual
			_, got, err := a.applyInfo(t.Context(), tg, p)
			if err != nil || states(got) != c.want {
				t.Errorf("%s（手动 %v）：%v %s", c.name, manual, err, states(got))
			}
			for n, b := range c.more {
				if d.files["/影视/甲/"+n] != b {
					t.Errorf("%s：动了别人的文件", c.name)
				}
			}
		}
	}

	d, a, tg := setup(nil)
	d.noWrite = true
	if _, got, _ := a.applyInfo(t.Context(), tg, auto); states(got) != "cover=read_only info=read_only" || len(d.wrote()) != 0 {
		t.Errorf("只读的不该写：%s", states(got))
	}
	d.noWrite = false
	if _, got, _ := a.applyInfo(t.Context(), tg, auto); states(got) != "cover=saved info=saved" {
		t.Errorf("能写以后应该补上：%s", states(got))
	}
	d.drop("/影视/甲/movie.nfo")
	d.drop("/影视/甲/poster.png")
	a.cache.reset()
	if _, got, _ := a.applyInfo(t.Context(), tg, auto); len(got) != 0 || len(d.wrote()) != 0 {
		t.Errorf("自己删掉的不该又冒出来：%s %v", states(got), d.wrote())
	}

	// 以前写在文件夹旁边的封面还算数
	d, a, tg = setup(nil)
	d.put("/影视", "甲-poster.jpg", "旧的")
	a.cache.reset()
	if _, got, _ := a.applyInfo(t.Context(), tg, auto); states(got) != "cover=exists info=saved" {
		t.Errorf("旁边的旧封面应该算已经有了：%s", states(got))
	}

	// 所选目录不是媒体库：照样写，不存资料
	d, a, _ = setup(nil)
	d.dirs["/下载"] = files("乙/")
	d.dirs["/下载/乙"] = files("乙.mkv")
	tg = target{c: lumibox.New(d.URL, testToken), kind: "video", dir: "/下载", full: "/下载/乙", e: lumibox.Entry{Name: "乙", IsDir: true}}
	x, got, err := a.applyInfo(t.Context(), tg, pick{kind: "video", dir: "/下载", name: "乙", source: "tmdb", id: "movie:900001"})
	if _, had := a.o.Infos.Get("video", "/下载", "乙"); err != nil || had || x.kept || states(got) != "cover=saved info=saved" || !strings.Contains(d.files["/下载/乙/movie.nfo"], "林见川") {
		t.Errorf("不是媒体库的也该写：%v %v %s", err, had, states(got))
	}

	// 封面没取到：说一声，资料文件照样写
	s = newSite(t)
	s.body("/3/movie/900001", fogMovie)
	_, a, tg = setup(nil)
	if _, got, _ := a.applyInfo(t.Context(), tg, auto); states(got) != "cover=failed info=saved" {
		t.Errorf("封面没取到：%s", states(got))
	}
}

// 换一条资料：没改过的换成新的，名字不一样的不留两份；改过的不动；没有删除权限时说一声，资料照样换。
func TestReplaceFiles(t *testing.T) {
	s := newSite(t)
	s.body("/3/movie/900001", fogMovie)
	s.body("/3/tv/900002", `{"id":900002,"name":"群星渡口","poster_path":"/port.jpg"}`)
	s.png("/t/p/w500/fog.png")
	s.HandleFunc("GET /t/p/w500/port.jpg", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("\xff\xd8\xff\xe0jpg")) })
	s.body("/3/movie/900003", `{"id":900003,"title":"第三部","poster_path":"/third.png"}`)
	s.png("/t/p/w500/third.png")
	d := newDrive(t, map[string][]lumibox.Entry{"/影视": files("甲/"), "/影视/甲": files("甲.mkv")})
	a := infoHarness(t, d)
	choose := func(id string) string {
		return states(a.choose(t, "video", "/影视", "甲", "tmdb", id)["files"])
	}
	choose("movie:900001")
	if got := choose("movie:900003"); got != "cover=saved info=saved" || !strings.Contains(d.files["/影视/甲/movie.nfo"], "第三部") || !strings.Contains(d.files["/影视/甲/poster.png"], "third") || len(d.over) != 2 {
		t.Fatalf("没改过的应该换成新的：%s %v", got, d.over)
	}
	d.failPut = true
	if got := choose("tv:900002"); got != "cover=failed info=failed" {
		t.Fatalf("上传失败：%s", got)
	}
	same(t, "新文件没写成，旧的不能丢", d.wrote(), []string{"/影视/甲/movie.nfo", "/影视/甲/poster.png"})
	d.failPut = false
	if got := choose("tv:900002"); got != "cover=saved info=saved" {
		t.Fatalf("换成剧集：%s", got)
	}
	same(t, "换成剧集", d.wrote(), []string{"/影视/甲/poster.jpg", "/影视/甲/tvshow.nfo"})

	d.files["/影视/甲/tvshow.nfo"] += "我加的"
	d.noDel = true
	if got := choose("tv:900002"); got != "cover=saved info=edited" {
		t.Fatalf("改过的不该动：%s", got)
	}
	if got := choose("movie:900003"); got != "cover=denied info=edited" || a.openItem(t, "video", "/影视", "甲").Title != "第三部" {
		t.Fatalf("没有删除权限：%s", got)
	}
	same(t, "没有删除权限，不多写一张海报", d.wrote(), []string{"/影视/甲/poster.jpg", "/影视/甲/tvshow.nfo"})
	if !strings.HasSuffix(d.files["/影视/甲/tvshow.nfo"], "我加的") || !strings.Contains(d.files["/影视/甲/poster.jpg"], "jpg") {
		t.Fatal("不该动网盘里的文件")
	}

	// 改名以后记着的文件名跟着换，还能换成新的
	d.noDel = false
	d.dirs["/影视"] = files("乙/")
	d.dirs["/影视/乙"] = d.dirs["/影视/甲"]
	for _, n := range []string{"poster.jpg", "tvshow.nfo"} {
		d.files["/影视/乙/"+n] = d.files["/影视/甲/"+n]
	}
	a.o.Infos.Renamed("/影视", "甲", "乙")
	a.cache.reset()
	if got := states(a.choose(t, "video", "/影视", "乙", "tmdb", "movie:900001")["files"]); got != "cover=saved info=edited" {
		t.Fatalf("改名以后应该还认得自己写的海报：%s", got)
	}
}

// Calibre 导出的简介带着 HTML：去掉标签，当纯文本显示。
func TestCalibreDesc(t *testing.T) {
	d := newDrive(t, map[string][]lumibox.Entry{"/小说": files("长夜行/"), "/小说/长夜行": files("长夜行.epub")})
	d.put("/小说/长夜行", "metadata.opf", `<package><metadata><dc:description xml:lang="zh">&lt;div&gt;&lt;p class="x"&gt;第一段 &amp;amp; 后面&lt;/p&gt;&lt;p&gt;第二段&lt;br/&gt;换行&lt;/p&gt;&lt;/div&gt;</dc:description></metadata></package>`)
	a := infoHarness(t, d)
	tg, _ := a.lookup(t.Context(), "novel", "/小说", "长夜行")
	if got := a.description(t.Context(), tg); got != "第一段 & 后面\n第二段\n换行" {
		t.Fatalf("得到 %q", got)
	}
}
