package names

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// table 读一张测试表：去掉注释和空行，按“→”和“|”切开。
func table(t testing.TB, file string) (rows [][]string) {
	t.Helper()
	b, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "# ") || line == "#" || strings.HasPrefix(line, "## ") {
			continue
		}
		in, want, ok := strings.Cut(line, " →")
		if !ok {
			t.Fatalf("%s 里这一行没有箭头：%s", file, line)
		}
		var cells []string
		for _, c := range append(strings.Split(in, "|"), strings.Split(want, "|")...) {
			cells = append(cells, strings.TrimSpace(c))
		}
		rows = append(rows, cells)
	}
	return rows
}

func numbers(a, b *int) string {
	switch {
	case a == nil:
		return ""
	case b == nil:
		return strconv.Itoa(*a)
	}
	return fmt.Sprintf("%d-%d", *a, *b)
}

// show 把认出来的写成测试表里的样子。
func show(g Guess) string {
	q := func(s, what string) string {
		if g.Doubt(what) {
			return s + "?"
		}
		return s
	}
	titles := strings.Join(g.Titles, "; ")
	if g.Doubt(DoubtTitle) {
		titles += " ?"
	}
	year := ""
	if g.Year > 0 {
		year = strconv.Itoa(g.Year)
	}
	ep := numbers(g.Episode, g.EpisodeTo)
	switch {
	case g.Pack:
		ep = strings.TrimSpace("整包 " + ep)
	case g.Loose:
		ep = "散" + ep
	}
	kind := map[Kind]string{Movie: "电影", Series: "剧集", Comic: "漫画", Novel: "小说", Other: "其他"}[g.Kind]
	return strings.Join([]string{titles, q(year, DoubtYear), q(numbers(g.Season, g.SeasonTo), DoubtSeason), q(ep, DoubtEpisode), q(kind, DoubtKind), q(g.Quality, DoubtQuality)}, " | ")
}

func cats(t testing.TB, s string) (out []int) {
	for _, c := range strings.Split(s, ",") {
		if c == "" {
			continue
		}
		n, err := strconv.Atoi(c)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

func TestReleases(t *testing.T) {
	rows := table(t, "releases.txt")
	if len(rows) < 150 {
		t.Fatalf("测试表只剩 %d 条", len(rows))
	}
	bad := 0
	for _, r := range rows {
		if len(r) != 8 {
			t.Fatalf("这一行的格数不对：%q", r)
		}
		if got, want := show(parse(r[0], cats(t, r[1]), 2027)), strings.Join(r[2:], " | "); got != want {
			bad++
			t.Errorf("%s | %s\n  想要 %s\n  得到 %s", r[0], r[1], want, got)
		}
	}
	t.Logf("%d 条，错 %d", len(rows), bad)
}

func TestEpisodes(t *testing.T) {
	for _, r := range table(t, "episodes.txt") {
		if len(r) != 4 {
			t.Fatalf("这一行的格数不对：%q", r)
		}
		var titles []string
		if r[1] != "" {
			titles = []string{r[1]}
		}
		season, from, to, ok := episode(r[0], titles, 2027)
		got := [2]string{}
		if ok {
			got = [2]string{numbers(season, nil), strconv.Itoa(from)}
			if to > from {
				got[1] += "-" + strconv.Itoa(to)
			}
		}
		if got != [2]string{r[2], r[3]} {
			t.Errorf("%s（%s）：得到 %q，想要 %q", r[0], r[1], got, r[2:])
		}
	}
}
