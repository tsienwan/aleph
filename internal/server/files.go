package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 文件页：浏览、下载、上传、新建文件夹、改名、删除。能看到哪些目录、能不能写，都由 Lumibox 按令牌判定，
// Aleph 只是带着令牌转发。下载的内容一律当作附件发给浏览器，不在 Aleph 的页面里打开：
// 网盘里的文件不可信，在自己的站点里显示一个 html 或 svg 就等于让它以 Aleph 的身份运行。

// fileEntry 是文件页里的一行。
type fileEntry struct {
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	Mtime       int64  `json:"mtime"`
	IsDir       bool   `json:"is_dir"`
	Hidden      bool   `json:"hidden,omitempty"`       // 本级直接隐藏的文件夹，临时显示时仍保留标记
	Thumb       string `json:"thumb,omitempty"`        // 图片才有：缩略图的地址
	PlaybackKey string `json:"playback_key,omitempty"` // 把本地续播点限定在这一连接、这一个文件版本
}

// client 返回到 Lumibox 的客户端；还没连接时写好响应并返回 nil。
func (a *lb) client(w http.ResponseWriter) *lumibox.Client {
	_, c := a.connection(w)
	return c
}

// connection 从同一份设置取得客户端和连接编号，耗时操作用编号识别中途切走又切回的情况。
func (a *lb) connection(w http.ResponseWriter) (string, *lumibox.Client) {
	cfg := a.o.Store.Lumibox()
	if cfg.URL == "" {
		writeErr(w, http.StatusConflict, "not_connected", "还没有连接 Lumibox。")
		return "", nil
	}
	return cfg.Connection, lumibox.New(cfg.URL, cfg.Token)
}

func (a *lb) currentConnection(c *lumibox.Client, id string) bool {
	cfg := a.o.Store.Lumibox()
	return id != "" && id == cfg.Connection && c.Matches(cfg.URL, cfg.Token)
}

// files 列出一个目录。不给路径时从令牌限定的目录开始。
func (a *lb) files(w http.ResponseWriter, r *http.Request) {
	cfg := a.o.Store.Lumibox()
	if cfg.URL == "" {
		writeJSON(w, http.StatusOK, map[string]any{"state": "disconnected", "path": "/", "root": "/", "write": false, "items": []fileEntry{}})
		return
	}
	asked := r.URL.Query().Get("path")
	dir := cfg.Root()
	if asked != "" {
		if dir = cleanDir(asked); dir == "" {
			writeErr(w, http.StatusBadRequest, "bad_path", "目录要写成以 / 开头的路径。")
			return
		}
	}
	if r.URL.Query().Has("drive") && !creatorDirectory(cfg, r.URL.Query().Get("drive"), dir) {
		materialChanged(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	list := func() (lumibox.Listing, error) {
		if err := a.acquire(ctx); err != nil {
			return lumibox.Listing{}, err
		}
		defer a.release()
		return lumibox.New(cfg.URL, cfg.Token).Dir(ctx, dir)
	}
	if !r.URL.Query().Has("drive") {
		ctx = context.WithValue(ctx, privateFilesKey{}, true)
	}
	if err := a.checkHidden(ctx, cfg, dir, false); err != nil {
		fail(w, err)
		return
	}
	started := time.Now()
	l, err := list()
	switch {
	case err != nil && asked == "": // 令牌能进的目录可能在 Lumibox 里改过了
		if cfg = a.relearn(ctx, cfg); cfg.Root() != dir {
			dir = cfg.Root()
			l, err = list()
		}
	case err == nil && l.Write && cfg.ReadOnly, // 令牌原来是只读的，后来放开了
		err == nil && !l.Write && !cfg.ReadOnly && dir != "/": // 也可能是后来改成只读的。最外层本来就常常不能写，不为它多问一次
		cfg = a.relearn(ctx, cfg)
	}
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			fail(w, err)
		}
		return
	}
	a.linkMu.Lock()
	current := a.o.Store.Lumibox()
	if cfg.Connection != current.Connection || started.Before(a.removals.last) {
		a.linkMu.Unlock()
		handFail(w, errDownloadStale)
		return
	}
	cfg = current
	if err = a.checkListing(ctx, cfg, dir, l, !r.URL.Query().Has("passive")); err != nil {
		a.linkMu.Unlock()
		fail(w, err)
		return
	}
	a.observeMedia(cfg, dir, l.Items, started)
	a.cache.put("list\x00"+cfg.URL+"\x00"+dir, l, listTTL)
	a.linkMu.Unlock()
	idle, left, err := a.privateWindow(ctx, cfg, dir, l.Vault)
	if err != nil {
		fail(w, err)
		return
	}
	// 只有文件浏览器主动请求、且当前会话仍有授权时才展示。选目录、导入、检索
	// 和后台任务不继承这个开关。不要改动与其他会话共用的原始目录缓存。
	var showFor time.Duration
	if r.URL.Query().Get("view") == "browser" && !r.URL.Query().Has("drive") {
		showFor = a.folders.remaining(folderKey{sessionFor(ctx), cfg.Connection, ""}, hiddenIdle, false)
	}
	hidden := make(map[string]bool)
	for _, p := range cfg.Hidden {
		if path.Dir(p) == dir {
			hidden[path.Base(p)] = true
		}
	}
	items := make([]fileEntry, 0, len(l.Items))
	for _, e := range l.Items {
		marked := hidden[e.Name]
		if marked && (showFor < time.Millisecond || !e.IsDir) {
			continue
		}
		it := fileEntry{Name: e.Name, Size: e.Size, Mtime: e.Mtime, IsDir: e.IsDir, Hidden: marked}
		if _, ext := splitExt(e.Name); !e.IsDir && imageExt[ext] {
			it.Thumb = "/api/v1/files/thumb?" + url.Values{"path": {path.Join(dir, e.Name)}, "v": {version(e)}}.Encode()
		} else if !e.IsDir && videoExt[ext] && cfg.Connection != "" {
			it.PlaybackKey = jobID(videoKey(cfg.Connection, path.Join(dir, e.Name), e.Size, e.Mtime))
		}
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		return naturalLess(strings.ToLower(items[i].Name), strings.ToLower(items[j].Name))
	})
	// 不能写有两种：令牌是只读的，或者只是这一个目录不能写（比如放着各个存储的最外层）
	writeBig(w, r, map[string]any{
		"state": "ok", "path": dir, "root": cfg.Root(), "items": items,
		"write": l.Write && !cfg.ReadOnly, "read_only": cfg.ReadOnly,
		"private_seconds": int(idle.Seconds()), "private_ms": left.Milliseconds(), "vault": l.Vault != nil, "hidden": hiddenPath(cfg, dir),
		"hidden_ms": showFor.Milliseconds(), "hidden_seconds": int(hiddenIdle.Seconds()),
	})
}

// relearn 重新问一次令牌的信息，返回最新的。令牌的权限和能进的目录都能在 Lumibox 里改，存着的那份可能已经旧了。
func (a *lb) relearn(ctx context.Context, cfg store.Lumibox) store.Lumibox {
	info, err := lumibox.New(cfg.URL, cfg.Token).Token(ctx)
	if err != nil {
		return cfg
	}
	return a.learned(cfg, info)
}

// learned 把刚问到的令牌信息和存着的对一遍，不一样就存下来。
func (a *lb) learned(cfg store.Lumibox, info lumibox.TokenInfo) store.Lumibox {
	now := cfg
	now.User, now.Scopes, now.ReadOnly = info.User.Name, info.Paths, info.ReadOnly
	moved := !slices.Equal(now.Scopes, cfg.Scopes)
	if !moved && now.User == cfg.User && now.ReadOnly == cfg.ReadOnly {
		return cfg
	}
	err := a.o.Store.Update(func(st *store.State) {
		if st.Lumibox.URL == cfg.URL && st.Lumibox.Token == cfg.Token { // 问的时候可能已经换了一个令牌
			st.Lumibox.User, st.Lumibox.Scopes, st.Lumibox.ReadOnly = now.User, now.Scopes, now.ReadOnly
		}
	})
	if err == nil && (moved || cfg.User != now.User) {
		a.folders.lockAll()
		a.cache.reset()
	}
	return now
}

// filePath 取出并整理请求里的文件路径；不对时写好响应并返回空。
func filePath(w http.ResponseWriter, r *http.Request, key string) string {
	p := cleanDir(r.URL.Query().Get(key))
	if p == "" {
		writeErr(w, http.StatusBadRequest, "bad_path", "目录要写成以 / 开头的路径。")
	}
	return p
}

// fileThumb 转发一张图片的缩略图。
func (a *lb) fileThumb(w http.ResponseWriter, r *http.Request) {
	c := a.client(w)
	p := cleanDir(r.URL.Query().Get("path"))
	if c == nil || p == "" {
		if c != nil {
			http.NotFound(w, r)
		}
		return
	}
	if q := r.URL.Query(); q.Has("drive") {
		cfg := a.o.Store.Lumibox()
		if !creatorDirectory(cfg, q.Get("drive"), p) || !c.Matches(cfg.URL, cfg.Token) {
			materialChanged(w)
			return
		}
		list, err := a.readListing(r.Context(), c, path.Dir(p))
		if err != nil {
			fail(w, err)
			return
		}
		if !a.currentConnection(c, cfg.Connection) || !slices.ContainsFunc(list.Items, func(e lumibox.Entry) bool {
			return !e.IsDir && e.Name == path.Base(p) && version(e) == q.Get("v")
		}) {
			materialChanged(w)
			return
		}
	} else if !a.fileAccess(w, r, c, path.Dir(p)) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	if !a.beginPreview(ctx) {
		w.WriteHeader(http.StatusGatewayTimeout)
		return
	}
	defer a.endPreview()
	if err := a.acquire(ctx); err != nil {
		return
	}
	defer a.release()
	res, err := c.Thumb(ctx, p, r.URL.Query().Get("v"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer res.Body.Close()
	ctype := strings.ToLower(strings.TrimSpace(strings.Split(res.Header.Get("Content-Type"), ";")[0]))
	if !imageTypes[ctype] || res.ContentLength > maxCover {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "private, no-store") // 文件夹随时可能被锁定。
	io.Copy(w, io.LimitReader(res.Body, maxCover))
}

// download 把一个文件作为附件发给浏览器，支持断点续传。
func (a *lb) download(w http.ResponseWriter, r *http.Request) {
	p := filePath(w, r, "path")
	if p == "" {
		return
	}
	a.serveFile(w, r, p, "application/octet-stream", "attachment; filename*=UTF-8''"+url.PathEscape(path.Base(p)))
}

// rawTypes 是能在 Aleph 里直接预览的类型。类型由 Aleph 按扩展名定，不用 Lumibox 给的，
// 也不在名单里放 html、svg 这类能带脚本的格式。
var rawTypes = map[string]string{
	"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "webp": "image/webp", "gif": "image/gif", "avif": "image/avif", "bmp": "image/bmp",
	"mp4": "video/mp4", "m4v": "video/mp4", "webm": "video/webm", "mov": "video/quicktime", "mkv": "video/x-matroska",
	"mp3": "audio/mpeg", "flac": "audio/flac", "m4a": "audio/mp4", "aac": "audio/aac", "ogg": "audio/ogg", "oga": "audio/ogg", "opus": "audio/ogg", "wav": "audio/wav",
	"pdf": "application/pdf",
}

// plainExt 是按纯文本预览的扩展名：一律发成 text/plain，浏览器不会把它当网页运行。
var plainExt = set("txt", "md", "log", "csv", "json", "yml", "yaml", "toml", "ini", "conf", "srt", "ass", "vtt", "xml", "sh", "py", "go", "js", "ts", "css", "nfo")

// raw 发出文件本身给页面预览，支持 Range（视频拖动、文本只读开头）。
// 响应带上 sandbox 的内容安全策略：就算有人直接打开这个地址，里面的内容也不能运行脚本。
func (a *lb) raw(w http.ResponseWriter, r *http.Request) {
	p := filePath(w, r, "path")
	if p == "" {
		return
	}
	_, ext := splitExt(path.Base(p))
	ctype := rawTypes[ext]
	if plainExt[ext] {
		ctype = "text/plain; charset=utf-8"
	}
	if ctype == "" {
		writeErr(w, http.StatusUnsupportedMediaType, "no_preview", "这种文件不能预览，可以下载后打开。")
		return
	}
	if ctype != "application/pdf" {
		// 浏览器自带的 PDF 阅读器在 sandbox 下不显示，PDF 就不加；它本来也不在 Aleph 的页面里运行。
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")
	}
	a.serveFile(w, r, p, ctype, "inline; filename*=UTF-8''"+url.PathEscape(path.Base(p)))
}

func (a *lb) serveFile(w http.ResponseWriter, r *http.Request, p, ctype, disposition string) {
	var res *http.Response
	var err error
	if q := r.URL.Query(); q.Has("drive") {
		size, sErr := strconv.ParseInt(q.Get("size"), 10, 64)
		mtime, tErr := strconv.ParseInt(q.Get("mtime"), 10, 64)
		if sErr != nil || tErr != nil {
			materialChanged(w)
			return
		}
		res, err = a.openMaterial(r.Context(), driveMaterial{Drive: q.Get("drive"), Path: p, Mtime: mtime}, size, r.Header.Get("Range"))
		if err == errMedia {
			materialChanged(w)
			return
		}
	} else {
		c := a.client(w)
		if c == nil || !a.fileAccess(w, r, c, path.Dir(p)) {
			return
		}
		res, err = c.Download(r.Context(), p, r.Header.Get("Range"), r.Header.Get("If-Range"))
	}
	if err != nil {
		var le *lumibox.Error
		if errors.As(err, &le) && le.Status == http.StatusRequestedRangeNotSatisfiable {
			http.Error(w, "超出了文件的范围", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		fail(w, err)
		return
	}
	defer res.Body.Close()
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Content-Disposition", disposition)
	h.Set("Cache-Control", "private, no-store")
	h.Set("Accept-Ranges", "bytes")
	for _, k := range []string{"Content-Length", "Content-Range", "Last-Modified", "Etag"} {
		if v := res.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	w.WriteHeader(res.StatusCode)
	io.Copy(w, res.Body)
}

// upload 把请求体流式转给 Lumibox，不落到 Aleph 的磁盘上，也不整个读进内存。
func (a *lb) upload(w http.ResponseWriter, r *http.Request) {
	dir := filePath(w, r, "dir")
	if dir == "" {
		return
	}
	name := r.URL.Query().Get("name")
	if !validName(name) || len(name) > 255 {
		writeErr(w, http.StatusBadRequest, "bad_name", "文件名不对：不能为空，不能带 / 或 \\。")
		return
	}
	if r.ContentLength < 0 {
		writeErr(w, http.StatusLengthRequired, "length_required", "上传要带上文件的大小。")
		return
	}
	c := a.writeClient(w, r, dir, name)
	if c == nil {
		return
	}
	if err := c.Upload(r.Context(), dir, name, io.LimitReader(r.Body, r.ContentLength), r.ContentLength); err != nil {
		fail(w, err)
		return
	}
	a.cache.reset()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "size": strconv.FormatInt(r.ContentLength, 10)})
}

func (a *lb) mkdir(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	dir, name := cleanDir(in.Path), strings.TrimSpace(in.Name)
	if dir == "" || !validName(name) || len(name) > 255 {
		writeErr(w, http.StatusBadRequest, "bad_name", "文件名不对：不能为空，不能带 / 或 \\。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	c := a.writeClient(w, r, dir, name)
	if c == nil {
		return
	}
	if err := c.Mkdir(ctx, dir, name); err != nil {
		fail(w, err)
		return
	}
	a.cache.reset()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// libUnder 报告 p 是不是媒体库在用的目录，或者里面有媒体库在用的目录。
func libUnder(l store.Libraries, p string) bool {
	for _, kind := range []string{"video", "comic", "novel"} {
		for _, d := range l.Of(kind) {
			if d == p || strings.HasPrefix(d, p+"/") {
				return true
			}
		}
	}
	return false
}

// editable 检查一个要改名或删除的路径：不能是起点（令牌限定的目录）本身，也不能连着媒体库的目录一起动。
func (a *lb) editable(w http.ResponseWriter, raw string) string {
	p := cleanDir(raw)
	if p == "" || p == "/" {
		writeErr(w, http.StatusBadRequest, "bad_path", "目录要写成以 / 开头的路径。")
		return ""
	}
	cfg := a.o.Store.Lumibox()
	for _, s := range cfg.Scopes {
		if s == p || strings.HasPrefix(s, p+"/") {
			writeErr(w, http.StatusConflict, "file_scope", "这是令牌限定的目录，不能在这里改名或删除。")
			return ""
		}
	}
	if containsHidden(cfg, p) {
		writeErr(w, http.StatusConflict, "folder_protected", "请先恢复显示里面的隐藏文件夹。")
		return ""
	}
	if libUnder(cfg.Libraries, p) {
		writeErr(w, http.StatusConflict, "file_library", "媒体库正在用这个文件夹（或者它里面的文件夹）。先在设置里把它从媒体库去掉，再改名或删除。")
		return ""
	}
	return p
}

// rename 给一个文件或文件夹改名，只改这一项。它要是媒体库里的一项，进度、收藏、书签和选好的封面跟着换到新名字上。
func (a *lb) rename(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	connection, c := a.connection(w)
	if c == nil {
		return
	}
	p := a.editable(w, in.Path)
	if p == "" {
		return
	}
	name := strings.TrimSpace(in.Name)
	if !validName(name) || len(name) > 255 {
		writeErr(w, http.StatusBadRequest, "bad_name", "文件名不对：不能为空，不能带 / 或 \\。")
		return
	}
	if !a.editAccess(w, r, c, p) {
		return
	}
	if name != path.Base(p) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		if !a.canRename(ctx, w, c, p) || !a.renameConnection(w, c, connection) {
			return
		}
		if err := c.Rename(ctx, p, name); err != nil {
			fail(w, err)
			return
		}
		a.linkMu.Lock()
		defer a.linkMu.Unlock()
		if !a.renameConnection(w, c, connection) {
			return
		}
		a.renamed(a.o.Store.Lumibox(), []store.Move{{Dir: path.Dir(p), Old: path.Base(p), New: name}})
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": name})
}

// remove 只在网盘确认删除成功、连接仍一致时清理对应记录。
func (a *lb) remove(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	connection, c := a.connection(w)
	if c == nil {
		return
	}
	p := a.editable(w, in.Path)
	if p == "" {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	if !a.currentConnection(c, connection) {
		handFail(w, errDownloadStale)
		return
	}
	if !a.editAccess(w, r, c, p) {
		return
	}
	if err := c.Remove(ctx, p); err != nil {
		fail(w, err)
		return
	}
	a.linkMu.Lock()
	if a.currentConnection(c, connection) {
		a.forgetMedia(a.o.Store.Lumibox(), store.MediaPaths{p: true})
	}
	a.linkMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
