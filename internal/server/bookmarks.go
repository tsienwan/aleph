package server

import (
	"cmp"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 书签：漫画和小说里可以记下好几个位置，和进度一样存在 Aleph 这边，换台设备也在。
// 和进度接口一样只认“库目录下的一个名字”，不去 Lumibox 核对这一项还在不在（读的时候才会去取）。

const (
	maxBookmarks     = 1000 // 一共最多多少个
	maxBookmarksItem = 200  // 一部作品里最多多少个
	maxBookmarkNote  = 80   // 书签旁边的摘录最多多少字
)

type bookmarkIn struct {
	Kind  string  `json:"kind"`
	Dir   string  `json:"dir"`
	Name  string  `json:"name"`
	Part  string  `json:"part"`
	Pos   float64 `json:"pos"`
	Total float64 `json:"total"`
	Note  string  `json:"note"`
}

// bookmarksOf 返回一部作品的书签，按章节（自然顺序）和位置排好。
func bookmarksOf(st store.State, kind, dir, name string) []store.Bookmark {
	out := []store.Bookmark{}
	for _, b := range st.Bookmarks {
		if b.Kind == kind && b.Dir == dir && b.Name == name {
			out = append(out, b)
		}
	}
	slices.SortStableFunc(out, func(x, y store.Bookmark) int {
		if x.Part != y.Part {
			if naturalLess(x.Part, y.Part) {
				return -1
			}
			return 1
		}
		return cmp.Compare(x.Pos, y.Pos)
	})
	return out
}

// bookmarkTarget 核对作品：类型是漫画或小说、目录是选定的库目录、名字不带路径。
func (a *lb) bookmarkTarget(kind, dir, name string) (string, bool) {
	if kind != "comic" && kind != "novel" {
		return "", false
	}
	d := libDir(a.o.Store.Lumibox().Libraries, kind, dir)
	return d, d != "" && validName(name) && len(name) <= 512
}

func (a *lb) bookmarks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	dir, ok := a.bookmarkTarget(q.Get("kind"), q.Get("dir"), q.Get("name"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_request", "书签的内容不对。")
		return
	}
	st := a.o.Store.Get()
	list := bookmarksOf(st, q.Get("kind"), dir, q.Get("name"))
	if len(list) > 0 && !a.summaryVisible(r.Context(), st.Lumibox)(dir, q.Get("name")) {
		list = list[:0]
	}
	list = slices.DeleteFunc(list, func(b store.Bookmark) bool {
		return !a.visibleMedia(r.Context(), st.Lumibox, store.MediaPart(dir, b.Name, b.Part))
	})
	writeJSON(w, http.StatusOK, map[string]any{"bookmarks": list})
}

func (a *lb) addBookmark(w http.ResponseWriter, r *http.Request) {
	var in bookmarkIn
	if !readJSON(w, r, &in) {
		return
	}
	bad := func(f float64) bool { return math.IsNaN(f) || math.IsInf(f, 0) || f < 0 }
	dir, ok := a.bookmarkTarget(in.Kind, in.Dir, in.Name)
	if !ok || (in.Part != "" && !validName(in.Part)) || len(in.Part) > 512 || bad(in.Pos) || bad(in.Total) {
		writeErr(w, http.StatusBadRequest, "bad_request", "书签的内容不对。")
		return
	}
	note := strings.Join(strings.Fields(in.Note), " ")
	if r := []rune(note); len(r) > maxBookmarkNote {
		note = string(r[:maxBookmarkNote]) + "…"
	}
	b := store.Bookmark{ID: store.NewID(), Kind: in.Kind, Dir: dir, Name: in.Name, Part: in.Part, Pos: in.Pos, Total: in.Total, Note: note, Added: time.Now().Unix()}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if a.staleMedia(r.Context(), dir, in.Name, in.Part) {
		writeErr(w, http.StatusNotFound, "not_found", "这项内容已删除。")
		return
	}
	full := false
	err := a.o.Store.Update(func(s *store.State) {
		mine := bookmarksOf(*s, b.Kind, b.Dir, b.Name)
		// 同一处已经有书签了就不再加一个。
		if slices.ContainsFunc(mine, func(x store.Bookmark) bool { return x.Part == b.Part && math.Abs(x.Pos-b.Pos) < 0.005 }) {
			return
		}
		if len(mine) >= maxBookmarksItem {
			full = true
			return
		}
		s.Bookmarks = append([]store.Bookmark{b}, s.Bookmarks...)
		if len(s.Bookmarks) > maxBookmarks {
			s.Bookmarks = s.Bookmarks[:maxBookmarks] // 丢掉最早加的
		}
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	if full {
		writeErr(w, http.StatusConflict, "too_many_bookmarks", "这部作品的书签太多了，先删掉一些。")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bookmarks": bookmarksOf(a.o.Store.Get(), b.Kind, b.Dir, b.Name)})
}

func (a *lb) deleteBookmark(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var gone *store.Bookmark
	err := a.o.Store.Update(func(s *store.State) {
		s.Bookmarks = slices.DeleteFunc(s.Bookmarks, func(b store.Bookmark) bool {
			if b.ID == id {
				gone = &b
				return true
			}
			return false
		})
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	if gone == nil {
		writeErr(w, http.StatusNotFound, "no_bookmark", "没有这个书签，可能已经删掉了。")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bookmarks": bookmarksOf(a.o.Store.Get(), gone.Kind, gone.Dir, gone.Name)})
}
