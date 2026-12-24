package names

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

func thisYear() int { return time.Now().Year() }

// Target 是定下来的存法：识别的结果，或者在弹窗里改过的。季和集是 nil 说明按文件自己的名字来。
type Target struct {
	Kind      Kind
	Title     string
	Year      int
	Season    *int
	SeasonTo  *int // 多季包
	Episode   *int // 单集
	EpisodeTo *int // 双集
	Loose     bool // 只归到一个文件夹，文件保持原名
	Ext       string
}

// Target 是照识别的结果存的样子。
//
// 没写季的按第 1 季；第二季及以后，资源名里的年份多半是那一季的，不写进文件夹名。
// 季说不准时不填，由文件自己的名字定；一个字都认不出时按“其他”。
func (g Guess) Target() Target {
	t := Target{Kind: g.Kind, Year: g.Year, Ext: g.Ext}
	if len(g.Titles) > 0 {
		t.Title = g.Titles[0]
	}
	if t.Kind != Other && Clean(t.Title) == "" {
		t.Kind = Other
	}
	if t.Kind != Series {
		return t
	}
	if g.Season != nil && *g.Season > 1 {
		t.Year = 0
	}
	if g.Loose {
		t.Loose = true
		return t
	}
	t.Season, t.SeasonTo = g.Season, g.SeasonTo
	if g.Season == nil && !g.Doubt(DoubtSeason) {
		t.Season = new(1)
	}
	if !g.Pack {
		t.Episode, t.EpisodeTo = g.Episode, g.EpisodeTo
	}
	return t
}

// Folder 是一部作品的标准文件夹名：“片名 (年份)”，没有年份就只有片名。片名清理完是空的时返回空字符串。
func Folder(title string, year int) string {
	t := Clean(title)
	if t == "" || year <= 0 {
		return t
	}
	return t + " (" + strconv.Itoa(year) + ")"
}

// SeasonFolder 是季文件夹的名字。
func SeasonFolder(n int) string { return fmt.Sprintf("Season %02d", n) }

// EpisodeName 是一集的文件名，不带扩展名。to 不大于 from 时是单集。
func EpisodeName(title string, season, from, to int) string {
	s := fmt.Sprintf("%s S%02dE%02d", Clean(title), season, from)
	if to > from {
		s += fmt.Sprintf("-E%02d", to)
	}
	return s
}

// Folder 是要建的文件夹。“其他”不建文件夹，返回空字符串。
func (t Target) Folder() string {
	if t.Kind == Other {
		return ""
	}
	return Folder(t.Title, t.Year)
}

// File 是按下“下载”前就能定下来的文件名，不带扩展名：电影，或者知道季的单集。别的返回空字符串。
func (t Target) File() string {
	switch {
	case t.Kind == Movie:
		return Folder(t.Title, t.Year)
	case t.Kind == Series && !t.Loose && t.Season != nil && t.SeasonTo == nil && t.Episode != nil && Clean(t.Title) != "":
		to := *t.Episode
		if t.EpisodeTo != nil {
			to = *t.EpisodeTo
		}
		return EpisodeName(t.Title, *t.Season, *t.Episode, to)
	}
	return ""
}

// 没有逐个改名的文件怎么办，由界面配上说明（Target.Rest）。
const (
	RestNone   = ""       // 名字都定了
	RestRaw    = "raw"    // 原样存进去，不另建文件夹
	RestKeep   = "keep"   // 文件都保持原来的名字
	RestUnread = "unread" // 认不出第几集的，保持原来的名字
)

// Rest 说明那几行没有写到的文件会怎样。
func (t Target) Rest() string {
	switch {
	case t.Kind == Other || t.Folder() == "":
		return RestRaw
	case t.Loose:
		return RestKeep
	case t.File() == "":
		return RestUnread
	}
	return RestNone
}

// Line 是“会存成”里的一行。Depth 是缩进几层。
type Line struct {
	Depth int    `json:"depth"`
	Text  string `json:"text"`
	Dir   bool   `json:"dir,omitempty"`
}

// Lines 是要显示的“会存成”那几行。folder 是实际要用的文件夹（放进已有的文件夹时和标准名不同），空着就用标准名。
// “其他”没有可写的，返回空；没写到的文件怎样由 Rest 说明。
func (t Target) Lines(folder string) []Line {
	out := []Line{}
	if t.Kind == Other || t.Folder() == "" {
		return out
	}
	if folder == "" {
		folder = t.Folder()
	}
	out = append(out, Line{0, folder, true})
	name := func(s string) string {
		if t.Ext != "" {
			return s + "." + t.Ext
		}
		return s
	}
	switch {
	case t.Kind == Movie:
		return append(out, Line{1, name(t.File()), false})
	case t.Loose || t.Season == nil:
		return out
	case t.File() != "":
		return append(out, Line{1, SeasonFolder(*t.Season), true}, Line{2, name(t.File()), false})
	}
	season := func(n int) {
		out = append(out, Line{1, SeasonFolder(n), true}, Line{2, EpisodeName(t.Title, n, 1, 1) + fmt.Sprintf("、S%02dE02 …", n), false})
	}
	season(*t.Season)
	if t.SeasonTo != nil && *t.SeasonTo > *t.Season {
		if *t.SeasonTo > *t.Season+1 {
			out = append(out, Line{1, "…", false})
		}
		season(*t.SeasonTo)
	}
	return out
}

// SplitSeason 把条目名里的季分出来：“纸鸢物语 第二季”是 纸鸢物语 和 2。没写季时原样返回，season 是 nil。
// 资料库里一季一个条目，条目名里的“第2期”指的是季。
func SplitSeason(title string) (base string, season *int) {
	l := newLine(title, thisYear()+1)
	for _, m := range l.scan(0, len(l.f), false) {
		if (m.kind == mSeason || m.kind == mIssue) && m.a == m.b && !m.off {
			if b := trimTitle(strings.TrimSpace(string(l.o[:m.at])) + " " + strings.TrimSpace(string(l.o[m.end:]))); Key(b) != "" {
				return b, new(m.a)
			}
		}
	}
	return title, nil
}

// ReadFolder 读一个已有的文件夹名：“群星渡口 (2023)”“群星渡口 第二季”“群星渡口 全集”。
// 标准名的片名原样取出，不再当资源名去认。
func ReadFolder(name string) (title string, year int, season *int) {
	if n := len(name) - len(" (2023)"); n > 0 && name[n:n+2] == " (" && name[len(name)-1] == ')' {
		if y, err := strconv.Atoi(name[n+2 : len(name)-1]); err == nil && y >= 1000 {
			base, s := SplitSeason(name[:n])
			return base, y, s
		}
	}
	g := Parse(name, nil)
	if len(g.Titles) == 0 {
		return name, 0, nil
	}
	if g.SeasonTo != nil {
		g.Season = nil
	}
	return g.Titles[0], g.Year, g.Season
}

// Matches 报告资源名里的某个名字和资料的某个名字是不是同一个。
func (g Guess) Matches(titles ...string) bool {
	return slices.ContainsFunc(g.Titles, func(a string) bool {
		return slices.ContainsFunc(titles, func(b string) bool { return Same(a, b) })
	})
}
