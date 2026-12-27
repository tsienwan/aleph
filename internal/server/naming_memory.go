package server

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 只在登录的网页使用。键里不含令牌、资源链接或目标路径，换连接、换账号都要重新确认。
func namingScope(cfg store.Lumibox) string {
	if cfg.URL == "" || cfg.Connection == "" {
		return ""
	}
	return hashAgentKey(strings.Join([]string{"naming", cfg.Connection, cfg.URL, cfg.User}, "\x00"))
}

func correctionKey(cfg store.Lumibox, g names.Guess, demo bool) string {
	scope := namingScope(cfg)
	if demo {
		scope = "demo"
	}
	if scope == "" || g.Kind == names.Other || len(g.Titles) == 0 || names.Key(g.Titles[0]) == "" {
		return ""
	}
	parts := []string{scope, string(g.Kind), names.Key(g.Titles[0]), strconv.Itoa(g.Year), names.Key(g.Author)}
	if g.Kind == names.Series {
		for _, n := range []*int{g.Season, g.SeasonTo} {
			v := ""
			if n != nil {
				v = strconv.Itoa(*n)
			}
			parts = append(parts, v)
		}
	}
	return hashAgentKey(strings.Join(parts, "\x00"))
}

func correctionStamp(key string, c store.Correction) string {
	return hashAgentKey(key + "/" + c.Revision)
}

func correctedTarget(g names.Guess, c store.Correction) names.Target {
	t := g.Target()
	if c.Title != "" {
		t.Title, t.Year, t.Author = c.Title, c.Year, c.Author
	}
	return t
}

// correct 明确点“记住”才写，撤销也须出示同一份预览。目录格式不影响作品年份或下一次解析的集数和版本。
func (s *resources) correct(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Dst    string `json:"dst"`
		Save   saveAs `json:"save"`
		Stamp  string `json:"stamp"`
		Forget bool   `json:"forget"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	title, cats, _, ok := s.titled(w, in.ID, in.Name)
	if !ok {
		return
	}
	if code, msg := in.Save.check(); code != "" {
		writeErr(w, http.StatusBadRequest, code, msg)
		return
	}
	a := s.a
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	cfg := a.o.Store.Lumibox()
	dst := cleanDir(in.Dst)
	g := a.read(title, cats, "", dst)
	key := correctionKey(cfg, g, a.demo())
	old := a.news.Correction(key)
	if a.news == nil || key == "" || dst == "" || g.Kind != in.Save.Kind || in.Stamp != correctionStamp(key, old) || in.Save.Scope != namingScope(cfg) {
		writeErr(w, http.StatusConflict, "correction_changed", "连接或记住的作品名已经变了，重新打开预览。")
		return
	}
	var next store.Correction
	if !in.Forget {
		t := in.Save.target("")
		next = store.Correction{Title: t.Title, Year: t.Year, FolderStyle: in.Save.FolderStyle, Author: t.Author, Source: in.Save.Source, ID: in.Save.ID}
	}
	changed, err := a.news.Correct(key, old.Revision, next)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存作品名失败。")
		return
	}
	if !changed {
		writeErr(w, http.StatusConflict, "correction_changed", "连接或记住的作品名已经变了，重新打开预览。")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"stamp": correctionStamp(key, a.news.Correction(key))})
}
