package server

import (
	"context"
	"net/http"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
)

// 仅给登录后的所有者看。审批中的改动跟着审批编号留在内存，不改助手授权、订阅或命名记忆。
type reviewNaming struct {
	Search    *reviewSearch `json:"search,omitempty"`
	Save      saveAs        `json:"save"`
	Poster    string        `json:"poster,omitempty"`
	Overview  string        `json:"overview,omitempty"`
	Existing  bool          `json:"existing,omitempty"`
	File      string        `json:"file,omitempty"` // 能确定单个文件名时，和普通下载的“会存成”一致
	SeasonDir string        `json:"season_dir,omitempty"`
	Pack      bool          `json:"pack,omitempty"`
	Taken     bool          `json:"taken,omitempty"` // 订阅目标属于其他作品，改选后方能确认
	Edited    bool          `json:"edited,omitempty"`
	Child     string        `json:"child,omitempty"` // 明确指定的子目录，空时由作品资料定
}

// 从普通审批卡新建订阅时，只带原资源的搜索条件。后续修改的资料年份和片名专用于保存。
type reviewSearch struct {
	Scope  string `json:"scope,omitempty"`
	Title  string `json:"title"`
	Year   int    `json:"year,omitempty"`
	Season *int   `json:"season,omitempty"`
}

func (n *reviewNaming) withSearch(f found, scope string) *reviewNaming {
	if n == nil {
		return nil
	}
	next := *n
	next.Search = nil
	if f.follow != nil || mediaOf(n.Save.Kind) != "video" {
		return &next
	}
	g := names.Parse(f.Title, f.Cats)
	if g.Kind != n.Save.Kind || len(g.Titles) == 0 {
		return &next
	}
	title := g.Titles[0]
	if names.Key(title) != "" && utf8.RuneCountInString(title) <= 100 && !unsafeFolder.MatchString(title) && strings.IndexFunc(title, unicode.IsControl) < 0 {
		next.Search = &reviewSearch{Title: title, Year: g.Year, Season: g.Season, Scope: scope}
	}
	return &next
}

type reviewEdit struct {
	Save  *saveAs    `json:"save"`
	Pick  *workPick  `json:"pick"`
	Kind  names.Kind `json:"kind"`
	Lang  string     `json:"lang"`
	Child *string    `json:"child"`
	Reset bool       `json:"reset"`
}

// 任务名可带年份或整季范围。能确定单个文件名时，额外给出真正的文件名与季目录。
func (n *reviewNaming) layout(t names.Target, g names.Guess) {
	n.File, n.SeasonDir, n.Pack = t.File(), "", g.Pack
	if n.File != "" && t.Ext != "" {
		n.File += "." + t.Ext
	}
	if t.Kind == names.Series && !t.Loose && t.Season != nil && t.SeasonTo == nil {
		n.SeasonDir = names.SeasonFolder(*t.Season)
	}
}

func (e reviewEdit) valid() bool {
	count := 0
	for _, on := range []bool{e.Reset, e.Child != nil, e.Save != nil, e.Pick != nil} {
		if on {
			count++
		}
	}
	return count == 1 && (e.Lang == "" || langRe.MatchString(e.Lang)) &&
		(e.Kind == "" || e.Pick != nil && (e.Kind == names.Other || mediaOf(e.Kind) != ""))
}

func (s *agentRes) reviewDeal(w http.ResponseWriter, ctx context.Context, cl *lumibox.Client, p approval, dst string, entries []lumibox.Entry, edit *reviewEdit) (deal, *reviewNaming, bool) {
	a, f := s.rs.a, p.candidate
	bad := func(code, msg string) (deal, *reviewNaming, bool) {
		writeErr(w, 400, code, msg)
		return deal{}, nil, false
	}
	if edit != nil && (!edit.valid() || p.Naming == nil) {
		return bad("bad_request", "这项请求不能这样修改。")
	}
	if edit == nil && (p.Naming == nil || !p.Naming.Edited) || edit != nil && edit.Reset {
		d, naming, unavailable := s.dealFor(ctx, cl, f, dst, entries)
		if unavailable && p.deal.plan != nil && d.plan == nil {
			writeErr(w, 502, "agent_fetch", errAgentFetch.Error())
			return deal{}, nil, false
		}
		return d, naming, true
	}
	ctx, cancel := context.WithTimeout(ctx, matchTimeout)
	defer cancel()
	info, err := cl.Token(ctx)
	if err != nil {
		fail(w, err)
		return deal{}, nil, false
	}
	if info.OfflinePlace < 1 {
		writeErr(w, 409, "lumibox_old", "这个 Lumibox 还不能整理名字。")
		return deal{}, nil, false
	}
	// 先复制再改。两个页面同时打开时，只有拿着当前审批编号的那次能写回。
	next := *p.Naming
	next.Edited, next.Taken = true, false
	switch {
	case edit == nil: // 只换授权根目录，保留所有者选过的作品和子目录
	case edit.Child != nil:
		next.Child = *edit.Child
		if v := next.Child; v != "" && (!validName(v) || names.Clean(v) != v || linkish.MatchString(v)) {
			return bad("bad_name", "请填写一个有效的子目录名。")
		}
	case edit.Save != nil:
		sv := *edit.Save
		// 自己写只能保留当前资料。改选作品必须走下面的资料库查询，不接受自报的封面、编号和文件夹。
		if sv.Scope != "" || sv.Folder != "" || (sv.Source != "" || sv.ID != "") && (sv.Kind != next.Save.Kind || sv.Source != next.Save.Source || sv.ID != next.Save.ID || mediaOf(sv.Kind) == "video" && sv.Year != next.Save.Year) {
			return bad("bad_request", "请重新选择作品。")
		}
		for _, v := range []string{sv.Title, sv.Author} {
			if v != "" && (!validName(v) || linkish.MatchString(v) || names.Clean(v) == "") {
				return bad("bad_name", "请填写有效的名字。")
			}
		}
		sameWork := next.Save.Kind == sv.Kind && next.Save.Title == names.Clean(sv.Title) && next.Save.Year == sv.Year
		if !sameWork || next.Save.FolderStyle != sv.FolderStyle {
			next.Child = ""
		}
		if sv.Source == "" {
			// 改季集或目录格式可沿用同一作品的本地资料；换片名或年份不能沿用旧版封面。
			if !next.Existing || next.Save.Source != "" || !sameWork {
				next.Poster, next.Overview, next.Existing = "", "", false
			}
			sv.Lang = edit.Lang
		} else {
			sv.Lang = next.Save.Lang
		}
		next.Save = sv
	case edit.Pick != nil:
		how := matchReq{Kind: edit.Kind, Pick: edit.Pick, Lang: edit.Lang}
		if how.Kind == "" {
			how.Kind = next.Save.Kind
		}
		view, code, msg := a.compose(ctx, how, f.Title, f.Cats, dst, a.shelfOf(dst, entries))
		if code != "" {
			return bad(code, msg)
		}
		if old := next.Save; next.Save.Kind == view.Save.Kind && p.Naming.Edited && (old.Kind.Book() || old.Kind == names.Series) {
			view.Save.Season, view.Save.SeasonTo, view.Save.Episode, view.Save.EpisodeTo, view.Save.Point = old.Season, old.SeasonTo, old.Episode, old.EpisodeTo, old.Point
			view.Save.Loose, view.Save.Unsure = old.Loose, old.Unsure
		}
		if next.Save.Kind != view.Save.Kind || next.Save.Title != view.Save.Title || next.Save.Year != view.Save.Year {
			next.Child = ""
		} else {
			view.Save.FolderStyle = next.Save.FolderStyle
		}
		next.Save, next.Poster, next.Overview, next.Existing = view.Save, view.Poster, view.Overview, false
	}
	if code, msg := next.Save.check(); code != "" {
		return bad(code, msg)
	}
	d, ok := a.editedDeal(ctx, cl, f, dst, entries, &next)
	if !ok {
		return bad("title_taken", "这个文件夹已有其他作品，请换个名字。")
	}
	if next.Existing && d.folder() != p.Folder {
		// 另存到新目录时不能继续展示只属于原文件夹的本地海报或简介。
		next.Existing = false
		if next.Save.Source == "" {
			next.Poster, next.Overview = "", ""
		}
	}
	return d, &next, true
}

// 改选和最终审批同走这里。只有授权根目录直接下属的一层作品目录可以改名。
// 已有目录只允许按普通下载的规则归入同一部作品，不能借手填名字把文件放进无关目录。
func (a *lb) editedDeal(ctx context.Context, cl *lumibox.Client, f found, dst string, entries []lumibox.Entry, n *reviewNaming) (deal, bool) {
	sv := n.Save
	g := a.read(f.Title, f.Cats, sv.Kind, dst)
	t := sv.target(g.Ext)
	sh := a.shelfOf(dst, entries)
	h := sv.home(t, sh)
	folder := h.folder
	if n.Child != "" && n.Child != folder {
		folder = n.Child
		if slices.ContainsFunc(sh.dirs, func(d string) bool { return strings.EqualFold(d, folder) }) {
			return deal{}, false
		}
	} else if h.taken || a.differentEdition(ctx, cl, dst, entries, sv, h) {
		return deal{}, false
	}
	if folder != "" && (!validName(folder) || path.Dir(path.Join(dst, folder)) != dst ||
		slices.ContainsFunc(entries, func(e lumibox.Entry) bool { return !e.IsDir && strings.EqualFold(e.Name, folder) })) {
		return deal{}, false
	}
	n.Save = saveOf(t, sv.Source, sv.ID, sv.Lang)
	n.Save.Folder, n.Save.FolderStyle = folder, sv.FolderStyle
	n.layout(t, g)
	d := dealOf(t, n.Save, dst, g)
	d.plan.Folder = folder
	return d, true
}
