package server

import (
	"bytes"
	"context"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// fanartLoop 只处理当前视频库里已匹配的作品，不遍历网盘、不按文件名联网搜索。
// 同一时间只补一部。无需打开首页，也不把网盘写操作挂在读图片的 GET 请求上。
func (a *lb) fanartLoop(ctx context.Context) {
	if a.o.Infos == nil {
		return
	}
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			a.backfillFanart(ctx, time.Second)
			timer.Reset(6 * time.Hour)
		}
	}
}

func (a *lb) backfillFanart(ctx context.Context, pause time.Duration) {
	cfg := a.o.Store.Lumibox()
	if cfg.URL == "" || cfg.Connection == "" || cfg.ReadOnly || a.o.Infos == nil {
		return
	}
	for _, dir := range cfg.Libraries.Video {
		if !resourceDirAllowed(cfg, dir) {
			continue
		}
		for _, it := range a.o.Infos.In(dir) {
			if !hasBackdropSource(it, cfg) || wroteKind(it, "fanart") || !validFanartName(it.Name) || episodeEntryName(it.Name) {
				continue
			}
			current := a.o.Store.Lumibox()
			if ctx.Err() != nil || current.Connection != cfg.Connection || current.ReadOnly {
				return
			}
			if !current.Libraries.Has("video", dir) || !resourceDirAllowed(current, dir) {
				break
			}
			// 同剧其他季可能已有图或刚查过。明确缺图的作品不反复列网盘目录。
			now, ok := a.o.Infos.VideoWithBackdrop(backdropLibraries(current), dir, it.Name)
			if !ok || !hasBackdropSource(now, current) || wroteKind(now, "fanart") ||
				now.Backdrop == "" && (!checkBackdrop(now) || a.filled.resting(backdropKey(now)) || a.o.Store.Get().Meta.TMDBKey == "") {
				continue
			}
			// 已经有横图或目录暂时不适合写入时，一天内不重复列目录。改选作品或切换连接立即失效。
			checkKey := current.Connection + "\x00" + path.Join(dir, now.Name) + "\x00" + backdropVersion(now)
			if _, checked := a.artChecked.get(checkKey); checked {
				continue
			}
			c, cancel := context.WithTimeout(ctx, time.Minute)
			t, err := a.lookupIn(c, current, "video", dir, it.Name)
			if err == nil {
				if result := a.writeFanart(c, t, now, true); result == nil && c.Err() == nil {
					a.artChecked.put(checkKey, true, 24*time.Hour)
				}
			}
			cancel()
			select {
			case <-ctx.Done():
				return
			case <-time.After(pause):
			}
		}
	}
}

// fanartTarget 防止目录里的多部电影共用同一张图，也不往没有视频的旧目录写入。
// 整剧只写在剧目录，独立入库的一季可以写在该季的目录。
func (a *lb) fanartTarget(ctx context.Context, t target, entries []lumibox.Entry, series bool) bool {
	if !t.e.IsDir {
		return !series && playable(t.e) && !fanartConflict(entries, t.e) &&
			slices.ContainsFunc(entries, func(e lumibox.Entry) bool { return !e.IsDir && e.Name == t.e.Name })
	}
	var movie string
	for _, e := range entries {
		if !playable(e) {
			continue
		}
		if series {
			return true
		}
		// 同一电影的不同格式和清晰度可以共用一张图。
		stem, _ := splitExt(e.Name)
		base := versionRe.ReplaceAllString(stem, "")
		if base == "" || movie != "" && movie != base {
			return false
		}
		movie = base
	}
	if !series {
		return movie != ""
	}
	for _, e := range entries {
		if _, season := names.ReadSeasonFolder(e.Name); e.IsDir && season && validName(e.Name) {
			items, err := a.list(ctx, t.c, path.Join(t.full, e.Name))
			if err == nil && slices.ContainsFunc(items, playable) {
				return true
			}
		}
	}
	return false
}

// writeFanart 只新建横图。旧片补图和新片写资料共用这里，既不重写海报、NFO，
// 也不根据别人放在网盘里的链接或编号访问第三方。返回 nil 表示没有要写的横图。
func (a *lb) writeFanart(ctx context.Context, t target, it store.Info, kept bool) *fileState {
	if a.o.Infos == nil || t.kind != "video" || it.Source != "tmdb" || !tmdbIDRe.MatchString(it.SourceID) ||
		t.c == nil || t.dir != it.Dir || t.e.Name != it.Name || !validFanartName(t.e.Name) ||
		t.full != path.Join(t.dir, t.e.Name) || episodeEntryName(t.e.Name) || wroteKind(it, "fanart") {
		return nil
	}
	series := strings.HasPrefix(it.SourceID, "tv:")
	if !t.e.IsDir && (series || !playable(t.e)) {
		return nil
	}
	into, prefix := t.dir, ""
	if t.e.IsDir {
		into, prefix = t.full, t.e.Name+"/"
	}
	key := it.Connection + "\x00" + path.Join(into, fanartName(t.e, "image/jpeg"))
	if _, busy := a.artWrites.LoadOrStore(key, struct{}{}); busy {
		return nil
	}
	defer a.artWrites.Delete(key)
	// 网盘权限、作品和对应的资料都可能在等待取图时变化。
	current := func() (store.Info, bool) {
		cfg := a.o.Store.Lumibox()
		if ctx.Err() != nil || !t.c.Matches(cfg.URL, cfg.Token) || !hasBackdropSource(it, cfg) || !resourceDirAllowed(cfg, t.dir) || a.renaming(t.full) {
			return store.Info{}, false
		}
		if !kept {
			// 只有刚核对过下载计划的整理流程允许写入未设为视频库的目标目录。
			_, selected := a.o.Infos.Get(it.Kind, it.Dir, it.Name)
			return it, !selected
		}
		now, ok := a.o.Infos.VideoWithBackdrop(backdropLibraries(cfg), t.dir, t.e.Name)
		return now, ok && cfg.Libraries.Has("video", t.dir) && hasBackdropSource(now, cfg) &&
			backdropVersion(now) == backdropVersion(it) && !wroteKind(now, "fanart")
	}
	now, ok := current()
	if !ok || now.Backdrop == "" && (!checkBackdrop(now) || a.o.Store.Get().Meta.TMDBKey == "") {
		return nil
	}
	result := &fileState{Kind: "fanart", State: fileFailed}
	// 先看网盘有没有图，防止已经配好剧照的作品重复访问资料站。
	b := beside{a: a, c: t.c, into: into}
	list, err := a.list(ctx, t.c, into)
	if err != nil {
		return result
	}
	if _, exists := findFanart(list, t.e); exists || !a.fanartTarget(ctx, t, list, series) {
		return nil
	}
	defer a.o.Infos.Fetching()()
	if now.Backdrop == "" {
		if kept {
			old, key := now, backdropKey(now)
			waitFor(ctx, a.fills.do(key, func() { a.findBackdrop(old, key) }), imageTry)
		} else {
			// 只有下载计划、没有片库记录时，仅读取横图，不写入新的作品资料。
			it.Backdrop, ok = a.lookupBackdrop(ctx, it, a.o.Store.Get().Meta.TMDBKey)
			if !ok {
				return result
			}
		}
		now, ok = current()
		if !ok || now.Backdrop == "" {
			return nil
		}
	}
	waitFor(ctx, a.pics.want(now.Backdrop, maxMetaImage, false), imageTry)
	body, err := a.o.Infos.ReadImage(store.ImageFile(now.Backdrop))
	if err != nil || len(body) > maxMetaImage || imageType(body) == "" {
		return result
	}
	name := fanartName(t.e, imageType(body))
	if name == "" {
		result.State = fileUnsupported
		return result
	}
	result.Name = prefix + name
	// 写前绕过两层目录缓存。即使列目录后又有人上传了同名文件，也只发不覆盖的 Upload。
	if err = b.do(ctx, func() error {
		if final, ok := current(); !ok || final.Backdrop != now.Backdrop {
			return errDownloadStale
		}
		var e error
		b.list, e = t.c.FreshDir(ctx, into)
		return e
	}); err != nil {
		return result
	}
	if _, exists := findFanart(b.list.Items, t.e); exists || !a.fanartTarget(ctx, t, b.list.Items, series) {
		return nil
	}
	if !b.list.Write {
		result.State = fileReadOnly
		return result
	}
	err = b.do(ctx, func() error {
		if final, ok := current(); !ok || final.Backdrop != now.Backdrop {
			return errDownloadStale
		}
		return t.c.Upload(ctx, into, name, bytes.NewReader(body), int64(len(body)))
	})
	if err != nil {
		result.State = refused(err, fileReadOnly)
		return result
	}
	result.State = fileSaved
	if kept {
		a.noteWritten(it, "fanart", result.Name, body)
	}
	a.cache.drop("list\x00" + t.c.URL() + "\x00" + into)
	return result
}
