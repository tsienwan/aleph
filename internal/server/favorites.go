package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

const maxFavorites = 1000 // 最多收藏多少项

// setFavorite 收藏或取消收藏一项。只认库目录里的名字，和播放接口一样读不到库以外的东西。
func (a *lb) setFavorite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind string `json:"kind"`
		Dir  string `json:"dir"`
		Name string `json:"name"`
		On   bool   `json:"on"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	cfg := a.o.Store.Lumibox()
	dir := libDir(cfg.Libraries, in.Kind, in.Dir)
	if dir == "" || !validName(in.Name) || len(in.Name) > 512 {
		writeErr(w, http.StatusBadRequest, "bad_request", "没有这一项。")
		return
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if in.On && a.staleMedia(r.Context(), dir, in.Name, "") {
		writeErr(w, http.StatusNotFound, "not_found", "这项内容已删除。")
		return
	}
	full := false
	err := a.o.Store.UpdateChecked(func(s *store.State) error {
		if s.Lumibox.Connection != cfg.Connection || !s.Lumibox.Libraries.Has(in.Kind, dir) {
			return errDownloadStale
		}
		next := []store.Favorite{}
		if in.On {
			next = append(next, store.Favorite{Connection: s.Lumibox.Connection, Kind: in.Kind, Dir: dir, Name: in.Name, Added: time.Now().Unix()})
		}
		count := len(next)
		for _, f := range s.Favorites {
			if f.Visible(cfg.Connection) {
				if f.Kind == in.Kind && f.Dir == dir && f.Name == in.Name {
					continue
				}
				count++
			}
			next = append(next, f)
		}
		if count > maxFavorites {
			full = true
			return nil
		}
		s.Favorites = next
		return nil
	})
	if err == errDownloadStale {
		handFail(w, err)
		return
	}
	if full {
		writeErr(w, http.StatusConflict, "too_many_favorites", "收藏最多 1000 项，先取消一些再收藏。")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"favorite": in.On})
}

// isFavorite 判断一项有没有收藏。
func isFavorite(st store.State, kind, dir, name string) bool {
	for _, f := range st.Favorites {
		if f.Visible(st.Lumibox.Connection) && f.Kind == kind && f.Dir == dir && f.Name == name {
			return true
		}
	}
	return false
}

// favorites 按收藏的先后（新的在前）返回最多 n 项收藏，只列还在库目录里的。
func (a *lb) favorites(n int) []Item { return a.favoritesFor(context.Background(), n) }
func (a *lb) favoritesFor(ctx context.Context, n int) []Item {
	st := a.o.Store.Get()
	out := []Item{}
	visible := a.summaryVisible(ctx, st.Lumibox)
	for _, f := range st.Favorites {
		if len(out) == n {
			break
		}
		if !f.Visible(st.Lumibox.Connection) || !st.Lumibox.Libraries.Has(f.Kind, f.Dir) || !visible(f.Dir, f.Name) {
			continue
		}
		title := f.Name
		if stem, ext := splitExt(f.Name); videoExt[ext] || comicExt[ext] || novelExt[ext] {
			title = stem
		}
		it := Item{ID: f.Name, Dir: f.Dir, Kind: f.Kind, Title: title, Favorite: true,
			Cover: "/api/v1/cover?" + url.Values{"kind": {f.Kind}, "dir": {f.Dir}, "name": {f.Name}, "v": {"0"}}.Encode()}
		a.decorate(&it)
		out = append(out, it)
	}
	return out
}

// decorate 给一项加上收藏标记，以及联网查来的标题和封面（有的话优先用）。
func (a *lb) decorate(it *Item) {
	if it.Kind == "comic" {
		if name := a.o.Store.ComicTitle(it.Dir, it.ID); name != "" {
			it.Title, it.CustomTitle = name, true
		}
	}
	if it.Kind == "video" {
		cfg := a.o.Store.Lumibox()
		if cfg.Connection != "" && cfg.Libraries.Has(it.Kind, it.Dir) {
			_, it.Multiple = a.cache.get(videoSetKey(cfg.Connection, it.Dir, it.ID))
		}
	}
	if a.o.Infos == nil {
		return
	}
	info, ok := a.o.Infos.Get(it.Kind, it.Dir, it.ID)
	// 旧版无归属的资料保持原有显示。已绑定连接的片名和海报不能给另一台网盘的同名文件。
	if !ok || info.Connection != "" && info.Connection != a.o.Store.Lumibox().Connection {
		return
	}
	if it.Multiple && strings.HasPrefix(info.SourceID, "movie:") {
		it.Multiple = false // 已匹配为单部电影，附带预告和花絮也不画成合集。
	}
	if info.Title != "" && !it.CustomTitle {
		it.Title = info.Title
	}
	if it.Kind == "comic" || it.Kind == "novel" {
		it.BookAuthor = info.Author
	}
	if info.CoverFile() != "" {
		it.Cover = "/api/v1/cover?" + url.Values{"kind": {it.Kind}, "dir": {it.Dir}, "name": {it.ID}, "v": {"m" + strconv.FormatInt(info.Updated, 10)}}.Encode()
	}
}
