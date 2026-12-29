package server

import (
	"context"
	"errors"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 只给登录的所有者看。文件夹、资料和做完的计划都不足以证明文件还在。
// 整季包不猜集数，单集不把别的集当成已下载。画质差异只认文件名里明写的。
type libraryStatus struct {
	Favorite     bool   `json:"favorite,omitempty"`
	Downloaded   bool   `json:"downloaded,omitempty"`
	Downloading  bool   `json:"downloading,omitempty"`
	OtherVersion bool   `json:"other_version,omitempty"`
	Quality      string `json:"quality,omitempty"`
	Season       *int   `json:"season,omitempty"`
	Episodes     []int  `json:"episodes,omitempty"`
	Pending      []int  `json:"pending,omitempty"`
}

func (s libraryStatus) Exact() bool { return s.Downloaded || s.Downloading }

type libraryEntry struct {
	lumibox.Entry
	year   int
	season *int
	author string
}

type episodeFile struct {
	title, name string
	flat        int
}

// 一次查一批。每个目录只列一次，按归一化的名字建索引；不跨请求、账号或网盘复用。
type libraryScan struct {
	a         *lb
	c         *lumibox.Client
	cfg       store.Lumibox
	demo      bool
	dirs      map[string][]lumibox.Entry
	fail      map[string]error
	index     map[string]map[string][]libraryEntry
	owners    map[string]map[string][]owner
	active    []store.Plan
	episodes  map[episodeFile]epNo
	favorites []store.Favorite
}

var errLibraryUnknown = errors.New("无法确认媒体库中的作品或下载进度")

func (a *lb) scanLibrary(ctx context.Context, c *lumibox.Client, cfg store.Lumibox) (*libraryScan, error) {
	s := &libraryScan{a: a, c: c, cfg: cfg, dirs: map[string][]lumibox.Entry{}, fail: map[string]error{},
		index: map[string]map[string][]libraryEntry{}, episodes: map[episodeFile]epNo{}, favorites: a.o.Store.Get().Favorites}
	if c == nil && a.demo() {
		s.demo, s.cfg.Libraries = true, demoLibraries
		s.active = []store.Plan{{Kind: "series", Dst: "/影视", Title: "群星渡口", Year: 2023, Season: new(1), Episode: new(7)},
			{Kind: "movie", Dst: "/影视", Title: "雾港来信", Year: 2021}}
		return s, nil
	}
	if c == nil || !a.currentConnection(c, cfg.Connection) {
		return s, errDownloadStale
	}
	if a.news == nil {
		return s, errLibraryUnknown
	}
	plans := a.plansFor(cfg.URL)
	if len(plans) == 0 {
		return s, nil
	}
	tasks, err := c.Tasks(ctx)
	if err != nil {
		return s, err
	}
	for _, task := range tasks {
		if task.Kind != "offline" || !taskAlive(task) {
			continue
		}
		if p, ok := planOf(task, plans); ok && p.Connection == cfg.Connection {
			s.active = append(s.active, p)
		}
	}
	return s, nil
}

func (s *libraryScan) list(ctx context.Context, dir string) ([]lumibox.Entry, error) {
	if v, ok := s.dirs[dir]; ok {
		return v, s.fail[dir]
	}
	if hiddenPath(s.cfg, dir) || len(s.dirs) >= 48 || dir == "" || cleanDir(dir) != dir {
		return nil, errLibraryUnknown
	}
	if s.demo {
		return demoDirs[dir], nil
	}
	if !s.a.currentConnection(s.c, s.cfg.Connection) {
		return nil, errDownloadStale
	}
	if err := s.a.acquire(ctx); err != nil {
		return nil, err
	}
	defer s.a.release()
	s.dirs[dir], s.fail[dir] = s.c.List(ctx, dir)
	s.dirs[dir] = s.a.filterEntries(s.cfg, dir, s.dirs[dir])
	return s.dirs[dir], s.fail[dir]
}

func (s *libraryScan) matches(ctx context.Context, dir string, t names.Target) ([]libraryEntry, error) {
	key := mediaOf(t.Kind) + "\x00" + dir
	if s.index[key] == nil {
		entries, err := s.list(ctx, dir)
		if err != nil {
			return nil, err
		}
		idx := make(map[string][]libraryEntry)
		for _, e := range entries {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if !validName(e.Name) || strings.HasPrefix(e.Name, ".") {
				continue
			}
			v := libraryEntry{Entry: e}
			var title string
			switch {
			case t.Kind.Book():
				base, ext := splitExt(e.Name)
				if e.IsDir {
					base = e.Name
				} else if t.Kind == names.Comic && !comicExt[ext] || t.Kind == names.Novel && !novelExt[ext] {
					continue
				}
				title, v.author = names.SplitAuthor(base)
			case e.IsDir:
				title, v.year, v.season = names.ReadFolder(e.Name)
			case playable(e):
				g := names.Parse(e.Name, nil)
				if len(g.Titles) > 0 {
					title, v.year, v.season = g.Titles[0], g.Year, g.Season
				}
			}
			if k := names.Key(title); k != "" {
				idx[k] = append(idx[k], v)
			}
		}
		s.index[key] = idx
	}
	var matches []libraryEntry
	for _, v := range s.index[key][names.Key(t.Title)] {
		if v.season != nil && (t.Season == nil || *t.Season != *v.season) ||
			t.Year != 0 && v.year != 0 && v.year != t.Year ||
			t.Kind.Book() && v.author != t.Author && !names.SameAuthor(v.author, t.Author) {
			continue
		}
		// 无年份的剧集目录仍可能有明确的作品年份。按选目录时同样的资料判断，
		// 避免旧版单集让另一版的追更误以为已入库。每次扫描只按根目录读一遍。
		if t.Kind == names.Series && t.Year != 0 && v.IsDir && v.year == 0 {
			if s.owners == nil {
				s.owners = make(map[string]map[string][]owner)
			}
			if _, ok := s.owners[dir]; !ok {
				s.owners[dir] = s.a.shelfOf(dir, nil).own
			}
			if slices.ContainsFunc(s.owners[dir][v.Name], func(o owner) bool { return o.media != "video" || o.conflicts(t, "", "") }) {
				continue
			}
		}
		// 电影的最外层目录允许只写片名。只有目录名完全一致时才进去核对文件名中的年份。
		if t.Kind == names.Movie && t.Year != v.year && !(v.IsDir && v.year == 0 && strings.EqualFold(v.Name, names.Clean(t.Title))) {
			continue
		}
		matches = append(matches, v)
	}
	return matches, nil
}

func sameNumber(a, b *int) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

func (s *libraryStatus) activePlan(t names.Target, p store.Plan) {
	if p.Year != t.Year && (t.Kind != names.Series || p.Year != 0 && t.Year != 0) {
		return
	}
	switch {
	case t.Kind == names.Series:
		if p.Season != nil && p.SeasonTo != nil && *p.Season <= *t.Season && *t.Season <= *p.SeasonTo {
			s.Downloading = t.Episode == nil
			return
		}
		if !sameNumber(p.Season, t.Season) || p.SeasonTo != nil {
			return
		}
		if p.Episode == nil {
			s.Downloading = t.Episode == nil
		} else {
			end := *p.Episode
			if p.EpisodeTo != nil {
				end = *p.EpisodeTo
			}
			s.Pending = addEpisodes(s.Pending, *p.Episode, end)
		}
	case t.Kind == names.Movie:
		s.Downloading = true
	case t.Kind.Book() && p.Author == t.Author && sameNumber(p.Season, t.Season) && sameNumber(p.SeasonTo, t.SeasonTo) &&
		sameNumber(p.Episode, t.Episode) && sameNumber(p.EpisodeTo, t.EpisodeTo) && p.Point == t.Point:
		s.Downloading = true
	}
}

func addEpisodes(list []int, from, to int) []int {
	if from < 0 || to > 9999 || to-from > 999 {
		return list
	}
	for n := from; n <= to; n++ {
		list = append(list, n)
	}
	return list
}

func (scan *libraryScan) inspect(s *libraryStatus, t names.Target, want string, files []lumibox.Entry, flat, year int) bool {
	found := false
	for _, f := range files {
		if f.IsDir || !validName(f.Name) || strings.HasPrefix(f.Name, ".") {
			continue
		}
		stem, ext := splitExt(f.Name)
		if t.Kind.Book() {
			if t.Kind == names.Comic && comicExt[ext] || t.Kind == names.Novel && novelExt[ext] {
				if file := t.File(); file != "" && strings.EqualFold(file, stem) {
					s.Downloaded, found = true, true
				}
			}
			continue
		}
		if !playable(f) {
			continue
		}
		if t.Kind == names.Series {
			key := episodeFile{title: t.Title, name: f.Name, flat: flat}
			e, known := scan.episodes[key]
			if !known {
				e, _, known = episodeIn(t.Title, flat, f.Name)
				if !known {
					e.Season = -1
				}
				scan.episodes[key] = e
			}
			if e.Season != *t.Season {
				continue
			}
			found = true
			s.Episodes = addEpisodes(s.Episodes, e.Ep, e.End)
			if t.Episode == nil || *t.Episode < e.Ep || *t.Episode > e.End {
				continue
			}
		} else {
			if !strings.EqualFold(versionRe.ReplaceAllString(stem, ""), t.File()) {
				// 目录不带年份时，只认带有完整片名和年份的标准文件名。
				if year == 0 && t.Year != 0 {
					continue
				}
				g := names.Parse(f.Name, nil)
				if g.Kind != names.Movie || !g.Matches(t.Title) || g.Year != 0 && g.Year != t.Year {
					continue
				}
			}
			s.Downloaded, found = true, true
		}
		if want != "" {
			if q := names.Parse(f.Name, nil).Quality; q != "" && !strings.EqualFold(q, want) {
				s.OtherVersion, s.Quality = true, q
			}
		}
	}
	return found
}

// 显式指定剧集目录后，已入库、正在下载和回执不明的记录都核对同一目录。
// 缺少目录记录时仍按可能是同一任务处理，不能自动重试。
func libraryFolder(t names.Target, style string) string {
	if t.Kind != names.Series || style == "" {
		return ""
	}
	return (saveAs{FolderStyle: style}).standardFolder(t)
}

func otherPlanFolder(folder string, p store.Plan) bool {
	return folder != "" && p.Folder != "" && !strings.EqualFold(p.Folder, folder)
}

func (s *libraryScan) check(ctx context.Context, dirs []string, t names.Target, quality, style string) (libraryStatus, error) {
	var result libraryStatus
	if t.Kind == names.Other || names.Key(t.Title) == "" || t.Loose || t.SeasonTo != nil && t.Kind == names.Series {
		return result, errLibraryUnknown
	}
	if t.Kind == names.Series {
		if t.Season == nil {
			t.Season = new(1)
		}
		result.Season = t.Season
	}
	var failure error
	year := t.Year
	// 剧集文件名通常不带年份。显式分版本建目录时，别把另一个目录里的同集当作已有。
	folder := libraryFolder(t, style)
	for _, dir := range dirs {
		rows, err := s.matches(ctx, dir, t)
		if err != nil {
			failure = err
			continue
		}
		for _, row := range rows {
			if folder != "" && (!row.IsDir || !strings.EqualFold(row.Name, folder)) {
				continue
			}
			entries := []lumibox.Entry{row.Entry}
			full := path.Join(dir, row.Name)
			if row.IsDir {
				entries, err = s.list(ctx, full)
				if err != nil {
					failure = err
					continue
				}
			}
			flat := 1
			if row.season != nil {
				flat = *row.season
			}
			hit := s.inspect(&result, t, quality, entries, flat, row.year)
			if t.Kind == names.Series {
				for _, e := range entries {
					if !e.IsDir || !validName(e.Name) {
						continue
					}
					if season, ok := names.ReadSeasonFolder(e.Name); ok && season == *t.Season {
						files, err := s.list(ctx, path.Join(full, e.Name))
						if err != nil {
							failure = err
							continue
						}
						hit = s.inspect(&result, t, quality, files, season, row.year) || hit
					}
				}
			}
			if hit {
				if year != 0 && row.year != 0 && row.year != year {
					return libraryStatus{}, errLibraryUnknown
				}
				year = max(year, row.year)
				for _, f := range s.favorites {
					if f.Connection != "" && f.Connection == s.cfg.Connection && f.Kind == mediaOf(t.Kind) && f.Dir == dir && f.Name == row.Name {
						result.Favorite = true
					}
				}
			}
		}
	}
	for _, p := range s.active {
		if p.Dst == "" || otherPlanFolder(folder, p) || !slices.Contains(dirs, p.Dst) || p.Kind != string(t.Kind) || !names.Same(p.Title, t.Title) {
			continue
		}
		if !s.demo && p.Created <= 0 {
			failure = errLibraryUnknown
			continue
		}
		if t.Kind == names.Series && t.Year == 0 && p.Year != 0 && sameNumber(t.Season, p.Season) {
			if year != 0 && year != p.Year {
				return libraryStatus{}, errLibraryUnknown
			}
			year = p.Year
		}
		result.activePlan(t, p)
	}
	if t.Kind == names.Series {
		slices.Sort(result.Episodes)
		slices.Sort(result.Pending)
		result.Episodes, result.Pending = slices.Compact(result.Episodes), slices.Compact(result.Pending)
		if t.Episode != nil {
			covered := func(list []int) bool {
				n, ok := slices.BinarySearch(list, *t.Episode)
				return ok && (t.EpisodeTo == nil || *t.EpisodeTo >= *t.Episode && *t.EpisodeTo-*t.Episode < len(list)-n && list[n+*t.EpisodeTo-*t.Episode] == *t.EpisodeTo)
			}
			result.Downloaded, result.Downloading = covered(result.Episodes), covered(result.Pending)
		}
	}
	if ctx.Err() != nil {
		return libraryStatus{}, ctx.Err()
	}
	return result, failure
}

// checkLibrary 订阅等后台操作只查指定目录。读不到目录、任务或连接已切换都必须停下来，不能当作没有。
func (a *lb) checkLibrary(ctx context.Context, c *lumibox.Client, connection, dst string, t names.Target, quality, style string) (libraryStatus, error) {
	cfg := a.o.Store.Lumibox()
	if c == nil || connection == "" || cfg.Connection != connection || !a.currentConnection(c, connection) {
		return libraryStatus{}, errDownloadStale
	}
	s, err := a.scanLibrary(ctx, c, cfg)
	if err != nil {
		return libraryStatus{}, err
	}
	folder := libraryFolder(t, style)
	for _, d := range a.news.Deliveries() {
		if p := d.Plan; d.Connection == connection && p != nil && !otherPlanFolder(folder, *p) && p.Dst == dst && p.Kind == string(t.Kind) && names.Same(p.Title, t.Title) {
			return libraryStatus{}, errLibraryUnknown
		}
	}
	status, err := s.check(ctx, []string{dst}, t, quality, style)
	if !a.currentConnection(c, connection) {
		return libraryStatus{}, errDownloadStale
	}
	return status, err
}

// resourceLibrary 只接收后端已经核对归属的候选。助手协议不调用，也不返回路径和文件名。
func (a *lb) resourceLibrary(ctx context.Context, items []resourceView) map[string]libraryStatus {
	return a.libraryPreview(ctx, items, nil, "")
}

func (a *lb) libraryPreview(ctx context.Context, items []resourceView, save *saveAs, dst string) map[string]libraryStatus {
	out := map[string]libraryStatus{}
	cfg := a.o.Store.Lumibox()
	var c *lumibox.Client
	if !a.demo() {
		if cfg.URL == "" || cfg.Connection == "" || save != nil && save.Scope != namingScope(cfg) {
			return out
		}
		c = lumibox.New(cfg.URL, cfg.Token)
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	scan, _ := a.scanLibrary(ctx, c, cfg) // 任务暂时读不到，仍可展示有证据的文件。
	for _, item := range items {
		if ctx.Err() != nil {
			break
		}
		g := item.Guess
		t := correctedTarget(g, a.news.Correction(correctionKey(cfg, g, scan.demo)))
		style := ""
		if save != nil {
			style = save.FolderStyle
			t = save.target(g.Ext)
		}
		dirs := scan.cfg.Libraries.Of(mediaOf(t.Kind))
		if dst != "" && !slices.Contains(dirs, dst) {
			dirs = append(slices.Clone(dirs), dst)
		}
		status, _ := scan.check(ctx, dirs, t, g.Quality, style)
		if status.Exact() || len(status.Episodes)+len(status.Pending) != 0 {
			out[item.ID] = status
		}
	}
	if scan.demo != a.demo() || c != nil && !a.currentConnection(c, cfg.Connection) {
		return map[string]libraryStatus{}
	}
	return out
}

// 搜索结果分批补齐状态，避免大目录阻塞搜索。预览按页面确认的存法重查。
func (s *resources) library(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs  []string `json:"ids"`
		ID   string   `json:"id"`
		Name string   `json:"name"`
		Save *saveAs  `json:"save"`
		Dst  string   `json:"dst"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var items []resourceView
	if in.Save != nil {
		if code, msg := in.Save.check(); code != "" {
			writeErr(w, http.StatusBadRequest, code, msg)
			return
		}
		title, cats, _, ok := s.titled(w, in.ID, in.Name)
		if !ok {
			return
		}
		items = []resourceView{{ID: "preview", Guess: s.a.read(title, cats, in.Save.Kind, cleanDir(in.Dst))}}
	} else {
		if len(in.IDs) > 200 || in.Dst != "" {
			writeErr(w, http.StatusBadRequest, "bad_request", "要核对的资源不对。")
			return
		}
		for _, id := range in.IDs {
			if f, ok := s.pickUp(id); ok {
				items = append(items, resourceResult(id, f.Item, nil))
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	status := map[string]libraryStatus{}
	if len(items) > 0 {
		status = s.a.libraryPreview(r.Context(), items, in.Save, cleanDir(in.Dst))
	}
	writeJSON(w, http.StatusOK, status)
}
