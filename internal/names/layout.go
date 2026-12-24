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
// 漫画、小说的季是卷，集是话；只写了第几卷到第几卷的，是一整套。
type Target struct {
	Kind      Kind
	Title     string
	Author    string // 漫画、小说的作者
	Year      int
	Season    *int
	SeasonTo  *int // 多季包
	Episode   *int // 单集
	EpisodeTo *int // 双集
	Point     int  // 话数的小数：第 7.5 话是 Episode 7、Point 5
	Loose     bool // 只归到一个文件夹，文件保持原名
	Unsure    bool // 漫画、小说：写着数字，但不知道是卷是话，或者是第几卷还是一共几卷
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
	if t.Kind.Book() {
		t.Author, t.Year = g.Author, 0
		t.Season, t.SeasonTo, t.Episode, t.EpisodeTo, t.Point = g.Season, g.SeasonTo, g.Episode, g.EpisodeTo, g.Point
		t.Unsure = g.Doubt(DoubtSeason) || g.Doubt(DoubtEpisode)
		return t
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
	switch {
	case t.Kind == Other:
		return ""
	case t.Kind.Book():
		return WorkFolder(t.Title, t.Author)
	}
	return Folder(t.Title, t.Year)
}

// unit 是一本漫画、小说写着的卷和话。
func (t Target) unit() (u Unit) {
	span := func(from, to *int) (s Span) {
		if from == nil {
			return s
		}
		s = One(*from)
		if to != nil && *to > *from {
			s.To = Num(*to * 10)
		}
		return s
	}
	u.Vol, u.Ch = span(t.Season, t.SeasonTo), span(t.Episode, t.EpisodeTo)
	if u.Ch.OK && u.Ch.From == u.Ch.To && t.Point > 0 && t.Point < 10 {
		u.Ch.From += Num(t.Point)
		u.Ch.To = u.Ch.From
	}
	return u
}

// bookFile 是漫画、小说里能定下来的那一个文件名。
func (t Target) bookFile() string {
	u := t.unit()
	several := u.Vol.To > u.Vol.From || t.Kind == Comic && u.Ch.To > u.Ch.From
	switch {
	case Clean(t.Title) == "" || t.Loose:
		return ""
	case several && t.Ext == "":
		return "" // 一整套：一卷一个文件
	case u.Vol.OK || u.Ch.OK:
		return UnitName(t.Title, u)
	case t.Kind == Novel && !t.Unsure:
		return t.Folder() // 整本
	}
	return ""
}

// File 是按下“下载”前就能定下来的文件名，不带扩展名：电影，知道季的单集，单独的一卷、一话，整本的小说。别的返回空字符串。
func (t Target) File() string {
	switch {
	case t.Kind.Book():
		return t.bookFile()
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

// Name 是说起这一次下载时叫它什么：“群星渡口 (2023) S01E07”“星港漫游 (林某) Vol.03”。
// 什么都没定下来的（按“其他”存、只归到一个文件夹的）返回空字符串，照资源名显示。
func (t Target) Name() string {
	folder := t.Folder()
	switch {
	case folder == "" || t.Loose:
		return ""
	case t.Kind.Book():
		return folder + t.unit().write()
	case t.Kind != Series || t.Season == nil:
		return folder
	}
	s := fmt.Sprintf("%s S%02d", folder, *t.Season)
	switch {
	case t.SeasonTo != nil && *t.SeasonTo > *t.Season:
		return s + fmt.Sprintf("-S%02d", *t.SeasonTo)
	case t.Episode == nil:
		return s
	}
	if s += fmt.Sprintf("E%02d", *t.Episode); t.EpisodeTo != nil && *t.EpisodeTo > *t.Episode {
		s += fmt.Sprintf("-E%02d", *t.EpisodeTo)
	}
	return s
}

// 没有逐个改名的文件怎么办，由界面配上说明（Target.Rest）。
const (
	RestNone   = ""       // 名字都定了
	RestRaw    = "raw"    // 原样存进去，不另建文件夹
	RestKeep   = "keep"   // 文件都保持原来的名字
	RestUnread = "unread" // 认不出第几集（第几卷第几话）的，保持原来的名字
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
	case t.Kind.Book():
		return append(out, t.bookLines(name)...)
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

// bookLines 是漫画、小说文件夹里面的那几行：都放在最外层。
func (t Target) bookLines(name func(string) string) (out []Line) {
	if f := t.File(); f != "" {
		return []Line{{1, name(f), false}}
	}
	u := t.unit()
	if t.Loose || !u.Vol.OK && !u.Ch.OK {
		return nil
	}
	some := func(vol, ch Span) {
		first, second := Unit{vol, ch}, Unit{vol, ch}
		step := func(s *Span, by Num) {
			if s.OK {
				s.From += by
				s.To = s.From
			}
		}
		step(&first.Vol, 0)
		step(&first.Ch, 0)
		if second = first; ch.OK {
			step(&second.Ch, 10)
		} else {
			step(&second.Vol, 10)
		}
		out = append(out, Line{1, UnitName(t.Title, first) + "、" + UnitName(t.Title, second) + " …", false})
	}
	switch {
	case u.Vol.To == u.Vol.From: // 单独一卷里的几话，或者只有话
		some(u.Vol, u.Ch)
	default:
		some(u.Vol, Span{})
		if u.Ch.OK {
			some(Span{}, u.Ch) // Vol.1-5 + Ch.21-25：后面几话还没成卷
		}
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

// ReadSeasonFolder 认出季文件夹：Season 1、Season 01、S01、第一季、Specials（第 0 季）。整个名字都得是，“第二季 花絮”不算。
func ReadSeasonFolder(name string) (n int, ok bool) {
	if strings.EqualFold(name, "Specials") {
		return 0, true
	}
	l := newLine(name, 0)
	s := scanner{line: l, b: len(l.f)}
	if s.at(0) == 's' { // 片名里写 S01 要有旁证，整个文件夹名就是它时不用
		if v, e, c := s.number(1); c > 0 && e == len(l.f) {
			return v, v <= maxSeason
		}
	}
	ms := l.scan(0, len(l.f), false)
	if len(ms) != 1 || ms[0].kind != mSeason || ms[0].a != ms[0].b || ms[0].at != 0 || ms[0].end != len(l.f) {
		return 0, false
	}
	return ms[0].a, true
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
