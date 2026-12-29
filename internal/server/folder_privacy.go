package server

import (
	"context"
	"errors"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/auth"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

type folderRequest struct {
	Action     string        `json:"action"`
	Path       string        `json:"path"`
	Code       string        `json:"code"`
	Credential *credentialIn `json:"credential"`
}

func (in folderRequest) purpose(cfg store.Lumibox, h string) string {
	return strings.Join([]string{h, cfg.Connection, in.Action, in.Path}, "\x00")
}

func (in folderRequest) valid(cfg store.Lumibox) bool {
	if cfg.Connection == "" || cfg.URL == "" {
		return false
	}
	switch in.Action {
	case "hidden":
		return in.Path == ""
	case "hide":
		return validFolder(in.Path) && in.Path != "/" && in.Path != cfg.Root() && inDriveScope(cfg, in.Path)
	case "vault":
		return validFolder(in.Path) && inDriveScope(cfg, in.Path)
	}
	return false
}

func (a *lb) beginFolderProof(w http.ResponseWriter, r *http.Request) {
	cfg := a.o.Store.Lumibox()
	var in folderRequest
	if !readJSON(w, r, &in) {
		return
	}
	if !in.valid(cfg) {
		writeErr(w, 400, "bad_path", "目录不对。")
		return
	}
	au := a.folders.auth
	id, c := au.newTicket()
	writeJSON(w, 200, map[string]any{"ceremony": id, "options": map[string]any{
		"challenge": auth.B64.EncodeToString(au.scopedChallenge(c, in.purpose(cfg, sessionHash(r)))),
		"rpId":      au.expect(r, nil).RPID, "userVerification": "required", "timeout": int(ceremonyTTL.Milliseconds()),
	}})
}

// 不赋予改登录方式、令牌等操作的一般验证权限，也不继承刚登录或改设置时的权限。
func (au *authn) verifyFolderProof(w http.ResponseWriter, r *http.Request, in folderRequest, cfg store.Lumibox) bool {
	au.check.Lock()
	defer au.check.Unlock()
	if au.throttled(w, &au.steps) {
		return false
	}
	var use func(*store.Auth)
	var ok bool
	if in.Credential != nil && in.Code == "" {
		use, ok = au.passkeyProof(r, *in.Credential, in.purpose(cfg, sessionHash(r)))
		au.attempt(&au.steps, ok)
		if !ok {
			writeErr(w, 403, "bad_passkey", "通行密钥验证失败。")
			return false
		}
	} else {
		var recovery bool
		use, recovery, ok = second(au.o.Store.Get().Auth, in.Code, time.Now())
		ok = ok && !recovery && in.Credential == nil
		au.attempt(&au.steps, ok)
		if !ok {
			writeErr(w, 403, "bad_code", "动态码不对。")
			return false
		}
	}
	if err := au.o.Store.UpdateChecked(func(st *store.State) error {
		if st.Lumibox.Connection != cfg.Connection {
			return errDownloadStale
		}
		use(&st.Auth)
		return nil
	}); err != nil {
		if errors.Is(err, errDownloadStale) {
			handFail(w, err)
		} else {
			writeErr(w, 500, "save_failed", "保存失败。")
		}
		return false
	}
	return true
}

func (a *lb) unlockFolder(w http.ResponseWriter, r *http.Request) {
	var in folderRequest
	if !readJSON(w, r, &in) {
		return
	}
	cfg := a.o.Store.Lumibox()
	if !in.valid(cfg) {
		writeErr(w, 400, "bad_path", "目录不对。")
		return
	}
	h := sessionHash(r)
	if !a.folders.auth.verifyFolderProof(w, r, in, cfg) {
		return
	}
	root, idle := "", hiddenIdle
	c := lumibox.New(cfg.URL, cfg.Token)
	ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), privateFilesKey{}, true), 30*time.Second)
	defer cancel()
	if in.Action == "vault" {
		if err := a.checkHidden(ctx, cfg, in.Path, false); err != nil {
			fail(w, err)
			return
		}
		// 目录可能刚改为另一个挂载，必须重新读取，不接受浏览器上报的库或时间。
		l, err := c.Dir(ctx, in.Path)
		if err != nil {
			fail(w, err)
			return
		}
		idle, err = a.folders.learn(cfg.Connection, in.Path, l.Vault)
		if err != nil {
			fail(w, err)
			return
		}
		if l.Vault == nil {
			writeErr(w, 409, "folder_changed", "目录已更改，请刷新。")
			return
		}
		root = l.Vault.Path
	}
	if in.Action == "hide" {
		parent, err := a.readListing(ctx, c, path.Dir(in.Path))
		if err != nil {
			fail(w, err)
			return
		}
		if !slices.ContainsFunc(parent.Items, func(e lumibox.Entry) bool { return e.IsDir && e.Name == path.Base(in.Path) }) {
			writeErr(w, 404, "not_found", "没有这个目录。")
			return
		}
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if _, ok := a.o.Store.SessionID(h); !ok || !a.currentConnection(c, cfg.Connection) {
		handFail(w, errDownloadStale)
		return
	}
	if in.Action == "hide" {
		a.changeHidden(w, cfg, in.Path, true, h)
		return
	}
	a.folders.grant(folderKey{h, cfg.Connection, root}, idle)
	writeJSON(w, 200, map[string]any{"ok": true, "seconds": int(idle / time.Second)})
}

func (a *lb) changeHidden(w http.ResponseWriter, cfg store.Lumibox, dir string, hide bool, session string) {
	tooMany := errors.New("已隐藏的文件夹太多")
	err := a.o.Store.UpdateChecked(func(st *store.State) error {
		if st.Lumibox.Connection != cfg.Connection || !inDriveScope(st.Lumibox, dir) {
			return errDownloadStale
		}
		l := &st.Lumibox
		if hide {
			if slices.Contains(l.Hidden, dir) {
				return nil
			}
			if len(l.Hidden) >= 500 {
				return tooMany
			}
			l.Hidden = append(l.Hidden, dir)
			slices.Sort(l.Hidden)
		} else {
			l.Hidden = slices.DeleteFunc(l.Hidden, func(s string) bool { return s == dir })
		}
		return nil
	})
	if errors.Is(err, tooMany) {
		writeErr(w, 409, "hidden_limit", "最多隐藏 500 个文件夹。")
		return
	}
	if errors.Is(err, errDownloadStale) {
		handFail(w, err)
		return
	}
	if err != nil {
		writeErr(w, 500, "save_failed", "保存失败。")
		return
	}
	a.cache.reset()
	if hide {
		// 其他设备若已打开隐藏列表，下次也必须重新验证。
		a.folders.mu.Lock()
		for k := range a.folders.grants {
			if k.connection == cfg.Connection && k.root == "" && k.session != session {
				delete(a.folders.grants, k)
			}
		}
		a.folders.mu.Unlock()
		a.rx.removeMedia(cfg.Connection, store.MediaPaths{dir: true})
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// 设置页只需要开关状态。播放器按已打开的文件复查会话，不续期。
func (a *lb) hiddenStatus(w http.ResponseWriter, r *http.Request) {
	cfg := a.o.Store.Lumibox()
	if dir := r.URL.Query().Get("path"); dir != "" {
		if !validFolder(dir) || !inDriveScope(cfg, dir) {
			writeErr(w, 400, "bad_path", "目录不对。")
			return
		}
		if cfg.URL == "" {
			if a.demo() {
				writeJSON(w, 200, map[string]int64{"remaining_ms": 0, "seconds": 0})
			} else {
				fail(w, errNotFound)
			}
			return
		}
		var v *lumibox.Vault
		if root, idle := a.folders.knownVault(cfg.Connection, dir); root != "" {
			v = &lumibox.Vault{Path: root, LockAfter: int(idle.Seconds())}
		} else {
			// 重启或更换网盘后没有已知挂载，不等于目录公开。优先使用刚播放时的目录缓存。
			ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), privateFilesKey{}, true), 8*time.Second)
			defer cancel()
			l, err := a.readListing(ctx, lumibox.New(cfg.URL, cfg.Token), dir)
			if err != nil {
				fail(w, err)
				return
			}
			v = l.Vault
		}
		idle, left, err := a.privateWindow(r.Context(), cfg, dir, v)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]int64{"remaining_ms": left.Milliseconds(), "seconds": int64(idle.Seconds())})
		return
	}
	left := a.folders.remaining(folderKey{sessionHash(r), cfg.Connection, ""}, hiddenIdle, false)
	writeJSON(w, 200, map[string]int64{"remaining_ms": left.Milliseconds()})
}

func (a *lb) hiddenFolders(w http.ResponseWriter, r *http.Request) {
	cfg := a.o.Store.Lumibox()
	if !a.hiddenOpen(r.Context(), cfg, false) {
		fail(w, errHiddenFolder)
		return
	}
	// 重启后可能还不知道哪些父目录属于加密库。先按父目录去重检查，
	// 再按本次会话筛选，不能仅凭打开隐藏开关就透露库内路径。
	ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), privateFilesKey{}, true), 10*time.Second)
	defer cancel()
	c := lumibox.New(cfg.URL, cfg.Token)
	type access struct {
		ok    bool
		vault *lumibox.Vault
	}
	parents := make(map[string]access)
	for _, h := range cfg.Hidden {
		dir := path.Dir(h)
		if _, ok := parents[dir]; ok || !inDriveScope(cfg, h) {
			continue
		}
		l, err := a.readListing(ctx, c, dir)
		parents[dir] = access{err == nil, l.Vault}
	}
	remaining := a.folders.remaining(folderKey{sessionFor(ctx), cfg.Connection, ""}, hiddenIdle, false)
	if !a.currentConnection(c, cfg.Connection) || remaining < time.Millisecond {
		fail(w, errHiddenFolder)
		return
	}
	items := []string{}
	var recheck time.Duration
	unavailable := false
	for _, h := range cfg.Hidden {
		if !inDriveScope(cfg, h) {
			continue
		}
		dir := path.Dir(h)
		if !parents[dir].ok {
			unavailable = true
			continue
		}
		if v := parents[dir].vault; v != nil {
			_, left, err := a.privateWindow(ctx, cfg, dir, v)
			if err != nil {
				unavailable = true
				continue
			}
			if recheck == 0 || recheck > left {
				recheck = left
			}
		}
		items = append(items, h)
	}
	writeJSON(w, 200, map[string]any{
		"items": items, "unavailable": unavailable, "recheck_ms": recheck.Milliseconds(),
		"seconds": int(hiddenIdle.Seconds()), "remaining_ms": remaining.Milliseconds(),
	})
}

func (a *lb) restoreFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	cfg := a.o.Store.Lumibox()
	if !a.hiddenOpen(r.Context(), cfg, false) {
		fail(w, errHiddenFolder)
		return
	}
	if !inDriveScope(cfg, in.Path) || !slices.Contains(cfg.Hidden, in.Path) {
		writeErr(w, 404, "not_found", "没有这个目录。")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), privateFilesKey{}, true), 30*time.Second)
	defer cancel()
	dir := path.Dir(in.Path)
	c := lumibox.New(cfg.URL, cfg.Token)
	l, err := a.readListing(ctx, c, dir)
	if err != nil {
		fail(w, err)
		return
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if !a.currentConnection(c, cfg.Connection) || !a.hiddenOpen(ctx, cfg, true) {
		fail(w, errHiddenFolder)
		return
	}
	if _, _, err := a.privateWindow(ctx, cfg, dir, l.Vault); err != nil {
		fail(w, err)
		return
	}
	a.changeHidden(w, cfg, in.Path, false, "")
}

func (a *lb) lockFolders(w http.ResponseWriter, r *http.Request) {
	h := sessionHash(r)
	var in struct {
		Path   string `json:"path"`
		Hidden bool   `json:"hidden"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	cfg := a.o.Store.Lumibox()
	if in.Hidden || in.Path != "" {
		root, _ := a.folders.knownVault(cfg.Connection, in.Path)
		a.folders.mu.Lock()
		if in.Hidden {
			delete(a.folders.grants, folderKey{h, cfg.Connection, ""})
		}
		if root != "" {
			delete(a.folders.grants, folderKey{h, cfg.Connection, root})
		}
		a.folders.mu.Unlock()
	} else {
		a.folders.lockSession(h)
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// 只有前台交互才续期，缩略图、后台转换和轮询不会让页面永不锁定。
func (a *lb) touchFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	cfg := a.o.Store.Lumibox()
	if in.Path == "" {
		if !a.hiddenOpen(r.Context(), cfg, true) {
			fail(w, errHiddenFolder)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if !validFolder(in.Path) {
		writeErr(w, 400, "bad_path", "目录不对。")
		return
	}
	ctx := context.WithValue(r.Context(), privateFilesKey{}, true)
	if err := a.checkHidden(ctx, cfg, in.Path, true); err != nil {
		fail(w, err)
		return
	}
	root, idle := a.folders.knownVault(cfg.Connection, in.Path)
	if root != "" && !a.folders.check(folderKey{sessionHash(r), cfg.Connection, root}, idle, true) {
		fail(w, errVaultLocked)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
