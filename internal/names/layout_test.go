package names

import (
	"fmt"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// valid 是能当文件夹名、文件名的条件：和 server.validName 一样，再加上 Windows 和各种存储的限制。
func valid(s string) error {
	switch {
	case s == "" || s == "." || s == "..":
		return fmt.Errorf("是空的")
	case strings.ContainsAny(s, "/\\\x00:*?\"<>|"):
		return fmt.Errorf("有不能用的符号")
	case strings.HasPrefix(s, "^") || strings.HasPrefix(s, "."):
		return fmt.Errorf("开头不能是 ^ 和点")
	case strings.TrimRight(strings.TrimSpace(s), ".") != s:
		return fmt.Errorf("两头有空格或点")
	case !utf8.ValidString(s):
		return fmt.Errorf("切坏了字")
	case reserved(s):
		return fmt.Errorf("是 Windows 的设备名")
	}
	for _, r := range s {
		if !unicode.IsGraphic(r) {
			return fmt.Errorf("有看不见的字符 %U", r)
		}
	}
	return nil
}

func TestClean(t *testing.T) {
	long := strings.Repeat("雾", 60)
	for in, want := range map[string]string{
		"雾港来信":                              "雾港来信",
		"  雾港  来信 . ":                       "雾港 来信",
		"Fog Harbor: Letters Home":          "Fog Harbor - Letters Home",
		"Fog:Harbor":                        "Fog：Harbor",
		"雾港来信：归途":                           "雾港来信：归途",
		"命运/零点":                             "命运 零点",
		`a\b`:                               "a b",
		"?":                                 "？",
		"What Is Fog?":                      "What Is Fog？",
		`"<雾*港>|"`:                          "＂＜雾＊港＞｜＂",
		"...雾港...":                          "雾港",
		"^雾港":                               "雾港",
		"^.^ 雾港":                            "雾港",
		"雾\u202e港\u200b来\ufeff信\x07":        "雾港来信", // 反向书写符、零宽字符、控制字符
		"雾港\t来信\n":                          "雾港 来信",
		"雾港\u3000来信":                        "雾港 来信",
		"雾港\u3164":                          "雾港",
		"雾\xff港":                            "雾港",
		"CON":                               "CON_",
		"con":                               "con_",
		"NUL.txt":                           "NUL_.txt",
		"COM1":                              "COM1_",
		"COM10":                             "COM10",
		"LPT¹":                              "LPT¹_",
		"Console":                           "Console",
		"AUX .雾":                            "AUX_.雾",
		"":                                  "",
		" . ":                               "",
		"\u200b":                            "",
		"..":                                "",
		"/":                                 "",
		long:                                strings.Repeat("雾", 30),
		"a" + long:                          "a" + strings.Repeat("雾", 29),
		strings.Repeat("a", 89) + "e\u0301": strings.Repeat("a", 89), // 不把重音和字母切开
	} {
		got := Clean(in)
		if got != want {
			t.Errorf("Clean(%q) = %q，想要 %q", in, got, want)
		}
		if again := Clean(got); again != got {
			t.Errorf("清理两次变了：%q → %q", got, again)
		}
		if got != "" && valid(got) != nil {
			t.Errorf("Clean(%q) = %q：%v", in, got, valid(got))
		}
	}
}

func TestSame(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"Fog Harbor Letters", "fog.harbor.letters", true},
		{"雾港来信：归途", "雾港来信 归途", true},
		{"ＦＯＧ　１２", "Fog 12", true},
		{"Les Lettres de l'Été", "Les Lettres de l Ete", true},
		{"Pepper & Fog", "Pepper and Fog", true},
		{"Straße", "Strasse", true},
		{"S.A.I.L", "SAIL", true},
		{"雾港・来信", "雾港来信", true},
		{"雾港来信", "雾港来信2", false},
		{"雾港来信", "霧港來信", false}, // 简繁不换算，靠换一种语言再查
		{"雾港来信", "雾港来信 第二季", false},
		{"", "", false},
		{"?", "!", false},
		{"霧の港", "霧港", false},
	} {
		if Same(c.a, c.b) != c.same {
			t.Errorf("Same(%q, %q) 应该是 %v（%q、%q）", c.a, c.b, c.same, Key(c.a), Key(c.b))
		}
	}
	g := Parse("雾港来信.Fog.Harbor.Letters.2021.1080p", nil)
	if !g.Matches("别的", "Fog Harbor: Letters") || g.Matches("别的") || g.Matches() {
		t.Error("片名里有一个相等就算对上")
	}
}

// TestLines 是方案里的例子：弹窗上“会存成”那几行。
func TestLines(t *testing.T) {
	for _, c := range []struct{ name, want, rest string }{
		{"Fog.Harbor.Letters.2021.1080p.WEB-DL.x264-GRP", "Fog Harbor Letters (2021)/;  Fog Harbor Letters (2021)", RestNone},
		{"雾港来信.2021.1080p.mkv", "雾港来信 (2021)/;  雾港来信 (2021).mkv", RestNone},
		{"雾港来信.1080p.BluRay", "雾港来信/;  雾港来信", RestNone},
		{"群星渡口.Ferry.of.Stars.S01E07.2023.1080p.WEB-DL", "群星渡口 (2023)/;  Season 01/;    群星渡口 S01E07", RestNone},
		{"[群星渡口][第一季][全8集][1080P]", "群星渡口/;  Season 01/;    群星渡口 S01E01、S01E02 …", RestUnread},
		{"群星渡口 全40集 国语 1080p", "群星渡口/;  Season 01/;    群星渡口 S01E01、S01E02 …", RestUnread}, // 没写季按第 1 季
		{"Ferry.of.Stars.S01-S02.Complete", "Ferry of Stars/;  Season 01/;    Ferry of Stars S01E01、S01E02 …;  Season 02/;    Ferry of Stars S02E01、S02E02 …", RestUnread},
		{"Ferry.of.Stars.S01-S04.1080p", "Ferry of Stars/;  Season 01/;    Ferry of Stars S01E01、S01E02 …;  …;  Season 04/;    Ferry of Stars S04E01、S04E02 …", RestUnread},
		{"[某字幕组] 纸鸢物语 第二季 / Paper Kite Story S2 - 05 [1080p]", "纸鸢物语/;  Season 02/;    纸鸢物语 S02E05", RestNone},
		{"群星渡口.S02E05.2024.1080p", "群星渡口/;  Season 02/;    群星渡口 S02E05", RestNone}, // 第二季的年份不当首播年
		{"[某字幕组] 海路漫漫 - 1085 [1080p]", "海路漫漫/;  Season 01/;    海路漫漫 S01E1085", RestNone},
		{"群星渡口.S01E01-E02.2023.1080p", "群星渡口 (2023)/;  Season 01/;    群星渡口 S01E01-E02", RestNone},
		{"Ferry.of.Stars.S00E01.1080p", "Ferry of Stars/;  Season 00/;    Ferry of Stars S00E01", RestNone},
		{"[某字幕组] 纸鸢物语 OVA [1080p]", "纸鸢物语/", RestKeep},
		{"纸鸢物语 剧场版 归途 2022 BDRip 1080p", "纸鸢物语 剧场版 归途 (2022)/;  纸鸢物语 剧场版 归途 (2022)", RestNone},
		{"雾港三部曲.1999-2007.合集.1080p", "", RestRaw},
		{"群星夜话.2024.03.08.1080p", "群星夜话/", RestKeep},
		{"[某字幕组] 纸鸢物语 最终季 - 05 [1080p]", "纸鸢物语 最终季/", RestUnread}, // 不知道第几季
		{"雾港入门手册.pdf", "", RestRaw},
		{"!!!", "", RestRaw},
	} {
		tg := Parse(c.name, nil).Target()
		var got []string
		for _, l := range tg.Lines("") {
			s := strings.Repeat("  ", l.Depth) + l.Text
			if l.Dir {
				s += "/"
			}
			got = append(got, s)
		}
		if s := strings.Join(got, ";"); s != c.want || tg.Rest() != c.rest {
			t.Errorf("%s\n  想要 %s %q\n  得到 %s %q", c.name, c.want, c.rest, s, tg.Rest())
		}
	}
	// 放进已有的文件夹：文件名照标准写，文件夹用已有的
	l := Parse("群星渡口.S01E09.1080p", nil).Target().Lines("群星渡口 全集")
	if l[0].Text != "群星渡口 全集" || l[2].Text != "群星渡口 S01E09" {
		t.Errorf("已有的文件夹：%v", l)
	}
	// 用户把片名清空、或者写了整理完什么都不剩的
	if (Target{Kind: Movie, Title: " . "}).Rest() != RestRaw || (Target{Kind: Series, Title: "\u200b", Season: new(1), Episode: new(1)}).File() != "" {
		t.Error("没有能用的片名时原样存")
	}
	if s := EpisodeName("群星渡口", 1, 120, 121); s != "群星渡口 S01E120-E121" {
		t.Error(s)
	}
}

func TestSeasonNames(t *testing.T) {
	for in, want := range map[string]string{
		"纸鸢物语 第二季":                     "纸鸢物语|2",
		"纸鸢物语 第2期":                     "纸鸢物语|2",
		"Paper Kite Story 2nd Season":  "Paper Kite Story|2",
		"Paper Kite Story Season 2":    "Paper Kite Story|2",
		"Paper Kite Story S2":          "Paper Kite Story|2",
		"纸鸢物语 第二季 归途":                  "纸鸢物语 归途|2",
		"纸鸢物语":                         "纸鸢物语|",
		"S2特工":                         "S2特工|",
		"纸鸢物语 最终季":                     "纸鸢物语 最终季|",
		"第二季":                          "第二季|",
		"Paper Kite Story: Season Two": "Paper Kite Story|2",
	} {
		base, s := SplitSeason(in)
		if got := base + "|" + numbers(s, nil); got != want {
			t.Errorf("SplitSeason(%q) = %q，想要 %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"群星渡口 (2023)":     "群星渡口|2023|",
		"群星渡口":            "群星渡口|0|",
		"群星渡口 全集":         "群星渡口|0|",
		"群星渡口 第二季":        "群星渡口|0|2",
		"群星渡口 第二季 (2024)": "群星渡口|2024|2",
		"群星渡口 第1-3季":      "群星渡口|0|",
		"雾港1999 (2021)":   "雾港1999|2021|",
		"群星渡口.2023.1080p": "群星渡口|2023|",
		"!!!":             "!!!|0|",
	} {
		title, year, s := ReadFolder(in)
		if got := fmt.Sprintf("%s|%d|%s", title, year, numbers(s, nil)); got != want {
			t.Errorf("ReadFolder(%q) = %q，想要 %q", in, got, want)
		}
	}
}

func TestCategory(t *testing.T) {
	for _, c := range []struct {
		cats []int
		want Kind
	}{
		{nil, ""}, {[]int{2000, 2040}, Movie}, {[]int{5000, 5070, 100012}, Series}, {[]int{8000}, ""}, {[]int{100001}, ""},
		{[]int{2000, 5000}, ""}, {[]int{3000, 3040}, Other}, {[]int{3020}, ""}, {[]int{7020}, Other}, {[]int{0, -1}, ""}, {[]int{2000, 7000}, ""},
	} {
		if got := category(c.cats); got != c.want {
			t.Errorf("category(%v) = %q，想要 %q", c.cats, got, c.want)
		}
	}
}

// TestOdd：测试表里写不下的怪名字。
func TestOdd(t *testing.T) {
	for in, title := range map[string]string{
		"雾港来信\u200e 2021\u200b 1080p": "雾港来信",
		"雾港\u202e来信.2021.1080p":       "雾港来信",
		"雾港来信 | 雾港书简 | 2021 | 1080p":  "雾港来信",
		"雾港往事丨第12集":                   "雾港往事",
		"雾港来信 → 2021 1080p":           "雾港来信",
		"群星夜话 第2024季 第3集":             "群星夜话",
		"\xff雾港来信.2021.1080p\xfe":     "雾港来信",
	} {
		if g := parse(in, nil, 2027); len(g.Titles) == 0 || g.Titles[0] != title {
			t.Errorf("%q：片名 %q，想要 %q", in, g.Titles, title)
		}
	}
	long := strings.Repeat("雾港来信很长", 5000)
	g := Parse(long+".2021.1080p", nil)
	if f := g.Target().Folder(); len(f) > maxName {
		t.Errorf("超长名：文件夹名有 %d 字节", len(f))
	}
	for _, in := range []string{"", " ", ".", "...", "[]", "【】", "[[[", "]]]", "第", "第季", "S", "E", "-", " - ", "《", "》", "/", "www.", "@", "\x00", "全", "更"} {
		if g := Parse(in, nil); g.Kind != Other || g.Target().Folder() != "" {
			t.Errorf("%q：得到 %+v", in, g)
		}
	}
	// 只有一个年份时，片名连着它也给出来，好多查一次
	if g := Parse("Harbor.1999.1080p", nil); g.Numbered != "Harbor 1999" || g.Year != 1999 {
		t.Errorf("Numbered = %q", g.Numbered)
	}
	// 季只有两位的才当季，拿年份当季的对不准
	if g := Parse("群星夜话 第2024季 1080p", nil); g.Season != nil || !g.Loose {
		t.Errorf("第2024季：%+v", g)
	}
	if g := Parse("Harbor (1999) 1080p", nil); g.Numbered != "" {
		t.Errorf("写在括号里的一定是年份：%q", g.Numbered)
	}
	// 名字里夹着路径也带不进目录
	for _, l := range Parse("../../etc/passwd.2021.1080p", nil).Target().Lines("") {
		if err := valid(l.Text); err != nil {
			t.Errorf("%q：%v", l.Text, err)
		}
	}
}

func seeds(f *testing.F) {
	for _, r := range table(f, "releases.txt") {
		f.Add(r[0])
	}
	for _, r := range table(f, "episodes.txt") {
		f.Add(r[0])
	}
	for _, r := range table(f, "books.txt") {
		f.Add(r[0])
	}
	for _, s := range []string{"", "\xff", "CON", "^", "雾\u202e港", "第零季", "S99E9999", "第一百一十一集", "[05][06][07]", "《》", "www.www.com", "1x02x03", "[0-10000TV]", "Con." + strings.Repeat("\"", 40), strings.Repeat("[", 500)} {
		f.Add(s)
	}
}

// FuzzParse：任何输入都不能崩，拼出来的每一段都能当文件名，加上年份、季集以后也不会太长。
func FuzzParse(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, name string) {
		for _, kind := range []Kind{"", Comic, Novel, Movie, Series, Other} {
			fuzzOne(t, name, kind)
		}
		ReadFolder(name)
		SplitSeason(name)
		if title, author := SplitAuthor(name); author != "" && Author(author) != author {
			t.Fatalf("%q：作者整理两次变了：%q %q", name, title, author)
		}
		for _, alone := range []byte{0, 'v', 'c'} {
			u, ok := ReadUnit(name, alone, "群星渡口")
			if s := UnitName("群", u); ok != (s != "群") || valid(s) != nil || u.Vol.To < u.Vol.From || u.Ch.To < u.Ch.From {
				t.Fatalf("%q：%v %v %q", name, u, ok, s)
			}
		}
	})
}

func fuzzOne(t *testing.T, name string, kind Kind) {
	t.Helper()
	{
		g := parseWith(name, nil, 2027, "", kind)
		if len(g.Titles) > maxTitles || kind != "" && g.Kind != kind && !(kind.Book() && g.Kind == Other) {
			t.Fatalf("%q：%+v", name, g)
		}
		if a := g.Author; a != "" && (valid(a) != nil || len(a) > maxAuthor || Author(a) != a) {
			t.Fatalf("%q：作者 %q", name, a)
		}
		for _, s := range g.Titles {
			if Key(s) == "" {
				t.Fatalf("%q：有个片名没有字：%q", name, g.Titles)
			}
		}
		if g.Year != 0 && (g.Year < 1900 || g.Year > 2027) {
			t.Fatalf("%q：年份 %d", name, g.Year)
		}
		if !g.Kind.Book() && (g.Season != nil && *g.Season > maxSeason || g.SeasonTo != nil && *g.SeasonTo > maxSeason) {
			t.Fatalf("%q：季太大：%s", name, show(g))
		}
		for _, n := range []*int{g.Season, g.SeasonTo, g.Episode, g.EpisodeTo} {
			if n != nil && (*n < 0 || *n > 9999) {
				t.Fatalf("%q：季或集是 %d", name, *n)
			}
		}
		if g.SeasonTo != nil && *g.SeasonTo <= *g.Season || g.EpisodeTo != nil && *g.EpisodeTo <= *g.Episode {
			t.Fatalf("%q：范围反了", name)
		}
		tg := g.Target()
		for _, l := range tg.Lines("") {
			if err := valid(l.Text); err != nil && l.Text != "…" {
				t.Fatalf("%q：%q %v", name, l.Text, err)
			}
			if len(l.Text) > 143 {
				t.Fatalf("%q：%q 有 %d 字节", name, l.Text, len(l.Text))
			}
		}
		if again := parseWith(name, nil, 2027, "", kind); show(again) != show(g) || showBook(again) != showBook(g) {
			t.Fatalf("%q：两次认的不一样", name)
		}
	}
}

func FuzzClean(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, s string) {
		c := Clean(s)
		if c == "" {
			return
		}
		if err := valid(c); err != nil {
			t.Fatalf("%q → %q：%v", s, c, err)
		}
		if again := Clean(c); again != c {
			t.Fatalf("清理两次变了：%q → %q → %q", s, c, again)
		}
		if len(c) > maxName {
			t.Fatalf("%q 有 %d 字节", c, len(c))
		}
		if !Same(c, c) && Key(c) != "" {
			t.Fatalf("%q 和自己不同", c)
		}
	})
}

func FuzzEpisode(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, name string) {
		season, from, to, ok := episode(name, []string{"群星渡口", "86"}, 2027)
		if !ok && (season != nil || from != 0 || to != 0) || ok && (from < 0 || to < from || to > 9999) {
			t.Fatalf("%q：%v %d %d %v", name, season, from, to, ok)
		}
	})
}

// BenchmarkSearch 是一次搜索的 100 条结果。
func BenchmarkSearch(b *testing.B) {
	rows := table(b, "releases.txt")
	b.ReportAllocs()
	for b.Loop() {
		for i := range 100 {
			Parse(rows[i*5%len(rows)][0], nil)
		}
	}
}

func TestTargetName(t *testing.T) {
	for _, c := range []struct {
		t    Target
		want string
	}{
		{Target{Kind: Movie, Title: "雾港来信", Year: 2021}, "雾港来信 (2021)"},
		{Target{Kind: Series, Title: "群星渡口", Year: 2023, Season: new(1), Episode: new(7)}, "群星渡口 (2023) S01E07"},
		{Target{Kind: Series, Title: "群星渡口", Season: new(1), Episode: new(7), EpisodeTo: new(8)}, "群星渡口 S01E07-E08"},
		{Target{Kind: Series, Title: "群星渡口", Year: 2023, Season: new(2)}, "群星渡口 (2023) S02"},
		{Target{Kind: Series, Title: "群星渡口", Year: 2023, Season: new(1), SeasonTo: new(3)}, "群星渡口 (2023) S01-S03"},
		{Target{Kind: Series, Title: "群星渡口", Year: 2023}, "群星渡口 (2023)"},
		{Target{Kind: Series, Title: "群星夜话", Loose: true}, ""},
		{Target{Kind: Comic, Title: "星港漫游", Author: "林某", Season: new(3)}, "星港漫游 (林某) Vol.03"},
		{Target{Kind: Comic, Title: "星港漫游", Author: "林某", Season: new(1), SeasonTo: new(12)}, "星港漫游 (林某) Vol.01-12"},
		{Target{Kind: Comic, Title: "星港漫游", Episode: new(7), Point: 5}, "星港漫游 Ch.007.5"},
		{Target{Kind: Novel, Title: "长夜行", Author: "某某"}, "长夜行 (某某)"},
		{Target{Kind: Other, Title: "离线地图"}, ""},
	} {
		if got := c.t.Name(); got != c.want {
			t.Errorf("%+v：%q，应该是 %q", c.t, got, c.want)
		}
	}
}
