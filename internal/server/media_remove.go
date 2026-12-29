package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 通过 Aleph 删除成功时立即清理。外部删除只把正常取得的原始目录当作线索，
// 稍后绕过目录缓存复核，再按单个路径查询。绝不依据合并同名版本后的书架判断。
type mediaListing struct {
	connection, dir string
	items           []lumibox.Entry
	at              time.Time
}

type mediaRemovals struct {
	lists chan mediaListing
	// 以下字段由 linkMu 保护，挡住删除前发出的慢目录请求和仍在补报进度的旧页面。
	connection string
	last       time.Time
	gone       store.MediaPaths
}

func libraryPath(cfg store.Lumibox, dir string) bool {
	if cfg.Connection == "" || !inDriveScope(cfg, dir) || hiddenPath(cfg, dir) {
		return false
	}
	for _, kind := range []string{"video", "comic", "novel"} {
		for _, root := range cfg.Libraries.Of(kind) {
			if root != "" && within(dir, root) {
				return true
			}
		}
	}
	return false
}

// 调用者已经锁定当前连接。即使后台正在慢速复核，也不能让本次翻页或列目录排队。
func (a *lb) observeMedia(cfg store.Lumibox, dir string, items []lumibox.Entry, at time.Time) {
	m := &a.removals
	if items == nil || !libraryPath(cfg, dir) {
		return
	}
	if len(m.gone) > 0 && m.connection == cfg.Connection && !at.Before(m.last) {
		for _, e := range items {
			delete(m.gone, path.Join(dir, e.Name))
		}
	}
	select {
	case m.lists <- mediaListing{cfg.Connection, dir, items, at}:
	default:
	}
}

func (a *lb) removedMedia(dir, name, part string) bool {
	m := &a.removals
	return len(m.gone) > 0 && m.connection == a.o.Store.Lumibox().Connection && m.gone.Matches(dir, name, part)
}

// 调用者持有 linkMu，已核对网盘和连接编号。只删本实例记录，绝不顺手删除网盘上的同名文件或共享封面。
func (a *lb) forgetMedia(cfg store.Lumibox, gone store.MediaPaths) {
	if len(gone) == 0 {
		return
	}
	m := &a.removals
	m.last = time.Now()
	if m.connection != cfg.Connection || len(m.gone) > 4096 || m.gone == nil {
		m.gone = store.MediaPaths{}
		m.connection = cfg.Connection
	}
	var moves []store.Move
	for file := range gone {
		m.gone[file] = true
		moves = append(moves, store.Move{Dir: path.Dir(file), Old: path.Base(file)})
	}
	a.cache.reset()
	a.bookIndexes.reset()
	a.artChecked.reset()
	a.rx.removeMedia(cfg.Connection, gone)
	check := func(err error) {
		if err != nil {
			log.Printf("删除媒体后清理记录失败：%v", err)
		}
	}
	check(a.o.Store.ForgetMedia(cfg.Connection, gone))
	if a.o.Infos != nil {
		check(a.o.Infos.ForgetMedia(cfg.Connection, gone))
	}
	if f := a.foot; f != nil && f.h != nil {
		f.mu.Lock()
		for key := range f.last {
			if x := strings.SplitN(key, "\x00", 4); len(x) == 4 && gone.Matches(x[1], x[2], x[3]) {
				delete(f.last, key)
			}
		}
		f.mu.Unlock()
		check(f.h.ForgetMedia(gone))
	}
	if a.news != nil {
		check(a.news.ForgetMedia(gone))
	}
	if a.onRemove != nil {
		check(a.onRemove(workMoves(cfg.Libraries, moves)))
	}
}

func (a *lb) mediaFiles(cfg store.Lumibox) store.MediaPaths {
	files := a.o.Store.MediaFiles(cfg.Connection)
	if f := a.foot; f != nil && f.h != nil {
		_, works, _ := f.h.View()
		for _, w := range works {
			files[path.Join(w.Dir, w.Name)] = true
		}
	}
	if a.o.Infos != nil {
		for _, kind := range []string{"video", "comic", "novel"} {
			for _, dir := range cfg.Libraries.Of(kind) {
				for _, it := range a.o.Infos.In(dir) {
					if it.Connection == "" || it.Connection == cfg.Connection {
						files[path.Join(dir, it.Name)] = true
					}
				}
			}
		}
	}
	a.rx.mu.Lock()
	for _, j := range a.rx.jobs {
		if j.connection == cfg.Connection {
			files[j.file] = true
		}
	}
	a.rx.mu.Unlock()
	return files
}

// 上级文件夹消失时清理整个子树；只缺一集时不能清掉整部作品。
func missingFrom(l mediaListing, files store.MediaPaths) store.MediaPaths {
	absent := store.MediaPaths{}
	if l.items == nil {
		return absent
	}
	prefix := strings.TrimSuffix(l.dir, "/") + "/"
	for file := range files {
		if rel, ok := strings.CutPrefix(file, prefix); ok && rel != "" {
			name, _, _ := strings.Cut(rel, "/")
			absent[prefix+name] = true
		}
	}
	for _, e := range l.items {
		delete(absent, prefix+e.Name)
	}
	return absent
}

func (a *lb) confirmMissing(ctx context.Context, cfg store.Lumibox, dir string, suspects store.MediaPaths) {
	if len(suspects) == 0 || !libraryPath(cfg, dir) {
		return
	}
	// 一次最多用一个上游位置，忙时留给下一轮。
	select {
	case a.slots <- struct{}{}:
		defer a.release()
	default:
		return
	}
	c := lumibox.New(cfg.URL, cfg.Token)
	started := time.Now()
	parent, err := c.Stat(ctx, dir)
	if err != nil || !parent.IsDir {
		return // 目录、挂载或单项查询接口不可用
	}
	fresh, err := c.FreshDir(ctx, dir)
	if err != nil || fresh.Items == nil {
		return
	}
	gone := store.MediaPaths{}
	for file := range missingFrom(mediaListing{dir: dir, items: fresh.Items}, suspects) {
		if !suspects[file] || libUnder(cfg.Libraries, file) || !inDriveScope(cfg, file) || slices.Contains(cfg.Scopes, file) || a.renaming(file) {
			continue
		}
		_, err := c.Stat(ctx, file)
		var remote *lumibox.Error
		if errors.As(err, &remote) && remote.Status == http.StatusNotFound && remote.Code == "not_found" {
			gone[file] = true
		}
	}
	if len(gone) == 0 || ctx.Err() != nil {
		return
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	current := a.o.Store.Lumibox()
	if started.Before(a.removals.last) || !a.currentConnection(c, cfg.Connection) || !libraryPath(current, dir) {
		return
	}
	for file := range gone {
		if libUnder(current.Libraries, file) || slices.Contains(current.Scopes, file) || a.renaming(file) {
			delete(gone, file)
		}
	}
	a.forgetMedia(current, gone)
}

// 已浏览的目录优先。无人打开媒体页时，轮流抽查有记录的目录，不递归遍历网盘。
func (a *lb) removalLoop(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	type suspect struct {
		connection string
		at         time.Time
		files      store.MediaPaths
	}
	pending := map[string]suspect{}
	var nextScan time.Time
	cursor := ""
	observe := func(l mediaListing, files store.MediaPaths) {
		absent := missingFrom(l, files)
		if len(absent) == 0 {
			delete(pending, l.dir)
			return
		}
		old := pending[l.dir]
		if old.connection == l.connection && old.at.Before(l.at) {
			l.at = old.at
		}
		pending[l.dir] = suspect{l.connection, l.at, absent}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case l := <-a.removals.lists:
			cfg := a.o.Store.Lumibox()
			if cfg.Connection == l.connection && libraryPath(cfg, l.dir) {
				observe(l, a.mediaFiles(cfg))
			}
		case now := <-tick.C:
			cfg := a.o.Store.Lumibox()
			for dir, check := range pending {
				if now.Sub(check.at) < time.Minute {
					continue
				}
				delete(pending, dir)
				if check.connection == cfg.Connection {
					child, cancel := context.WithTimeout(ctx, 25*time.Second)
					a.confirmMissing(child, cfg, dir, check.files)
					cancel()
					break
				}
			}
			if now.Before(nextScan) || cfg.Connection == "" {
				continue
			}
			nextScan = now.Add(5 * time.Minute)
			files := a.mediaFiles(cfg)
			var first, next string
			for file := range files {
				for dir := path.Dir(file); dir != "." && libraryPath(cfg, dir); dir = path.Dir(dir) {
					if first == "" || dir < first {
						first = dir
					}
					if dir > cursor && (next == "" || dir < next) {
						next = dir
					}
					if dir == "/" {
						break
					}
				}
			}
			if next == "" {
				next = first
			}
			if next != "" {
				cursor = next
				child, cancel := context.WithTimeout(ctx, 15*time.Second)
				items, err := lumibox.New(cfg.URL, cfg.Token).List(child, next)
				cancel()
				if err == nil && items != nil {
					observe(mediaListing{cfg.Connection, next, items, now}, files)
				}
			}
		}
	}
}
