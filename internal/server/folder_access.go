package server

import (
	"context"
	"errors"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 令牌访问 Lumibox 时不会继承网页的空闲锁。Aleph 只认目录响应里的库和时限，
// 从不把动态码或 Passkey 发往网盘。每次读取都以当前登录会话检查，目录缓存不带授权。
type folderSessionKey struct{}
type privateFilesKey struct{}

var (
	errHiddenFolder = errors.New("需要验证身份才能查看已隐藏的文件夹。")
	errVaultLocked  = errors.New("加密库已锁定，请验证身份。")
)

const hiddenIdle = 5 * time.Minute

type folderKey struct {
	session, connection, root string // 空 root 表示隐藏列表，"/" 可以是令牌范围内的加密库
}

type folderGrant struct {
	last time.Time
	idle time.Duration
}
type folderAccess struct {
	auth   *authn
	mu     sync.Mutex
	grants map[folderKey]folderGrant
	// 用于摘要过滤和定位要锁定的库。零时限仅标记已确认的库内公开子目录。
	// 文件和目录的授权仍须核对 Lumibox 的目录响应。
	vaults map[string]map[string]time.Duration
}

func sessionFor(ctx context.Context) string {
	h, _ := ctx.Value(folderSessionKey{}).(string)
	return h
}

func (f *folderAccess) grant(k folderKey, idle time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	if f.grants == nil {
		f.grants = map[folderKey]folderGrant{}
	}
	for key, g := range f.grants {
		if now.Sub(g.last) >= g.idle {
			delete(f.grants, key)
		}
	}
	f.grants[k] = folderGrant{now, idle}
}

func (f *folderAccess) lockSession(h string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k := range f.grants {
		if k.session == h {
			delete(f.grants, k)
		}
	}
}

func (f *folderAccess) lockAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.grants = nil
	f.vaults = nil
}

func (f *folderAccess) check(k folderKey, idle time.Duration, touch bool) bool {
	return f.remaining(k, idle, touch) > 0
}

// 读取设置时只看剩余时间，不续期。检查和续期共用一把锁。
func (f *folderAccess) remaining(k folderKey, idle time.Duration, touch bool) time.Duration {
	if k.session == "" || k.connection == "" {
		return 0
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	g, ok := f.grants[k]
	if !ok || now.Sub(g.last) >= min(idle, g.idle) {
		delete(f.grants, k)
		return 0
	}
	if touch {
		g.last, g.idle = now, idle
		f.grants[k] = g
	}
	return min(idle, g.idle) - now.Sub(g.last)
}

func (f *folderAccess) learn(connection, dir string, v *lumibox.Vault) (time.Duration, error) {
	if v != nil && (v.Path == "" || v.Path != cleanDir(v.Path) || !within(dir, v.Path) || v.LockAfter <= 0 || v.LockAfter > int((1<<63-1)/time.Second)) {
		return 0, errVaultLocked
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if v == nil {
		if _, known := f.vaults[connection][dir]; known {
			f.lockRoot(connection, dir)
		}
		delete(f.vaults[connection], dir)
		// 公开的子挂载不继承父库的锁。只记录实际读过的路径，不推测上级目录。
		if root, _ := f.lookup(connection, dir); root != "" {
			f.vaults[connection][dir] = 0
		}
		return 0, nil
	}
	if f.vaults == nil {
		f.vaults = map[string]map[string]time.Duration{}
	}
	if f.vaults[connection] == nil {
		f.vaults[connection] = map[string]time.Duration{}
	}
	// 挂载可嵌套。更短的命中说明本路径上的旧下级挂载已撤掉。
	// 反过来，子目录没有锁或独立上锁，都不能撤掉上级库对其他目录的保护。
	for at := range f.vaults[connection] {
		if len(at) > len(v.Path) && within(dir, at) {
			f.lockRoot(connection, at)
			delete(f.vaults[connection], at)
		}
	}
	idle := time.Duration(v.LockAfter) * time.Second
	if previous := f.vaults[connection][v.Path]; previous != 0 && previous != idle {
		f.lockRoot(connection, v.Path)
	}
	f.vaults[connection][v.Path] = idle
	return idle, nil
}

// 调用者持有 mu。挂载或自动锁定策略改变后，旧授权不再有效。
func (f *folderAccess) lockRoot(connection, root string) {
	for k := range f.grants {
		if k.connection == connection && k.root == root {
			delete(f.grants, k)
		}
	}
}

func (f *folderAccess) knownVault(connection, dir string) (string, time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lookup(connection, dir)
}

// 调用者持有 mu，和网盘一样按最长命中路径取挂载。
func (f *folderAccess) lookup(connection, dir string) (string, time.Duration) {
	var root string
	var idle time.Duration
	for at, secs := range f.vaults[connection] {
		if len(at) > len(root) && within(dir, at) {
			root, idle = at, secs
		}
	}
	if idle == 0 {
		return "", 0
	}
	return root, idle
}

func hiddenPath(cfg store.Lumibox, file string) bool {
	return slices.ContainsFunc(cfg.Hidden, func(h string) bool { return h != "" && within(file, h) })
}

func publicDirs(cfg store.Lumibox, dirs []string) []string {
	if len(cfg.Hidden) == 0 {
		return dirs
	}
	return slices.DeleteFunc(slices.Clone(dirs), func(s string) bool { return hiddenPath(cfg, s) })
}

func containsHidden(cfg store.Lumibox, dir string) bool {
	return slices.ContainsFunc(cfg.Hidden, func(h string) bool { return within(h, dir) })
}

func (a *lb) hiddenOpen(ctx context.Context, cfg store.Lumibox, touch bool) bool {
	return a.folders.check(folderKey{sessionFor(ctx), cfg.Connection, ""}, hiddenIdle, touch)
}

// 已隐藏的文件夹始终从普通列表、搜索、媒体库和后台任务中排除。只从经过验证的文件浏览入口进入。
func (a *lb) checkHidden(ctx context.Context, cfg store.Lumibox, dir string, touch bool) error {
	if !hiddenPath(cfg, dir) {
		return nil
	}
	if ctx.Value(privateFilesKey{}) == true && a.hiddenOpen(ctx, cfg, touch) {
		return nil
	}
	return errHiddenFolder
}

func (a *lb) checkListing(ctx context.Context, cfg store.Lumibox, dir string, l lumibox.Listing, touch bool) error {
	if err := a.checkHidden(ctx, cfg, dir, touch); err != nil {
		return err
	}
	idle, err := a.folders.learn(cfg.Connection, dir, l.Vault)
	if err != nil {
		return err
	}
	if l.Vault != nil && !a.folders.check(folderKey{sessionFor(ctx), cfg.Connection, l.Vault.Path}, idle, touch) {
		return errVaultLocked
	}
	return nil
}

// 以本次目录实际命中的挂载为准。公开的子挂载不能继承缓存中的上级锁。
func (a *lb) privateWindow(ctx context.Context, cfg store.Lumibox, dir string, v *lumibox.Vault) (time.Duration, time.Duration, error) {
	var idle, left time.Duration
	if v != nil {
		idle = time.Duration(v.LockAfter) * time.Second
		left = a.folders.remaining(folderKey{sessionFor(ctx), cfg.Connection, v.Path}, idle, false)
		if left < time.Millisecond {
			return 0, 0, errVaultLocked
		}
	}
	if hiddenPath(cfg, dir) {
		h := a.folders.remaining(folderKey{sessionFor(ctx), cfg.Connection, ""}, hiddenIdle, false)
		if h < time.Millisecond {
			return 0, 0, errHiddenFolder
		}
		if idle == 0 {
			return hiddenIdle, h, nil
		}
		return min(idle, hiddenIdle), min(left, h), nil
	}
	return idle, left, nil
}

func (a *lb) visibleMedia(ctx context.Context, cfg store.Lumibox, file string) bool {
	if hiddenPath(cfg, file) {
		return false
	}
	root, idle := a.folders.knownVault(cfg.Connection, file)
	return root == "" || a.folders.check(folderKey{sessionFor(ctx), cfg.Connection, root}, idle, false)
}

// 调用者持有 linkMu，已取得的旧页面不能在锁定或删除后写回进度和标记。
func (a *lb) staleMedia(ctx context.Context, dir, name, part string) bool {
	cfg := a.o.Store.Lumibox()
	return !a.visibleMedia(ctx, cfg, path.Join(dir, name)) || !a.visibleMedia(ctx, cfg, store.MediaPart(dir, name, part)) || a.removedMedia(dir, name, part)
}

// 摘要可能来自磁盘（收藏、足迹、旧书签等）。刚重启时即使还没人打开过文件页，
// 也要先取得库目录的锁定状态。一次请求里同一目录只核对一次，包括读取失败时。
func (a *lb) summaryVisible(ctx context.Context, cfg store.Lumibox) func(string, string) bool {
	c := lumibox.New(cfg.URL, cfg.Token)
	type directory struct {
		ok     bool
		mounts map[string]bool
	}
	checked := make(map[string]directory)
	return func(dir, name string) bool {
		full := path.Join(dir, name)
		if !a.visibleMedia(ctx, cfg, full) || cfg.URL == "" || !validName(name) {
			return false
		}
		d, found := checked[dir]
		if !found {
			l, err := a.readListing(ctx, c, dir)
			d.ok = err == nil
			for _, e := range l.Items {
				if e.Mount && e.IsDir {
					if d.mounts == nil {
						d.mounts = map[string]bool{}
					}
					d.mounts[e.Name] = true
				}
			}
			checked[dir] = d
		}
		if !d.ok {
			return false
		}
		if d.mounts[name] {
			_, err := a.readListing(ctx, c, full)
			return err == nil
		}
		return true
	}
}

func (a *lb) filterEntries(cfg store.Lumibox, dir string, items []lumibox.Entry) []lumibox.Entry {
	if len(cfg.Hidden) == 0 {
		return items
	}
	// 缓存和网盘删除复核始终使用未过滤的目录。
	return slices.DeleteFunc(slices.Clone(items), func(e lumibox.Entry) bool { return slices.Contains(cfg.Hidden, path.Join(dir, e.Name)) })
}

// 旧目录不能撤销新学到的锁或把新的空闲时限改回去。策略有差异时重新问网盘。
func (a *lb) cachedAccess(ctx context.Context, cfg store.Lumibox, dir string, v *lumibox.Vault) (bool, error) {
	root, idle := a.folders.knownVault(cfg.Connection, dir)
	if v == nil {
		return root == "", nil
	}
	if root == "" || root != v.Path || int(idle/time.Second) != v.LockAfter {
		return false, nil
	}
	if !a.folders.check(folderKey{sessionFor(ctx), cfg.Connection, root}, idle, false) {
		return true, errVaultLocked
	}
	return true, nil
}

// 缓存只保存未过滤的目录，任何会话包括命中缓存时仍要通过检查。
func (a *lb) readListing(ctx context.Context, c *lumibox.Client, dir string) (lumibox.Listing, error) {
	var empty lumibox.Listing
	cfg := a.o.Store.Lumibox()
	if !c.Matches(cfg.URL, cfg.Token) {
		return empty, errNotFound
	}
	if err := a.checkHidden(ctx, cfg, dir, false); err != nil {
		return empty, err
	}
	key := "list\x00" + c.URL() + "\x00" + dir
	if v, ok := a.cache.get(key); ok {
		l := v.(lumibox.Listing)
		if use, err := a.cachedAccess(ctx, cfg, dir, l.Vault); use {
			if err != nil {
				return empty, err
			}
			return l, nil
		}
	}
	if err := a.acquire(ctx); err != nil {
		return empty, err
	}
	defer a.release()
	started := time.Now()
	l, err := c.Dir(ctx, dir)
	if err != nil {
		return empty, err
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	current := a.o.Store.Lumibox()
	if !c.Matches(current.URL, current.Token) || current.Connection != cfg.Connection || started.Before(a.removals.last) {
		return empty, errNotFound
	}
	if err = a.checkListing(ctx, current, dir, l, false); err != nil {
		return empty, err
	}
	a.cache.put(key, l, listTTL)
	a.observeMedia(current, dir, l.Items, started)
	return l, nil
}

func (a *lb) fileAccess(w http.ResponseWriter, r *http.Request, c *lumibox.Client, dir string) bool {
	ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), privateFilesKey{}, true), 30*time.Second)
	defer cancel()
	_, err := a.readListing(ctx, c, dir)
	if err != nil {
		fail(w, err)
		return false
	}
	return true
}

// 修改父目录不能间接把隐藏目录带到公开位置。恢复显示后再改名、移动或删除。
func (a *lb) editAccess(w http.ResponseWriter, r *http.Request, c *lumibox.Client, p string) bool {
	cfg := a.o.Store.Lumibox()
	ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), privateFilesKey{}, true), 30*time.Second)
	defer cancel()
	l, err := a.readListing(ctx, c, path.Dir(p))
	if err != nil {
		fail(w, err)
		return false
	}
	// 首次访问时可能还不认识挂载点。不能只核对它外面的公开目录。
	root, _ := a.folders.knownVault(cfg.Connection, p)
	if root == p || slices.ContainsFunc(l.Items, func(e lumibox.Entry) bool {
		return e.IsDir && e.Mount && e.Name == path.Base(p)
	}) {
		return a.fileAccess(w, r, c, p)
	}
	return true
}

func folderDenied(err error) bool {
	return errors.Is(err, errHiddenFolder) || errors.Is(err, errVaultLocked)
}

func validFolder(p string) bool {
	return len(p) <= 4096 && p != "" && cleanDir(p) == p && !strings.ContainsAny(p, "\r\n")
}
