package server

import (
	"context"
	"encoding/xml"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 用户明确选过的作品只核对最终目录。返回 taken 说明找到了同名的另一版，不能共用目录。
func (a *lb) selectedWork(ctx context.Context, c *lumibox.Client, dst string, entries []lumibox.Entry, s saveAs) matchView {
	g := names.Guess{Kind: s.Kind, Titles: []string{s.Title}, Year: s.Year, Season: s.Season, Author: s.Author}
	data, ok := a.existingWork(ctx, c, dst, entries, g, s.Lang, &s)
	if data.State == matchTaken || ok && (s.ID == "" || data.Save.ID == s.ID && data.Save.Source == s.Source) {
		return data
	}
	return matchView{}
}

// 年份没有写在目录里时，提交前也要核对刚选的目录，避免手动改年后仍写进旧版目录。
func (a *lb) differentEdition(ctx context.Context, c *lumibox.Client, dst string, entries []lumibox.Entry, s saveAs, h home) bool {
	if !h.joined || s.Year == 0 || mediaOf(s.Kind) != "video" || !strings.EqualFold(h.folder, names.Clean(s.Title)) {
		return false
	}
	s.Folder = h.folder
	return a.selectedWork(ctx, c, dst, entries, s).State == matchTaken
}

// 仅复用当前网盘实际存在且唯一对应的作品，不把未落地计划、同名重制版或其他目录当成证据。
func (a *lb) existingWork(ctx context.Context, c *lumibox.Client, dst string, entries []lumibox.Entry, g names.Guess, lang string, chosen *saveAs) (matchView, bool) {
	var empty matchView
	cfg := a.o.Store.Lumibox()
	media := mediaOf(g.Kind)
	if media == "" || c == nil || !c.Matches(cfg.URL, cfg.Token) || cfg.Connection == "" || !cfg.Libraries.Has(media, dst) || g.Doubt(names.DoubtTitle) || g.Doubt(names.DoubtYear) ||
		len(g.Titles) == 0 || !resourceDirAllowed(cfg, dst) {
		return empty, false
	}
	var e lumibox.Entry
	t := g.Target()
	style := ""
	if chosen != nil {
		// 人工填写的年份是作品年份，即使是第二季也不能再当作播出年份清掉。
		t, style = chosen.target(""), chosen.FolderStyle
	}
	for _, entry := range entries {
		if !entry.IsDir || !validName(entry.Name) || chosen != nil && entry.Name != chosen.Folder {
			continue
		}
		for _, title := range g.Titles {
			x := t
			x.Title = names.Clean(title)
			base, y, season := names.ReadFolder(entry.Name)
			if x.Kind.Book() {
				if !alikeDir(x, entry.Name) {
					continue
				}
			} else if !names.Same(base, x.Title) || x.Year != 0 && y != 0 && x.Year != y ||
				season != nil && (x.Kind != names.Series || x.Season == nil || *season != *x.Season) {
				continue
			}
			if e.Name != "" {
				return empty, false
			}
			e, t = entry, x
			break
		}
	}
	if e.Name == "" {
		return empty, false
	}
	var info store.Info
	if a.o.Infos != nil {
		it, ok := a.o.Infos.Get(media, dst, e.Name)
		if ok && it.Gone == 0 && it.Connection == cfg.Connection && it.Overview != "" && it.CoverFile() != "" && a.o.Infos.HasImage(it.CoverFile()) {
			if it.Source == "tmdb" && (t.Kind == names.Series) != strings.HasPrefix(it.SourceID, "tv:") {
				return empty, false
			}
			info = it
		}
	}
	disk := info.Name == ""
	if disk {
		if media != "video" {
			return empty, false
		}
		lookup := t
		if chosen != nil {
			lookup.Year = 0 // 下面统一比较资料年份，区分“没有资料”和“已有其他版本”
		}
		doc, ok := a.savedVideo(ctx, c, path.Join(dst, e.Name), lookup)
		if !ok {
			return empty, false
		}
		info.Overview, info.Title, info.Year, info.Updated = doc.Plot, doc.Title, doc.Year, e.Mtime
	}
	if !t.Kind.Book() {
		year, _ := strconv.Atoi(info.Year)
		if t.Year != 0 && year != 0 && t.Year != year {
			if chosen != nil && year >= 1900 && year <= 2099 && strings.EqualFold(e.Name, names.Clean(t.Title)) {
				return matchView{State: matchTaken}, false
			}
			return empty, false
		}
		// 电影目录可以只写片名。须有资料年份作证，不能把无年份的电影归到任一重拍版。
		_, folderYear, _ := names.ReadFolder(e.Name)
		if folderYear != 0 && year != 0 && folderYear != year {
			return empty, false
		}
		if chosen == nil && year >= 1900 && year <= 2099 {
			if t.Year == 0 && (t.Season == nil || *t.Season <= 1) {
				t.Year = year
			}
			if t.Kind == names.Movie && folderYear == 0 && names.Same(t.Title, e.Name) {
				style = "title"
			}
		}
	}
	sv := saveOf(t, info.Source, info.SourceID, lang)
	sv.FolderStyle = style
	h := sv.home(t, a.shelfOf(dst, entries))
	if !h.joined || h.folder != e.Name || !a.currentConnection(c, cfg.Connection) {
		return empty, false
	}
	v := viewOf(matchOK, t, info.Source, info.SourceID, lang, h)
	v.Save.FolderStyle = style
	if code, _ := v.Save.check(); code != "" {
		return empty, false
	}
	q := url.Values{"kind": {media}, "dir": {dst}, "name": {e.Name}, "v": {strconv.FormatInt(info.Updated, 10)}, "scope": {namingScope(cfg)}}
	if disk {
		q.Set("beside", "1")
	}
	v.Poster = "/api/v1/cover?" + q.Encode()
	v.Overview = clipText(info.Overview, 300)
	v.Existing = true
	return v, true
}

// 只读同目录海报和本地 NFO 的文字，不解析其中的链接、图片地址或第三方编号。
func (a *lb) savedVideo(ctx context.Context, c *lumibox.Client, dir string, t names.Target) (nfoDoc, bool) {
	var d nfoDoc
	root := "movie"
	if t.Kind == names.Series {
		root = "tvshow"
	} else if t.Kind != names.Movie {
		return d, false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	entries, err := a.list(ctx, c, dir)
	if err != nil {
		return d, false
	}
	var images []string
	var file, seasonFile string
	const limit = 512 << 10
	for _, e := range entries {
		if e.IsDir {
			continue
		}
		if strings.EqualFold(e.Name, root+".nfo") && e.Size <= limit {
			file = e.Name
		} else if root == "tvshow" && strings.EqualFold(e.Name, "season.nfo") && e.Size <= limit {
			seasonFile = e.Name
		}
		if _, ext := splitExt(e.Name); imageExt[ext] {
			images = append(images, e.Name)
		}
	}
	// 单独入库的一季可以复用季简介。多季共用的目录只认整剧资料。
	if file == "" && seasonFile != "" && t.Season != nil {
		if _, _, season := names.ReadFolder(path.Base(dir)); season != nil && *season == *t.Season {
			root, file = "season", seasonFile
		}
	}
	if file == "" || namedImage(images) == "" {
		return d, false
	}
	res, err := c.Download(ctx, path.Join(dir, file), "", "")
	if err != nil {
		return d, false
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(b) > limit || xml.Unmarshal(b, &d) != nil || d.XMLName.Local != root ||
		strings.TrimSpace(d.Plot) == "" || !names.Same(d.Title, t.Title) && !names.Same(d.Original, t.Title) {
		return d, false
	}
	year, _ := strconv.Atoi(d.Year)
	return d, t.Year == 0 || year == 0 || t.Year == year
}
