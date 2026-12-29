package server

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"path"
	"strings"

	"github.com/tsienwan/aleph/internal/store"
)

// 同一路径在别的连接上可能是另一本书。旧标签页也不能覆盖另一台设备刚改的书名。
func comicTitleRevision(st *store.State, dir, name string) string {
	key := path.Join(dir, name)
	sum := sha256.Sum256([]byte(st.Lumibox.Connection + "\x00" + key + "\x00" + st.BookImports.ComicTitles[key]))
	return hex.EncodeToString(sum[:16])
}

// 只改 Aleph 内的书名。文件、书签和进度仍以原始路径定位，空字符串恢复自动识别。
func (a *lb) setComicTitle(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dir, Name, Revision string
		Title               *string
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Title == nil || *in.Title != "" && !validSkillText(*in.Title, 120, false) || !validName(in.Name) {
		writeErr(w, 400, "comic_title", "请填写不超过 120 字的单行书名。")
		return
	}
	st := a.o.Store.Get()
	current := func(s *store.State) bool {
		return s.Lumibox.Connection != "" && s.Lumibox.Libraries.Has("comic", in.Dir) &&
			importPath(s.Lumibox, in.Dir) && in.Revision == comicTitleRevision(s, in.Dir, in.Name)
	}
	if !current(&st) {
		importChanged(w)
		return
	}
	if _, err := a.lookupIn(r.Context(), st.Lumibox, "comic", in.Dir, in.Name); err != nil {
		a.notFoundOrFail(w, err)
		return
	}
	key, title := path.Join(in.Dir, in.Name), strings.TrimSpace(*in.Title)
	full := false
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if a.staleMedia(r.Context(), in.Dir, in.Name, "") {
		importChanged(w)
		return
	}
	err := a.o.Store.UpdateChecked(func(s *store.State) error {
		if !current(s) {
			return errDownloadStale
		}
		b := &s.BookImports
		if title == "" {
			delete(b.ComicTitles, key)
			return nil
		}
		if len(b.ComicTitles) >= 4096 && b.ComicTitles[key] == "" {
			full = true
			return nil
		}
		if b.ComicTitles == nil {
			b.ComicTitles = make(map[string]string)
		}
		b.ComicTitles[key] = title
		return nil
	})
	switch {
	case err == errDownloadStale:
		importChanged(w)
	case err != nil:
		writeErr(w, 500, "save_failed", "保存失败。")
	case full:
		writeErr(w, 409, "comic_title_limit", "自定义书名已达上限，请先将部分书名恢复为自动识别。")
	default:
		writeJSON(w, 200, map[string]string{"title": title})
	}
}
