package server

import (
	"context"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 令牌可以在保留片库设置的同时缩小范围。借用同剧其他季的横图或缺图记录时，
// 来源目录也必须仍然可读，不能只检查眼前这一季。
func backdropLibraries(cfg store.Lumibox) store.Libraries {
	if len(cfg.Scopes) == 0 {
		return cfg.Libraries
	}
	var allowed store.Libraries
	for _, dir := range cfg.Libraries.Video {
		if inDriveScope(cfg, dir) {
			allowed.Video = append(allowed.Video, dir)
		}
	}
	return allowed
}

// 列表只生成同源地址，不列子目录、不发网络请求。未匹配的影片也可以用网盘里的横图。
// 取列表期间若换了连接，不把新连接的横图附在旧列表上。
func (a *lb) addBackdrops(cfg store.Lumibox, groups ...[]Item) {
	if a.o.Infos == nil || cfg.Connection != a.o.Store.Lumibox().Connection {
		return
	}
	scope := namingScope(cfg)
	if scope == "" {
		return
	}
	libs := backdropLibraries(cfg)
	var checked, canLookup bool
	for _, items := range groups {
		for i, item := range items {
			if item.Kind != "video" || !libs.Has(item.Kind, item.Dir) {
				continue
			}
			it, ok := a.o.Infos.VideoWithBackdrop(libs, item.Dir, item.ID)
			if ok && (it.Gone != 0 || it.Connection != "" && it.Connection != cfg.Connection) {
				continue
			}
			matched := ok && hasBackdropSource(it, cfg)
			if matched && it.Backdrop == "" && !checked {
				checked, canLookup = true, a.o.Store.Get().Meta.TMDBKey != ""
			}
			var v string
			if matched && (it.Backdrop != "" || canLookup && checkBackdrop(it) && !a.filled.resting(backdropKey(it))) {
				v = backdropVersion(it)
			} else if _, ext := splitExt(item.ID); item.Folder || videoExt[ext] || item.Progress > 0 || item.Next || item.Favorite {
				// 首页的续看、下一集和收藏来自记录，没有网盘的目录标记。
				// 先给出读图地址，取图时由 serveDriveFanart 核实是散片还是目录。
				v = "drive." + strconv.FormatInt(item.Added, 10)
			} else {
				continue
			}
			items[i].Backdrop = "/api/v1/cover?" + url.Values{
				"kind": {item.Kind}, "dir": {item.Dir}, "name": {item.ID},
				"backdrop": {"1"}, "scope": {scope}, "v": {v},
			}.Encode()
		}
	}
}

func hasBackdropSource(it store.Info, cfg store.Lumibox) bool {
	return it.Kind == "video" && it.Gone == 0 && it.Connection != "" && it.Connection == cfg.Connection &&
		it.Source == "tmdb" && tmdbIDRe.MatchString(it.SourceID)
}

func backdropVersion(it store.Info) string {
	return it.SourceID + "." + strconv.FormatInt(it.Updated, 10)
}

func backdropKey(it store.Info) string {
	// 不同季或不同格式分成几张卡片时，只查一次同一部作品。
	return strings.Join([]string{"backdrop", it.Connection, it.SourceID}, "\x00")
}

// 资料站明确说没有横图时一周内不再查。还没有查过的老条目等真正显示时再查。
func checkBackdrop(it store.Info) bool {
	return it.Backdrop == "" && time.Since(time.UnixMilli(it.BackdropAt)) >= 7*24*time.Hour
}

func (a *lb) serveBackdrop(w http.ResponseWriter, r *http.Request, cfg store.Lumibox, kind, dir, name string) bool {
	q := r.URL.Query()
	if a.o.Infos == nil || kind != "video" || !inDriveScope(cfg, dir) || q.Get("scope") == "" || q.Get("scope") != namingScope(cfg) {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), imageWait)
	defer cancel()
	if strings.HasPrefix(q.Get("v"), "drive.") {
		return a.serveDriveFanart(ctx, w, cfg, dir, name)
	}
	load := func() (store.Info, bool) {
		current := a.o.Store.Lumibox()
		it, ok := a.o.Infos.VideoWithBackdrop(backdropLibraries(current), dir, name)
		return it, ok && current.Connection == cfg.Connection && current.Libraries.Has(kind, dir) && inDriveScope(current, dir) &&
			hasBackdropSource(it, current) && q.Get("v") == backdropVersion(it)
	}
	it, ok := load()
	if !ok {
		return false
	}
	// 已有本机图片直接读；否则先找网盘，不把网盘的图片混入按 TMDB 地址共用的缓存。
	if it.Backdrop == "" || !a.o.Infos.HasImage(store.ImageFile(it.Backdrop)) {
		if a.serveDriveFanart(ctx, w, cfg, dir, name) {
			return true
		}
	}
	// 补资料和取图片共享一次等待上限。超时表示仍在准备，不能当成永久缺图。
	retry := func() bool {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Retry-After", "3")
		w.WriteHeader(http.StatusServiceUnavailable)
		return true
	}
	pending := func(done <-chan struct{}) bool {
		select {
		case <-done:
			return false
		case <-ctx.Done():
			return retry()
		}
	}
	if checkBackdrop(it) {
		old := it
		key := backdropKey(it)
		if pending(a.fills.do(key, func() { a.findBackdrop(old, key) })) {
			return true
		}
		it, ok = load()
	}
	if !ok {
		return false
	}
	if it.Backdrop == "" {
		// 排队未成功或资料站暂不可用时，资料里没有“已核对缺图”的标记。
		if checkBackdrop(it) && a.o.Store.Get().Meta.TMDBKey != "" {
			return retry()
		}
		return false
	}
	file := store.ImageFile(it.Backdrop)
	if !a.o.Infos.HasImage(file) && pending(a.pics.want(it.Backdrop, maxMetaImage, false)) {
		return true
	}
	now, ok := load()
	return ok && it.Backdrop == now.Backdrop && a.sendImage(w, file)
}

// serveDriveFanart 只从已授权的视频库中读本片的旁图。文件名从目录项取得，不能由请求指定。
func (a *lb) serveDriveFanart(ctx context.Context, w http.ResponseWriter, cfg store.Lumibox, dir, name string) bool {
	if !validFanartName(name) || !cfg.Libraries.Has("video", dir) || !a.beginPreview(ctx) {
		return false
	}
	defer a.endPreview()
	t, err := a.lookupIn(ctx, cfg, "video", dir, name)
	if err != nil || !t.e.IsDir && !playable(t.e) {
		return false
	}
	into := dir
	if t.e.IsDir {
		into = t.full
	}
	list, err := a.list(ctx, t.c, into)
	if err != nil {
		return false
	}
	image, ok := findFanart(list, t.e)
	if !ok || image.Size > maxMetaImage {
		return false
	}
	key := a.art.key(namingScope(cfg), path.Join(into, image.Name), version(image))
	body, mime, cached := a.art.get(key)
	if !cached {
		b := beside{a: a, c: t.c, into: into}
		body, err = b.read(ctx, image.Name, maxMetaImage)
		if err != nil || len(body) > maxMetaImage || savedType(body) == "" {
			return false
		}
		body, mime = a.art.putSized(ctx, key, body, savedType(body), a.rx.ffmpeg, 1280)
	}
	current := a.o.Store.Lumibox()
	if current.Connection != cfg.Connection || !current.Libraries.Has("video", dir) || !inDriveScope(current, dir) {
		return false
	}
	// 片库地址没有携带旁图的修改时间，不能让浏览器把手动更换前的剧照缓存一周。
	writeCover(&noStore{ResponseWriter: w}, body, mime)
	return true
}

// 仅按保存的影视编号读一次基础资料，不带片名、网盘路径或演职人员等附加请求。
func (a *lb) findBackdrop(it store.Info, key string) {
	select {
	case a.wideQueue <- struct{}{}:
		defer func() { <-a.wideQueue }()
	default:
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), imageTry)
	defer cancel()
	select {
	case a.backdrops <- struct{}{}:
		defer func() { <-a.backdrops }()
	case <-ctx.Done():
		return
	}
	if a.filled.resting(key) {
		return
	}
	st := a.o.Store.Get()
	if st.Meta.TMDBKey == "" || st.Lumibox.Connection != it.Connection || !st.Lumibox.Libraries.Has(it.Kind, it.Dir) || !inDriveScope(st.Lumibox, it.Dir) {
		return
	}
	defer a.o.Infos.Fetching()()
	// 排队时可能已改配另一部作品，或同一剧集的其他季已经取到了横图。
	current, ok := a.o.Infos.VideoWithBackdrop(backdropLibraries(st.Lumibox), it.Dir, it.Name)
	if !ok || !hasBackdropSource(current, st.Lumibox) || backdropVersion(current) != backdropVersion(it) || !checkBackdrop(current) {
		return
	}
	raw, ok := a.lookupBackdrop(ctx, it, st.Meta.TMDBKey)
	if !ok {
		return
	}
	saved, err := a.o.Infos.Change(it.Kind, it.Dir, it.Name, func(now *store.Info, had bool) ([]store.Person, bool) {
		cfg := a.o.Store.Lumibox()
		if !had || !hasBackdropSource(*now, cfg) || now.Connection != it.Connection ||
			!cfg.Libraries.Has(it.Kind, it.Dir) || !inDriveScope(cfg, it.Dir) || backdropVersion(*now) != backdropVersion(it) || !checkBackdrop(*now) {
			return nil, false
		}
		now.Backdrop, now.BackdropAt = raw, time.Now().UnixMilli()
		return nil, true
	})
	// 页面可能已结束本次等待，仍把刚查到的图片准备好。并发取图按网址合并。
	if saved && err == nil && raw != "" {
		a.pics.want(raw, maxMetaImage, false)
	}
}

// lookupBackdrop 只用 Aleph 资料或下载计划中已核对的编号。空地址和请求失败分开处理。
func (a *lb) lookupBackdrop(ctx context.Context, it store.Info, apiKey string) (string, bool) {
	site := "backdrop-site\x00" + it.Connection + "\x00" + hashAgentKey(apiKey)
	if apiKey == "" || !tmdbIDRe.MatchString(it.SourceID) || a.filled.resting(site) || a.filled.resting(backdropKey(it)) {
		return "", false
	}
	typ, num, _ := strings.Cut(it.SourceID, ":")
	q := url.Values{}
	h := tmdbAuth(apiKey, q)
	var item tmdbItem
	err := metaGet(ctx, "GET", tmdbAPI+"/"+typ+"/"+num+"?"+q.Encode(), nil, h, &item)
	if err == nil && strconv.FormatInt(item.ID, 10) == num {
		return item.result(typ).backdrop, true
	}
	if ctx.Err() == nil {
		status := metaStatus(err)
		if err != nil && (status == 0 || status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests || status >= 500) {
			// 站点暂不可用时，让同一连接排队的其他卡片一起稍等。
			a.filled.until(site, time.Minute)
		} else {
			a.filled.until(backdropKey(it), imageDown)
		}
	}
	return "", false
}
