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

// 列表只给已匹配的作品生成地址，不列子目录、不发网络请求。
// 取列表期间若换了连接，不把新连接的横图附在旧列表上。
func (a *lb) addBackdrops(cfg store.Lumibox, groups ...[]Item) {
	if a.o.Infos == nil || cfg.Connection != a.o.Store.Lumibox().Connection {
		return
	}
	scope := namingScope(cfg)
	if scope == "" {
		return
	}
	var checked, canLookup bool
	for _, items := range groups {
		for i, item := range items {
			if item.Kind != "video" || !cfg.Libraries.Has(item.Kind, item.Dir) {
				continue
			}
			it, ok := a.o.Infos.VideoWithBackdrop(cfg.Libraries, item.Dir, item.ID)
			if !ok || !hasBackdropSource(it, cfg) {
				continue
			}
			if it.Backdrop == "" {
				if !checkBackdrop(it) || a.filled.resting(backdropKey(it)) {
					continue
				}
				if !checked {
					checked, canLookup = true, a.o.Store.Get().Meta.TMDBKey != ""
				}
				if !canLookup {
					continue
				}
			}
			items[i].Backdrop = "/api/v1/cover?" + url.Values{
				"kind": {item.Kind}, "dir": {item.Dir}, "name": {item.ID},
				"backdrop": {"1"}, "scope": {scope}, "v": {backdropVersion(it)},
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
	if a.o.Infos == nil || kind != "video" || q.Get("scope") == "" {
		return false
	}
	load := func() (store.Info, bool) {
		current := a.o.Store.Lumibox()
		it, ok := a.o.Infos.VideoWithBackdrop(current.Libraries, dir, name)
		return it, ok && current.Connection == cfg.Connection && current.Libraries.Has(kind, dir) &&
			hasBackdropSource(it, current) && q.Get("v") == backdropVersion(it)
	}
	it, ok := load()
	if !ok {
		return false
	}
	// 补资料和取图片共享一次等待上限。超时表示仍在准备，不能当成永久缺图。
	ctx, cancel := context.WithTimeout(r.Context(), imageWait)
	defer cancel()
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
	if st.Meta.TMDBKey == "" || st.Lumibox.Connection != it.Connection || !st.Lumibox.Libraries.Has(it.Kind, it.Dir) {
		return
	}
	site := "backdrop-site\x00" + it.Connection + "\x00" + hashAgentKey(st.Meta.TMDBKey)
	if a.filled.resting(site) {
		return
	}
	defer a.o.Infos.Fetching()()
	// 排队时可能已改配另一部作品，或同一剧集的其他季已经取到了横图。
	current, ok := a.o.Infos.VideoWithBackdrop(st.Lumibox.Libraries, it.Dir, it.Name)
	if !ok || !hasBackdropSource(current, st.Lumibox) || backdropVersion(current) != backdropVersion(it) || !checkBackdrop(current) {
		return
	}
	typ, num, _ := strings.Cut(it.SourceID, ":")
	q := url.Values{}
	h := tmdbAuth(st.Meta.TMDBKey, q)
	var item tmdbItem
	err := metaGet(ctx, "GET", tmdbAPI+"/"+typ+"/"+num+"?"+q.Encode(), nil, h, &item)
	if err != nil || strconv.FormatInt(item.ID, 10) != num {
		// 请求进行中时仍要给新打开的页面地址；只在确实失败以后才退避。
		status := metaStatus(err)
		if err != nil && (status == 0 || status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests || status >= 500) {
			// 站点暂不可用时，让同一连接排队的其他卡片一起稍等。
			a.filled.until(site, time.Minute)
		} else {
			a.filled.until(key, imageDown)
		}
		return
	}
	raw := item.result(typ).backdrop
	saved, err := a.o.Infos.Change(it.Kind, it.Dir, it.Name, func(now *store.Info, had bool) ([]store.Person, bool) {
		cfg := a.o.Store.Lumibox()
		if !had || !hasBackdropSource(*now, cfg) || now.Connection != it.Connection ||
			!cfg.Libraries.Has(it.Kind, it.Dir) || backdropVersion(*now) != backdropVersion(it) || !checkBackdrop(*now) {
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
