package names

import (
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// showBook 把认出来的写成 books.txt 里的样子。
func showBook(g Guess) string {
	kind := map[Kind]string{Movie: "电影", Series: "剧集", Comic: "漫画", Novel: "小说", Other: "其他"}[g.Kind]
	if g.Doubt(DoubtKind) {
		kind += "?"
	}
	if !g.Kind.Book() {
		title := ""
		if len(g.Titles) > 0 {
			title = g.Titles[0]
		}
		return title + " | | | | " + kind
	}
	titles := strings.Join(g.Titles, "; ")
	if g.Doubt(DoubtTitle) {
		titles += " ?"
	}
	q := func(s, what string) string {
		if g.Doubt(what) {
			return s + "?"
		}
		return s
	}
	ch := numbers(g.Episode, g.EpisodeTo)
	if g.Point > 0 {
		ch += "." + strconv.Itoa(g.Point)
	}
	cells := []string{titles, q(g.Author, DoubtAuthor), q(numbers(g.Season, g.SeasonTo), DoubtSeason), q(ch, DoubtEpisode), kind}
	return strings.Join(strings.Fields(strings.Join(cells, " | ")), " ")
}

func TestBooks(t *testing.T) {
	rows := table(t, "books.txt")
	if len(rows) < 134 {
		t.Fatalf("测试表只剩 %d 条", len(rows))
	}
	bad := 0
	for _, r := range rows {
		if len(r) != 8 {
			t.Fatalf("这一行的格数不对：%q", r)
		}
		lib := map[string]Kind{"漫画": Comic, "小说": Novel, "影视": Movie}[r[2]]
		want := strings.Join(strings.Fields(strings.Join(r[3:], " | ")), " ")
		if got := showBook(parseWith(r[0], cats(t, r[1]), 2027, lib, "")); got != want {
			bad++
			t.Errorf("%s | %s | %s\n  想要 %s\n  得到 %s", r[0], r[1], r[2], want, got)
		}
	}
	t.Logf("%d 条，错 %d", len(rows), bad)
}

// 逐条核对 testdata/volumes.txt。那张表和 Lumibox 仓库里的一样：预告的名字和实际存成的才对得上。
func TestVolumes(t *testing.T) {
	rows := table(t, "volumes.txt")
	if len(rows) < 110 {
		t.Fatalf("测试表只剩 %d 条", len(rows))
	}
	num := func(s Span) string {
		if !s.OK {
			return ""
		}
		one := func(n Num) string { return strings.TrimSuffix(strconv.FormatFloat(float64(n)/10, 'f', 1, 64), ".0") }
		if s.To > s.From {
			return one(s.From) + "-" + one(s.To)
		}
		return one(s.From)
	}
	for _, r := range rows {
		name, folder := strings.CutSuffix(r[0], "/")
		if !folder {
			name = strings.TrimSuffix(name, path.Ext(name))
		}
		u, ok := ReadUnit(name, map[string]byte{"卷": 'v', "话": 'c'}[r[2]], r[1])
		if got, want := num(u.Vol)+" | "+num(u.Ch), r[3]+" | "+r[4]; got != want || ok != (got != " | ") {
			t.Errorf("%s | %s | %s\n  想要 %s\n  得到 %s", r[0], r[1], r[2], want, got)
		}
	}
}

func TestAuthor(t *testing.T) {
	for in, want := range map[string]string{
		"林某": "林某", "林某×陈某": "林某", "林某 & 陈某": "林某", "原作：林某": "林某", "[雾]简·某": "简·某", "（雾）某某 著": "某某", "Jane Doe, John Roe": "Jane Doe",
		"佚名": "", "未知": "", "Various Authors": "", "合著": "", "": "", "2021": "", "a/b": "a", "\x9b#0A": "0A",
		strings.Repeat("长", 20): "",
	} {
		if got := Author(in); got != want {
			t.Errorf("Author(%q) = %q，想要 %q", in, got, want)
		}
	}
	for in, want := range map[string][2]string{
		"长夜行 (某某)":             {"长夜行", "某某"},
		"长夜行（某某）":              {"长夜行", "某某"},
		"长夜行":                  {"长夜行", ""},
		"长夜行 (2021)":           {"长夜行", ""},
		"长夜行 (2019-2021)":      {"长夜行", ""},
		"长夜行 (完结)":             {"长夜行", ""},
		"星港漫游 (漫画)":            {"星港漫游", ""},
		"长夜行 (上)":              {"长夜行 (上)", ""},
		"星港漫游 (完全版)":           {"星港漫游 (完全版)", ""},
		"长夜行 (第二部)":            {"长夜行 (第二部)", ""},
		"长夜行 (上) (某某)":         {"长夜行 (上)", "某某"},
		"Star Harbor (J. Doe)": {"Star Harbor", "J. Doe"},
		"(某某)":                 {"(某某)", ""},
	} {
		if title, author := SplitAuthor(in); title != want[0] || author != want[1] {
			t.Errorf("SplitAuthor(%q) = %q, %q", in, title, author)
		}
	}
	for _, c := range []struct {
		a, b string
		want bool
	}{{"林某", "林 某", true}, {"林某", "林某某", false}, {"雾岛渡", "霧島渡", false}, {"雾岛渡口", "霧島渡口", true}, {"林甲", "林乙", false}, {"Jane Doe", "jane  doe", true}, {"Jane Doe", "Jane Roe", false}, {"", "", false}} {
		if got := SameAuthor(c.a, c.b); got != c.want {
			t.Errorf("SameAuthor(%q, %q) = %v", c.a, c.b, got)
		}
	}
	if got := WorkFolder("星港漫游: 归途", "林某×陈某"); got != "星港漫游 - 归途 (林某)" {
		t.Errorf("WorkFolder = %q", got)
	}
}

// 弹窗里看到的文件夹、文件名和“其余的”。
func TestBookLines(t *testing.T) {
	for name, want := range map[string]string{
		"[漫画][林某][星港漫游][第01-12卷]":             "星港漫游 (林某) / 星港漫游 Vol.01、星港漫游 Vol.02 … unread",
		"[林某] 星港漫游 第03卷 漫画":                   "星港漫游 (林某) / 星港漫游 Vol.03",
		"[某汉化组] 星港漫游 第7.5话":                   "星港漫游 / 星港漫游 Ch.007.5",
		"[某汉化组] 星港漫游 第01-30话":                 "星港漫游 / 星港漫游 Ch.001、星港漫游 Ch.002 … unread",
		"[漫画][星港漫游][01-12]":                   "星港漫游 unread",
		"《长夜行》作者：某某 全本 txt":                   "长夜行 (某某) / 长夜行 (某某)",
		"长夜行 作者：某某 第1-1200章.txt":              "长夜行 (某某) / 长夜行 (某某).txt",
		"长夜行 全5册 作者：某某 epub":                  "长夜行 (某某) / 长夜行 Vol.01、长夜行 Vol.02 … unread",
		"长夜行 第3卷 作者：某某 epub":                  "长夜行 (某某) / 长夜行 Vol.03",
		"Star Harbor v01-05 + c021-025 manga": "Star Harbor / Star Harbor Vol.01、Star Harbor Vol.02 … / Star Harbor Ch.021、Star Harbor Ch.022 … unread",
	} {
		tg := Parse(name, nil).Target()
		var got []string
		for _, l := range tg.Lines("") {
			got = append(got, l.Text)
		}
		s := strings.Join(got, " / ")
		if r := tg.Rest(); r != "" {
			s += " " + r
		}
		if s != want {
			t.Errorf("%s\n  想要 %s\n  得到 %s", name, want, s)
		}
	}
}

// 自己选了类型的，按选的认；书名和作者的几种读法都给出来。
func TestParseAs(t *testing.T) {
	const name = "[星港漫游][01-12]"
	if g := ParseAs(name, nil, Comic); g.Kind != Comic || g.Titles[0] != "星港漫游" || g.Doubt(DoubtKind) {
		t.Errorf("%+v", g)
	}
	if g := ParseAs("长夜行 第01-12集 1080p", nil, Novel); g.Kind != Novel || g.Titles[0] != "长夜行" {
		t.Errorf("%+v", g)
	}
	if g := ParseAs("星港漫游 漫画 第01-10话", nil, Series); g.Kind != Series || g.Titles[0] != "星港漫游" || *g.EpisodeTo != 10 {
		t.Errorf("%+v", g)
	}
	if g := ParseIn(name, nil, Comic); g.Kind != Comic {
		t.Errorf("%+v", g)
	}
	if g := ParseIn(name, nil, ""); g.Kind != Series {
		t.Errorf("%+v", g)
	}
	want := []Work{{"星港漫游", "林某"}, {"林某", "星港漫游"}}
	if got := Parse("[星港漫游][林某][第01-12卷][漫画]", nil).Works(); !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
}

// 卷和话的写法，和 Lumibox 的 bookName 用同一组例子。
func TestUnitName(t *testing.T) {
	for want, u := range map[string]Unit{
		"星港漫游":                 {},
		"星港漫游 Vol.01":          {Vol: One(1)},
		"星港漫游 Vol.120":         {Vol: One(120)},
		"星港漫游 Vol.01-03":       {Vol: Span{10, 30, true}},
		"星港漫游 Ch.001-1200":     {Ch: Span{10, 12000, true}},
		"星港漫游 Vol.02 Ch.007.5": {Vol: One(2), Ch: Span{75, 75, true}},
		"星港漫游 Vol.00 Ch.000":   {Vol: One(0), Ch: One(0)},
		"星港漫游 Vol.02.5 Ch.010": {Vol: Span{25, 25, true}, Ch: One(10)},
	} {
		if got := UnitName("星港漫游", u); got != want {
			t.Errorf("%q，想要 %q", got, want)
		}
	}
}
