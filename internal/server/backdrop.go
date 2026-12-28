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

// 首页只给已匹配的作品生成地址，不列子目录、不发网络请求。分季、续看和收藏
// 引用同一部作品时，底层横图缓存和普通封面一样按来源网址共用。
func (a *lb) homeBackdrops(groups ...[]Item) {
	if a.o.Infos == nil {
		return
	}
	cfg := a.o.Store.Lumibox()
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
			it, ok := a.o.Infos.Get(item.Kind, item.Dir, item.ID)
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
	return strings.Join([]string{"backdrop", it.Connection, it.Dir, it.Name, backdropVersion(it)}, "\x00")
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
		it, ok := a.o.Infos.Get(kind, dir, name)
		return it, ok && hasBackdropSource(it, cfg) && q.Get("v") == backdropVersion(it)
	}
	it, ok := load()
	if !ok {
		return false
	}
	// 补资料和取图片共享一次等待上限。超时先显示竖版，后台缓存好，下次再用。
	ctx, cancel := context.WithTimeout(r.Context(), imageWait)
	defer cancel()
	if checkBackdrop(it) {
		old := it
		key := backdropKey(it)
		waitFor(ctx, a.fills.do(key, func() { a.findBackdrop(old, key) }), imageWait)
		it, ok = load()
	}
	if !ok || it.Backdrop == "" {
		return false
	}
	file := store.ImageFile(it.Backdrop)
	if !a.o.Infos.HasImage(file) {
		waitFor(ctx, a.pics.want(it.Backdrop, maxMetaImage, false), imageWait)
	}
	now, ok := load()
	current := a.o.Store.Lumibox()
	return ok && it.Backdrop == now.Backdrop && current.Connection == cfg.Connection &&
		current.Libraries.Has(kind, dir) && a.sendImage(w, file)
}

// 仅按保存的影视编号读一次基础资料，不带片名、网盘路径或演职人员等附加请求。
func (a *lb) findBackdrop(it store.Info, key string) {
	select {
	case a.backdrops <- struct{}{}:
		defer func() { <-a.backdrops }()
	default:
		return
	}
	if a.filled.resting(key) {
		return
	}
	st := a.o.Store.Get()
	if st.Meta.TMDBKey == "" || st.Lumibox.Connection != it.Connection || !st.Lumibox.Libraries.Has(it.Kind, it.Dir) {
		return
	}
	a.filled.until(key, imageDown)
	defer a.o.Infos.Fetching()()
	ctx, cancel := context.WithTimeout(context.Background(), imageTry)
	defer cancel()
	typ, num, _ := strings.Cut(it.SourceID, ":")
	q := url.Values{}
	h := tmdbAuth(st.Meta.TMDBKey, q)
	var item tmdbItem
	err := metaGet(ctx, "GET", tmdbAPI+"/"+typ+"/"+num+"?"+q.Encode(), nil, h, &item)
	if err != nil || strconv.FormatInt(item.ID, 10) != num {
		return
	}
	raw := item.result(typ).backdrop
	a.o.Infos.Change(it.Kind, it.Dir, it.Name, func(now *store.Info, had bool) ([]store.Person, bool) {
		cfg := a.o.Store.Lumibox()
		if !had || !hasBackdropSource(*now, cfg) || now.Connection != it.Connection ||
			!cfg.Libraries.Has(it.Kind, it.Dir) || backdropVersion(*now) != backdropVersion(it) || !checkBackdrop(*now) {
			return nil, false
		}
		now.Backdrop, now.BackdropAt = raw, time.Now().UnixMilli()
		return nil, true
	})
}
