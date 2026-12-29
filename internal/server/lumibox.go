package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/memory"
	"github.com/tsienwan/aleph/internal/store"
)

const (
	listTTL    = 30 * time.Second // 目录列表缓存多久
	coverTTL   = 10 * time.Minute // “封面是哪张图”缓存多久
	cacheLimit = 2000             // 缓存的条数上限，超过就清空
	maxCover   = 12 << 20         // 一张封面最多转发多少字节
	upstreamN  = 6                // 同时发给 Lumibox 的请求数
	previewN   = upstreamN - 2    // 一屏预览同时加载时，给列目录和搜索留两个名额
)

var (
	videoExt   = set("mp4", "mkv", "webm", "mov", "m4v", "avi", "ts", "flv", "wmv")
	comicExt   = set("cbz", "zip", "cbr", "rar", "cb7", "7z", "pdf", "azw3", "mobi")
	novelExt   = set("txt", "epub", "mobi", "azw3", "pdf", "md")
	imageExt   = set("jpg", "jpeg", "png", "webp", "gif", "avif", "bmp")
	archiveExt = set("cbz", "zip", "epub")
	coverStems = []string{"cover", "poster", "folder", "front", "封面"}
	imageTypes = set("image/jpeg", "image/png", "image/webp", "image/gif", "image/avif", "image/bmp")
)

func set(v ...string) map[string]bool {
	m := make(map[string]bool, len(v))
	for _, s := range v {
		m[s] = true
	}
	return m
}

func splitExt(name string) (stem, ext string) {
	i := strings.LastIndexByte(name, '.')
	if i <= 0 {
		return name, ""
	}
	return name[:i], strings.ToLower(name[i+1:])
}

// ttlCache 是带过期时间的小缓存。
type ttlCache struct {
	mu sync.Mutex
	m  map[string]cached
}

type cached struct {
	v   any
	exp time.Time
}

func (c *ttlCache) get(k string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok || time.Now().After(e.exp) {
		return nil, false
	}
	return e.v, true
}

func (c *ttlCache) put(k string, v any, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= cacheLimit {
		c.m = map[string]cached{}
	}
	c.m[k] = cached{v, time.Now().Add(ttl)}
}

// 只有小容量索引逐条淘汰。优先丢弃已过期或最先到期的一条，更新已有条目不挤走其他书。
func (c *ttlCache) putLimit(k string, v any, ttl time.Duration, limit int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]cached{}
	} else if _, exists := c.m[k]; !exists && len(c.m) >= limit {
		var victim string
		var earliest time.Time
		for key, entry := range c.m {
			if earliest.IsZero() || entry.exp.Before(earliest) {
				victim, earliest = key, entry.exp
			}
		}
		delete(c.m, victim)
	}
	c.m[k] = cached{v, time.Now().Add(ttl)}
}

func (c *ttlCache) drop(k string) {
	c.mu.Lock()
	delete(c.m, k)
	c.mu.Unlock()
}

func (c *ttlCache) reset() {
	c.mu.Lock()
	c.m = nil
	c.mu.Unlock()
}

// lb 是和 Lumibox 有关的接口。
type lb struct {
	delivering  sync.Map // 正在等回话的请求，暂时不能按掉线处理
	o           Options
	linkMu      sync.Mutex // 切换连接与按原连接写回改名、下载结果互斥。列目录、等任务时不持有。
	removals    mediaRemovals
	folders     folderAccess
	cache       ttlCache
	slots       chan struct{}
	previews    chan struct{}
	bookReads   chan struct{} // Kindle 的索引和翻页只占用一部分上游名额
	bookIndexes ttlCache      // 单独限制图书索引的内存，不挤占目录缓存
	bookBuilds  kindleBuilds  // 书架封面与阅读器共用同一版本的索引任务
	streams     streamControl // 一次原片播放可能有多个并发的范围请求
	backdrops   chan struct{} // 按需补查横图，不占用 Lumibox 的目录和预览名额
	wideQueue   chan struct{} // 滚动很快时也只保留有限的后台任务
	artChecked  ttlCache      // 只供旧片后台补图使用，不影响手动选片和前台读图
	artWrites   sync.Map      // 按连接和目标文件合并手动选片、追更和后台补图
	rx          *remuxer
	art         *coverStore
	news        *store.News // 追更和下载完成的记录；打不开时是 nil，不影响别的
	foot        *footprints // 足迹；打不开时里面是空的，不影响别的
	jobs        renames     // 正在跟的改名（见 titlerename.go）
	pics        *pictures   // 资料里的图片（见 metaimage.go）
	fills       flights     // 正在补全的作品，和刚试过的（见 metainfo.go）
	filled      rests
	asks        flights // 正在取生平的人，和刚才没取到的（见 metaperson.go）
	asked       rests
	looked      ttlCache // 在资料库里搜过的（见 naming.go）
	placed      placing  // Lumibox 支不支持整理名字
	tidied      rests    // 下好的作品没配成资料的，多久以后再试（见 tidy.go）
	woken       chan struct{}
	acted       sync.Map // 演示时点过取消、重试、不要了的任务，编号 → 现在的样子

	onWatch  func(kind, key, title, part string, pos, total float64, whole bool) // 小葵陪着看的时候记一笔
	onRemove func([]memory.Moved) error                                          // 只清理观看记录，不删除个人对话
	onRename func([]memory.Moved) error                                          // 作品改名以后，小葵的记忆跟着换
}

func newLB(o Options) *lb {
	var cacheGiB int
	if o.Store != nil {
		cacheGiB = o.Store.Get().RemuxCacheGiB
	}
	a := &lb{o: o, slots: make(chan struct{}, upstreamN), previews: make(chan struct{}, previewN),
		bookReads: make(chan struct{}, 2), backdrops: make(chan struct{}, 2), wideQueue: make(chan struct{}, 32),
		woken: make(chan struct{}, 1), rx: newRemuxerWithCache(o.Remux, cacheGiB), art: &coverStore{}, pics: &pictures{infos: o.Infos, slots: make(chan struct{}, imageSlots)}}
	if o.loops != nil {
		a.removals.lists = make(chan mediaListing, 8)
	}
	if o.Store != nil {
		a.art = newCoverStore(filepath.Join(o.Store.Dir(), "covers"))
		var err error
		if a.news, err = store.OpenNews(o.Store.Dir()); err != nil {
			log.Printf("打开更新记录：%v", err)
		}
		h, err := store.OpenHistory(o.Store.Dir())
		if err != nil {
			log.Printf("打开足迹：%v", err)
		}
		a.foot = &footprints{h: h, last: map[string]footstep{}}
	}
	return a
}

// acquire 限制同时发给 Lumibox 的请求数，免得一屏封面把它压垮。
func (a *lb) acquire(ctx context.Context) error {
	select {
	case a.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *lb) release() { <-a.slots }

// 预览要先排自己的队，再逐次 acquire。找封面要列目录、读压缩包，也不能抢光前台名额。
func (a *lb) beginPreview(ctx context.Context) bool {
	select {
	case a.previews <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (a *lb) endPreview() { <-a.previews }

func (a *lb) list(ctx context.Context, c *lumibox.Client, dir string) ([]lumibox.Entry, error) {
	l, err := a.readListing(ctx, c, dir)
	if err != nil {
		return nil, err
	}
	items := a.filterEntries(a.o.Store.Lumibox(), dir, l.Items)
	// 媒体条目、目录选择和封面都不能把父目录的权限带进另一个挂载。
	if slices.ContainsFunc(items, func(e lumibox.Entry) bool { return e.Mount }) {
		items = slices.DeleteFunc(slices.Clone(items), func(e lumibox.Entry) bool {
			if !e.Mount || !e.IsDir {
				return false
			}
			if !validName(e.Name) {
				return true
			}
			_, err := a.readListing(ctx, c, path.Join(dir, e.Name))
			return err != nil
		})
	}
	return items, nil
}

// fail 把访问 Lumibox 的失败写成响应。
func fail(w http.ResponseWriter, err error) {
	if folderDenied(err) {
		code, msg := lumiErr(err)
		writeErr(w, http.StatusForbidden, code, msg)
		return
	}
	code, msg := lumiErr(err)
	writeErr(w, http.StatusBadGateway, code, msg)
}

// lumiErr 是访问 Lumibox 的失败对应的错误代码和说明。
func lumiErr(err error) (code, msg string) {
	if errors.Is(err, errHiddenFolder) {
		return "hidden_folder", errHiddenFolder.Error()
	}
	if errors.Is(err, errVaultLocked) {
		return "vault_locked", errVaultLocked.Error()
	}
	var le *lumibox.Error
	code, msg = "lumibox_unreachable", err.Error()
	if errors.As(err, &le) {
		code = "lumibox_error"
		switch {
		case le.Code == "insecure_transport":
			code, msg = "lumibox_insecure", "Lumibox 拒绝了这个连接：令牌只能在 HTTPS 上使用。如果 Lumibox 在反向代理后面，代理要带上 X-Forwarded-Proto。"
		case le.Status == http.StatusUnauthorized:
			code, msg = "lumibox_unauthorized", "Lumibox 不认这个令牌：可能填错了、过期了或已经吊销。"
		case le.Status == http.StatusTooManyRequests:
			code, msg = "lumibox_busy", "Lumibox 暂时拒绝了请求（认证失败次数太多），过一会儿再试。"
		case le.Status == http.StatusForbidden:
			code, msg = "lumibox_forbidden", "Lumibox 不允许这个操作：令牌可能是只读的，或者没有这个目录的权限。"
		case le.Status == http.StatusConflict:
			code, msg = "lumibox_conflict", "这里已经有同名的文件或文件夹了。"
		case le.Status == http.StatusNotFound:
			code, msg = "lumibox_not_found", "Lumibox 里没有这个目录或文件。"
		case le.Message != "":
			msg = "Lumibox：" + le.Message
		}
	}
	return code, msg
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

const maxLibDirs = 20 // 每一类媒体最多选多少个目录

// libDir 取出请求里的库目录：必须是这一类媒体选定的目录之一，所以接口读不到库以外的东西；没给时用第一个。
func libDir(l store.Libraries, kind, dir string) string {
	if dirs := l.Of(kind); dir == "" && len(dirs) > 0 {
		return dirs[0]
	}
	if l.Has(kind, dir) {
		return dir
	}
	return ""
}

// settingsView 是设置接口返回的样子。令牌本身永远不返回。
// scopesView 是给页面看的令牌范围：不限时是 ["/"]，不是空的。
func scopesView(s []string) []string {
	if len(s) == 0 {
		return []string{"/"}
	}
	return s
}

func settingsView(l store.Lumibox) map[string]any {
	for _, list := range []*[]string{&l.Libraries.Video, &l.Libraries.Comic, &l.Libraries.Novel} {
		*list = publicDirs(l, *list)
		if *list == nil {
			*list = []string{}
		}
	}
	return map[string]any{"lumibox": map[string]any{
		"connected":    l.URL != "",
		"folder_scope": namingScope(l),
		"url":          l.URL,
		"user":         l.User,
		"scopes":       publicDirs(l, scopesView(l.Scopes)),
		"read_only":    l.ReadOnly,
		"libraries":    l.Libraries,
	}}
}

func (a *lb) getSettings(w http.ResponseWriter, r *http.Request) {
	l := a.o.Store.Lumibox()
	l.Libraries = a.libraries()
	writeJSON(w, http.StatusOK, settingsView(l))
}

// connect 保存地址和令牌。保存前先用它们访问一次 Lumibox，不对就不保存。
func (a *lb) connect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	base, err := lumibox.CleanURL(in.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_url", err.Error())
		return
	}
	cur := a.o.Store.Lumibox()
	token := strings.TrimSpace(in.Token)
	if token == "" {
		// 不填令牌表示沿用已保存的；但地址变了就必须重填，否则改个地址就能把令牌骗到别处去。
		if cur.URL != base {
			writeErr(w, http.StatusBadRequest, "token_required", "地址变了，需要重新填写令牌。")
			return
		}
		token = cur.Token
	}
	if len(token) > 512 {
		writeErr(w, http.StatusBadRequest, "bad_token", "令牌太长了。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	info, err := lumibox.New(base, token).Token(ctx)
	if err != nil {
		fail(w, err)
		return
	}
	next := store.Lumibox{URL: base, Token: token, User: info.User.Name, Scopes: info.Paths, ReadOnly: info.ReadOnly}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	cur = a.o.Store.Lumibox()
	if cur.URL == base {
		next.Libraries = cur.Libraries
	}
	if err := a.o.Store.SetLumibox(next); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	a.folders.lockAll()
	a.cache.reset()
	writeJSON(w, http.StatusOK, settingsView(a.o.Store.Lumibox()))
}

func (a *lb) disconnect(w http.ResponseWriter, r *http.Request) {
	defer a.folders.lockAll()
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if err := a.o.Store.SetLumibox(store.Lumibox{}); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	a.cache.reset()
	writeJSON(w, http.StatusOK, settingsView(store.Lumibox{}))
}

// cleanDir 整理一个目录路径；不是以 / 开头的绝对路径时返回空。
func cleanDir(p string) string {
	if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\x00\\") {
		return ""
	}
	return path.Clean(p)
}

func (a *lb) setLibraries(w http.ResponseWriter, r *http.Request) {
	var in store.Libraries
	if !readJSON(w, r, &in) {
		return
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	cur := a.o.Store.Lumibox()
	if cur.URL == "" {
		writeErr(w, http.StatusConflict, "not_connected", "还没有连接 Lumibox。")
		return
	}
	for i, list := range []*[]string{&in.Video, &in.Comic, &in.Novel} {
		clean := []string{}
		for _, p := range *list {
			p = cleanDir(p)
			if p == "" {
				writeErr(w, http.StatusBadRequest, "bad_path", "目录要写成以 / 开头的路径。")
				return
			}
			if !hiddenPath(cur, p) && !slices.Contains(clean, p) {
				clean = append(clean, p)
			}
		}
		// 表单不会收到隐藏路径，保存可见库时要保留这些选择。
		for _, p := range [][]string{cur.Libraries.Video, cur.Libraries.Comic, cur.Libraries.Novel}[i] {
			if hiddenPath(cur, p) {
				clean = append(clean, p)
			}
		}
		if len(clean) > maxLibDirs {
			writeErr(w, http.StatusBadRequest, "too_many_dirs", "每一类最多选 20 个目录。")
			return
		}
		*list = clean
	}
	cur.Libraries = in
	if err := a.o.Store.SetLumibox(cur); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, settingsView(cur))
}

// dirs 列出一个目录下的子目录，给“选择目录”用。
func (a *lb) dirs(w http.ResponseWriter, r *http.Request) {
	cfg := a.o.Store.Lumibox()
	if cfg.URL == "" && !a.demo() {
		writeErr(w, http.StatusConflict, "not_connected", "还没有连接 Lumibox。")
		return
	}
	dir := cleanDir(r.URL.Query().Get("path"))
	if dir == "" {
		writeErr(w, http.StatusBadRequest, "bad_path", "目录要写成以 / 开头的路径。")
		return
	}
	items, err := a.entries(r.Context(), lumibox.New(cfg.URL, cfg.Token), dir)
	if err != nil {
		fail(w, err)
		return
	}
	names := []string{}
	for _, it := range items {
		if it.IsDir && !strings.HasPrefix(it.Name, ".") {
			names = append(names, it.Name)
		}
	}
	sort.Strings(names)
	writeJSON(w, http.StatusOK, map[string]any{"path": dir, "dirs": names})
}

func humanSize(n int64) string {
	const units = "KMGT"
	f, u := float64(n), -1
	for f >= 1024 && u < len(units)-1 {
		f /= 1024
		u++
	}
	if u < 0 {
		return strconv.FormatInt(n, 10) + " B"
	}
	return strconv.FormatFloat(f, 'f', 1, 64) + " " + units[u:u+1] + "B"
}

// media 返回某一类媒体的库：库目录下的每个文件夹和每个认识的文件各算一项。
func (a *lb) media(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if kind != "video" && kind != "comic" && kind != "novel" {
		writeErr(w, http.StatusBadRequest, "bad_kind", "类型只能是 video、comic 或 novel")
		return
	}
	cfg := a.o.Store.Lumibox()
	if cfg.URL == "" {
		items, state := []Item{}, "disconnected"
		if a.o.Demo {
			items, state = demoByKind(kind), "ok"
		}
		writeJSON(w, http.StatusOK, map[string]any{"state": state, "continue": inProgress(items), "items": items, "failed": []string{}})
		return
	}
	dirs := cfg.Libraries.Of(kind)
	// 详情和阅读页只需同一书库目录下的文件。不能借这个筛选项浏览任意路径。
	bookDir := r.URL.Query().Get("book_dir")
	if bookDir != "" {
		if kind == "video" || !cfg.Libraries.Has(kind, bookDir) || !importPath(cfg, bookDir) {
			writeErr(w, http.StatusNotFound, "not_found", "没有这一项。")
			return
		}
		dirs = []string{bookDir}
	}
	if len(dirs) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"state": "no_library", "continue": []Item{}, "items": []Item{}, "failed": []string{}})
		return
	}
	items, failed, err := a.collect(r.Context(), lumibox.New(cfg.URL, cfg.Token), kind, dirs)
	if err != nil {
		fail(w, err)
		return
	}
	// “继续看”从片库里复制同一条记录，横图地址也完全相同。
	if kind == "video" {
		a.addBackdrops(cfg, items)
	}
	// “继续看”按最近看的排在前面。
	byID := map[[2]string]*Item{}
	for i := range items {
		byID[[2]string{items[i].Dir, items[i].ID}] = &items[i]
	}
	// 看的是被合并掉的那个格式、或者直接打开了并进系列的一话时，算到合并后的那一项上；同一项只留最近的一条
	cont, groups, seen := []Item{}, map[string]grouping{}, map[[2]string]bool{}
	client := lumibox.New(cfg.URL, cfg.Token)
	st := a.o.Store.Get()
	if bookDir != "" {
		if st.Lumibox.Connection != cfg.Connection || !client.Matches(st.Lumibox.URL, st.Lumibox.Token) ||
			!st.Lumibox.Libraries.Has(kind, bookDir) || !importPath(st.Lumibox, bookDir) {
			bookChanged(w)
			return
		}
		// 分卷各自有独立的进度。不为列出它们打开书或读取其他作品的目录。
		for _, p := range st.Progress {
			if p.Kind != kind || p.Dir != bookDir {
				continue
			}
			if it := byID[[2]string{bookDir, p.Name}]; it != nil && !it.Folder {
				it.Finished, it.Progress = finished(p), fraction(p)
			}
		}
		writeBig(w, r, map[string]any{"items": items})
		return
	}
	upNext := a.upNext(r.Context(), client, st, kind)
	for i, p := range st.Progress {
		if p.Kind != kind {
			continue
		}
		if kind != "video" && finished(p) {
			if it := byID[[2]string{p.Dir, p.Name}]; it != nil && !it.Folder {
				it.Finished = true
			}
		}
		if p.Hidden {
			continue
		}
		q, next := upNext[i]
		if next {
			p = q
		} else if finished(p) {
			continue
		}
		g, ok := groups[p.Dir]
		if !ok {
			g = a.groupOf(r.Context(), client, kind, p.Dir)
			groups[p.Dir] = g
		}
		name, part := g.owner(p.Name, p.Part)
		key := [2]string{p.Dir, name}
		if it := byID[key]; it != nil && !seen[key] {
			seen[key] = true
			if name == p.Name && !next {
				it.Progress = fraction(p)
			}
			c := *it
			c.Progress, c.Next = fraction(p), next
			if next {
				c.Progress = 0
			}
			c.Subtitle = partTitle(name, part) // 继续看的那几项写看到哪一集
			cont = append(cont, c)
		}
	}
	writeBig(w, r, map[string]any{"state": "ok", "continue": cont, "items": items, "failed": failed})
}

// collect 读出某一类媒体的所有库目录，合成一个按标题排好的列表。
// 几个目录同时去读；个别目录读不到（比如那个网盘掉线了）不影响其余的，记在 failed 里。只有一个目录时读不到就返回错误。
func (a *lb) collect(ctx context.Context, c *lumibox.Client, kind string, dirs []string) ([]Item, []string, error) {
	exts := map[string]map[string]bool{"video": videoExt, "comic": comicExt, "novel": novelExt}[kind]
	lists := make([][]lumibox.Entry, len(dirs))
	errs := make([]error, len(dirs))
	var wg sync.WaitGroup
	for i, dir := range dirs {
		wg.Go(func() { lists[i], errs[i] = a.list(ctx, c, dir) })
	}
	wg.Wait()
	st := a.o.Store.Get()
	books := indexImportedBooks(&st, c, kind)
	items, failed := []Item{}, []string{}
	for i, dir := range dirs {
		if folderDenied(errs[i]) {
			continue
		}
		if errs[i] != nil {
			if len(dirs) == 1 {
				return nil, nil, errs[i]
			}
			failed = append(failed, dir)
			continue
		}
		// 和文件同名的图片当作它的封面，例如 电影.mkv 旁边的 电影.jpg。
		sidecar := map[string]bool{}
		for _, e := range lists[i] {
			if stem, ext := splitExt(e.Name); !e.IsDir && imageExt[ext] {
				sidecar[stem] = true
			}
		}
		// 同名不同格式、分开放的系列合成一项（见 series.go）
		g := groupEntries(kind, lists[i])
		labels := books[dir].labels(lists[i], g)
		for _, e := range lists[i] {
			if !a.visibleMedia(ctx, st.Lumibox, path.Join(dir, e.Name)) || strings.HasPrefix(e.Name, ".") || g.hidden[e.Name] {
				continue
			}
			stem, ext := splitExt(e.Name)
			it := Item{ID: e.Name, Dir: dir, Kind: kind, Added: e.Mtime, Folder: e.IsDir}
			hasCover := true
			if e.IsDir {
				// 封面墙上只放标题和添加时间（界面按 Added 显示），格式、大小留到详情页
				it.Title = e.Name
			} else if exts[ext] {
				it.Title = stem
				hasCover = sidecar[stem] || archiveExt[ext] || kind == "comic" && kindleExt[ext] || kind == "video" && a.rx.available()
			} else {
				continue
			}
			if hasCover {
				it.Cover = "/api/v1/cover?" + url.Values{"kind": {kind}, "dir": {dir}, "name": {e.Name}, "v": {strconv.FormatInt(e.Mtime, 10)}}.Encode()
			}
			it.Favorite = isFavorite(st, kind, dir, e.Name)
			if labels != nil {
				it.BookLabels = labels[e.Name]
			}
			a.decorate(&it)
			items = append(items, it)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return naturalLess(items[i].Title, items[j].Title) })
	return items, failed, nil
}

// 首页“最近添加”和“继续看”最多列几项。
const (
	maxAdded    = 24
	maxContinue = 12
)

// added 把所有库目录里的内容按修改时间从新到旧排，取前 maxAdded 项。读不到的目录跳过，首页不因为它报错。
func (a *lb) added(ctx context.Context) []Item {
	if a.o.Store.Lumibox().URL == "" {
		return []Item{}
	}
	all := a.library(ctx, "video", "comic", "novel")
	sort.SliceStable(all, func(i, j int) bool { return all[i].Added > all[j].Added })
	if len(all) > maxAdded {
		all = all[:maxAdded]
	}
	return all
}

// coverRef 说明一项的封面是哪张图：普通图片取缩略图，inner 指向压缩包内的图片，kindle 指向要读取首图的漫画。
// local 不为空时是 Aleph 自己从视频里截的一帧（见 frames.go），在本机磁盘上。
type coverRef struct {
	file, inner, version string
	local                string
	kindle               string
}

var errNoCover = errors.New("没有封面")

func pickImage(names []string) string {
	if n := namedImage(names); n != "" {
		return n
	}
	if len(names) > 0 {
		return names[0]
	}
	return ""
}

// namedImage 找叫 cover、poster、folder、封面这类名字的图片；没有时返回空字符串。
func namedImage(names []string) string {
	sort.Strings(names)
	for _, want := range coverStems {
		for _, n := range names {
			if stem, _ := splitExt(path.Base(n)); strings.EqualFold(stem, want) {
				return n
			}
		}
	}
	return ""
}

// besideCover 在 entries 里找 stem 自己的封面：同名的图片（电影.jpg），或者加了 -poster 的（电影-poster.jpg，
// Aleph 把联网查来的封面写回 Lumibox 时用这个名字，Jellyfin、Kodi、Plex 也认）。同名的优先。
func besideCover(entries []lumibox.Entry, stem string) (lumibox.Entry, bool) {
	var poster *lumibox.Entry
	for i, e := range entries {
		s, x := splitExt(e.Name)
		if e.IsDir || !imageExt[x] {
			continue
		}
		if s == stem {
			return e, true
		}
		if poster == nil && s == stem+posterSuffix {
			poster = &entries[i]
		}
	}
	if poster != nil {
		return *poster, true
	}
	return lumibox.Entry{}, false
}

func version(e lumibox.Entry) string { return fmt.Sprintf("%d-%d", e.Size, e.Mtime) }

// archiveCover 用压缩包里的第一张图当封面；ver 是压缩包的大小和修改时间。以前取过、存着的就不用再打开压缩包看。
func (a *lb) archiveCover(ctx context.Context, c *lumibox.Client, file, ver string) (coverRef, error) {
	if a.art.has(a.art.key(c.URL(), file, ver)) {
		return coverRef{file: file, version: ver}, nil
	}
	var entries []lumibox.ArchiveEntry
	var err error
	// 远端网盘偶尔一次读不出来，再试一次，免得这一项的封面一直是占位图
	for try := 0; try < 2; try++ {
		if err = a.acquire(ctx); err != nil {
			return coverRef{}, err
		}
		entries, err = c.Archive(ctx, file)
		a.release()
		if err == nil || ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		return coverRef{}, err
	}
	var images []string
	for _, e := range entries {
		if _, ext := splitExt(e.Path); !e.IsDir && imageExt[ext] {
			images = append(images, e.Path)
		}
	}
	if inner := pickImage(images); inner != "" {
		return coverRef{file: file, inner: inner, version: ver}, nil
	}
	return coverRef{}, errNoCover
}

// resolveCover 找出库里某一项的封面。
// 文件夹：里面叫 cover、poster、folder、封面的图片；没有就看旁边有没有“文件夹名.jpg”“文件夹名-poster.jpg”；
// 再没有就用里面的第一张图（视频跳过横版剧照）；还没有就用第一个压缩包里的第一张图。
// 文件：旁边同名的图片，或者“文件名-poster.jpg”；压缩包用包里的第一张图，Kindle 漫画用阅读顺序的第一页。
func (a *lb) resolveCover(ctx context.Context, c *lumibox.Client, kind, dir string, siblings []lumibox.Entry, target lumibox.Entry) (coverRef, error) {
	full := path.Join(dir, target.Name)
	if target.IsDir {
		inside, err := a.list(ctx, c, full)
		if err != nil {
			return coverRef{}, err
		}
		byName := map[string]lumibox.Entry{}
		var images, archives []string
		var firstBook string
		for _, e := range inside {
			byName[e.Name] = e
			if _, ext := splitExt(e.Name); !e.IsDir && imageExt[ext] {
				if kind == "video" && fanartRank(target, e) > 0 {
					continue // 不能把剧照当作缺少的竖版海报。
				}
				images = append(images, e.Name)
			} else if !e.IsDir && archiveExt[ext] {
				archives = append(archives, e.Name)
			} else if kind == "comic" && !e.IsDir && kindleExt[ext] && validName(e.Name) && !strings.HasPrefix(e.Name, ".") &&
				(firstBook == "" || naturalLess(e.Name, firstBook)) {
				firstBook = e.Name
			}
		}
		if n := namedImage(images); n != "" {
			return coverRef{file: path.Join(full, n), version: version(byName[n])}, nil
		}
		if e, ok := besideCover(siblings, target.Name); ok {
			return coverRef{file: path.Join(dir, e.Name), version: version(e)}, nil
		}
		if n := pickImage(images); n != "" {
			return coverRef{file: path.Join(full, n), version: version(byName[n])}, nil
		}
		if len(archives) > 0 {
			sort.Strings(archives)
			ref, err := a.archiveCover(ctx, c, path.Join(full, archives[0]), version(byName[archives[0]]))
			if firstBook == "" || !errors.Is(err, errNoCover) {
				return ref, err
			}
		}
		if firstBook != "" {
			return coverRef{kindle: path.Join(full, firstBook)}, nil
		}
		return coverRef{}, errNoCover
	}
	stem, ext := splitExt(target.Name)
	if e, ok := besideCover(siblings, stem); ok {
		return coverRef{file: path.Join(dir, e.Name), version: version(e)}, nil
	}
	if archiveExt[ext] {
		return a.archiveCover(ctx, c, full, version(target))
	}
	if kind == "comic" && kindleExt[ext] {
		return coverRef{kindle: full}, nil
	}
	return coverRef{}, errNoCover
}

// cover 转发一项的封面图片。name 只能是库目录下的一个名字，所以这个接口读不到库以外的东西。
func (a *lb) cover(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, name := q.Get("kind"), q.Get("name")
	cfg := a.o.Store.Lumibox()
	dir := libDir(cfg.Libraries, kind, q.Get("dir"))
	if cfg.URL == "" || dir == "" || name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		http.NotFound(w, r)
		return
	}
	if !a.summaryVisible(r.Context(), cfg)(dir, name) {
		http.NotFound(w, r)
		return
	}
	if root, _ := a.folders.knownVault(cfg.Connection, path.Join(dir, name)); root != "" {
		w = &noStore{ResponseWriter: w}
	}
	if scope := q.Get("scope"); scope != "" && scope != namingScope(cfg) {
		http.NotFound(w, r)
		return
	}
	if q.Get("backdrop") == "1" {
		if !a.serveBackdrop(w, r, cfg, kind, dir, name) {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
		}
		return
	}
	if q.Get("beside") != "1" {
		if served, none := a.serveInfoCover(w, r, kind, dir, name); served {
			return
		} else if !none {
			w = &noStore{ResponseWriter: w}
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	c := lumibox.New(cfg.URL, cfg.Token)

	// 排队期间可能切换连接，旧请求完成得再晚也不能覆盖新连接的封面。
	key := "cover\x00" + cfg.Connection + "\x00" + kind + "\x00" + dir + "\x00" + name + "\x00" + q.Get("v")
	var ref coverRef
	v, cached := a.cache.get(key)
	if cached {
		ref = v.(coverRef)
	} else {
		if !a.beginPreview(ctx) {
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		defer a.endPreview()
		siblings, err := a.list(ctx, c, dir)
		if err != nil {
			http.Error(w, "读不到库目录", http.StatusBadGateway)
			return
		}
		var target *lumibox.Entry
		for i := range siblings {
			if siblings[i].Name == name {
				target = &siblings[i]
				break
			}
		}
		if target == nil {
			http.NotFound(w, r)
			return
		}
		ref, err = a.resolveCover(ctx, c, kind, dir, siblings, *target)
		if err != nil && !errors.Is(err, errNoCover) {
			http.Error(w, "找封面时出错", http.StatusBadGateway)
			return
		}
		if ref.kindle != "" {
			// 沿用漫画阅读器的连接检查和范围读取，自行管理上游名额，不走压缩包和普通缩略图接口。
			w = &noStore{ResponseWriter: w}
			data, mime, err := a.kindleCover(ctx, c, dir, *target, ref.kindle, cfg.Connection)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("X-Content-Type-Options", "nosniff")
			writeCover(w, data, mime)
			return
		}
		// 视频没有封面图片：从片子里截一帧
		if ref.file == "" && kind == "video" && a.rx.available() {
			ref.local, err = a.frameCover(ctx, c, dir, *target)
			if err != nil && !errors.Is(err, errNoCover) {
				http.Error(w, "截封面时出错", http.StatusBadGateway) // 多半是还没截完，下次再来
				return
			}
		}
		a.cache.put(key, ref, coverTTL) // 没有封面也记下来，免得反复去找
	}
	if ref.local != "" {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, max-age=604800, immutable")
		http.ServeFile(w, r, ref.local)
		return
	}
	if ref.file == "" {
		http.NotFound(w, r)
		return
	}

	saved := a.art.key(cfg.URL, ref.file, ref.version)
	if b, ctype, ok := a.art.get(saved); ok {
		writeCover(w, b, ctype)
		return
	}
	if cached { // 只记得文件名，实际图片没存下来，仍要找 Lumibox 取。
		if !a.beginPreview(ctx) {
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		defer a.endPreview()
	}
	if err := a.acquire(ctx); err != nil {
		return
	}
	held := true
	drop := func() {
		if held {
			held = false
			a.release()
		}
	}
	defer drop()
	var res *http.Response
	var err error
	if _, ext := splitExt(ref.file); ref.inner == "" && archiveExt[ext] {
		// 存着的那一份刚被清掉了，忘掉这次的结果，下次重新打开压缩包找
		a.cache.drop(key)
		http.Error(w, "取不到封面", http.StatusBadGateway)
		return
	}
	if ref.inner != "" {
		res, err = c.ArchiveFile(ctx, ref.file, ref.inner)
	} else {
		res, err = c.Thumb(ctx, ref.file, ref.version)
	}
	if err != nil {
		http.Error(w, "取不到封面", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	ctype := strings.ToLower(strings.TrimSpace(strings.Split(res.Header.Get("Content-Type"), ";")[0]))
	if !imageTypes[ctype] || res.ContentLength > maxCover {
		http.Error(w, "封面不是可用的图片", http.StatusUnsupportedMediaType)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxCover+1))
	if err != nil || len(raw) > maxCover {
		http.Error(w, "取不到封面", http.StatusBadGateway)
		return
	}
	drop() // 缩小图片时不占着和 Lumibox 的连接名额
	b, ctype := a.art.put(ctx, saved, raw, ctype, a.rx.ffmpeg)
	writeCover(w, b, ctype)
}

// readJSON 读请求体里的 JSON；失败时已经写好响应。
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求内容不是合法的 JSON。")
		return false
	}
	return true
}
