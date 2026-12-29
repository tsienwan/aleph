package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/bookcatalog"
	"github.com/tsienwan/aleph/internal/bookfile"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 临时文件只在这台 Aleph 的当前会话内有效。到期、取消、退出和成功入库都会关闭文件。
type bookImports struct {
	a      *lb
	slots  chan struct{}
	mu     sync.Mutex
	drafts map[string]*bookDraft
	scans  map[string]inboxScan
}

type bookDraft struct {
	connection        importConnection
	session, original string
	entry             lumibox.Entry
	inbox             store.BookInbox
	file              *os.File
	size              int64
	format, digest    string
	expires           time.Time
	timer             *time.Timer
	saving, discard   bool
}

type importConnection struct {
	drive, source, revision string
}

func newBookImports(a *lb) *bookImports {
	return &bookImports{a: a, slots: make(chan struct{}, 3), drafts: make(map[string]*bookDraft), scans: make(map[string]inboxScan)}
}

func (b *bookImports) register(api *http.ServeMux, au *authn) {
	api.HandleFunc("GET /api/v1/books/import", b.config)
	api.HandleFunc("POST /api/v1/books/import/file", b.prepare)
	api.HandleFunc("POST /api/v1/books/import/drive", b.prepare)
	api.HandleFunc("POST /api/v1/books/import/save", b.save)
	api.HandleFunc("DELETE /api/v1/books/import/{id}", b.remove)
	api.HandleFunc("POST /api/v1/books/import/inbox", au.fresh(b.configureInbox))
	api.HandleFunc("GET /api/v1/books/import/inbox", b.scanInbox)
	b.a.o.loop(b.pollInboxes)
	previous := au.onForget
	au.onForget = func(session string) {
		if previous != nil {
			previous(session)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		for id, d := range b.drafts {
			if d.session == session {
				b.discardLocked(id, d)
			}
		}
	}
}

func (c importConnection) matches(st store.State) bool {
	l := st.Lumibox
	if c.drive == "" || l.Connection != c.drive || l.URL == "" || l.Token == "" {
		return false
	}
	if c.source == "" {
		return c.revision == ""
	}
	src, ok := st.BookSource(c.source)
	return ok && !src.Disabled && src.ID == c.source && c.revision != "" && src.Revision == c.revision
}

func importExpired(w http.ResponseWriter) {
	writeErr(w, 409, "book_import_expired", "导入已过期，或连接已改变。请重新选择文件。")
}

func importChanged(w http.ResponseWriter) {
	writeErr(w, 409, "book_import_changed", "文件已变化或尚未写完，请稍后再试。")
}

func importForbidden(w http.ResponseWriter) {
	writeErr(w, 403, "lumibox_forbidden", "请检查当前网盘的目录和读写权限。")
}

func importPath(l store.Lumibox, dir string) bool {
	return cleanDir(dir) == dir && validSkillText(dir, 2048, false) && inDriveScope(l, dir) && !hiddenPath(l, dir)
}

func (b *bookImports) config(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	st := b.a.o.Store.Get()
	cfg := st.Lumibox
	c := importConnection{drive: cfg.Connection, source: r.URL.Query().Get("source")}
	if c.source != "" {
		src, ok := st.BookSource(c.source)
		if !ok || src.Disabled || src.ID != c.source {
			importExpired(w)
			return
		}
		c.revision = src.Revision
	}
	comic, novel := []string{}, []string{}
	root := ""
	if c.matches(st) {
		root = cfg.Root()
		for _, dir := range cfg.Libraries.Comic {
			if importPath(cfg, dir) {
				comic = append(comic, dir)
			}
		}
		for _, dir := range cfg.Libraries.Novel {
			if importPath(cfg, dir) {
				novel = append(novel, dir)
			}
		}
	}
	inbox := c.inbox(st).Dir
	if hiddenPath(cfg, inbox) {
		inbox = ""
	}
	writeJSON(w, 200, map[string]any{"drive": c.drive, "root": root, "comic": comic, "novel": novel,
		"revision": c.revision, "readOnly": cfg.ReadOnly, "inbox": inbox})
}

func (d *bookDraft) current(st *store.Store, client *lumibox.Client) bool {
	state := st.Get()
	cfg := state.Lumibox
	if !d.connection.matches(state) || !client.Matches(cfg.URL, cfg.Token) ||
		d.original != "" && !importPath(cfg, path.Dir(d.original)) ||
		d.inbox.Dir != "" && d.connection.inbox(state) != d.inbox {
		return false
	}
	_, ok := st.CheckSession(d.session, time.Now().Unix())
	return ok
}

// 先查询实际目录项，再读文件。绝不把浏览器传入的 URL 用作读取地址。
func (b *bookImports) prepare(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	st := b.a.o.Store.Get()
	cfg := st.Lumibox
	d := &bookDraft{session: sessionHash(r)}
	c := &d.connection
	var name string
	var inbox bool
	if strings.HasSuffix(r.URL.Path, "/file") {
		q := r.URL.Query()
		c.drive, c.source, c.revision, name = q.Get("drive"), q.Get("source"), q.Get("revision"), q.Get("name")
	} else {
		f := map[string]any{"drive": &c.drive, "source": &c.source, "revision": &c.revision, "path": &d.original, "inbox": &inbox}
		if readSettingFields(w, r, f) != nil || d.original == "" || path.Clean(d.original) != d.original {
			writeErr(w, 400, "bad_path", "请选择要导入的文件。")
			return
		}
		name = path.Base(d.original)
	}
	if !c.matches(st) || d.session == "" {
		importExpired(w)
		return
	}
	if d.original == "" && cfg.ReadOnly || d.original != "" && !importPath(cfg, path.Dir(d.original)) {
		importForbidden(w)
		return
	}
	_, d.format = splitExt(name)
	if !validName(name) || !utf8.ValidString(name) || !validSkillText(name, 1024, false) || strings.HasPrefix(name, ".") || !bookfile.Supported(d.format) {
		writeCatalogError(w, bookcatalog.ErrContent)
		return
	}
	if inbox {
		d.inbox = c.inbox(st)
		if d.inbox.Dir == "" || d.inbox.Dir != path.Dir(d.original) {
			importExpired(w)
			return
		}
	}
	select {
	case b.slots <- struct{}{}:
	default:
		bookBusy(w)
		return
	}
	held := false
	defer func() {
		if !held {
			if d.file != nil {
				d.file.Close()
			}
			<-b.slots
		}
	}()
	client := lumibox.New(cfg.URL, cfg.Token)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	if !d.current(b.a.o.Store, client) {
		importExpired(w)
		return
	}
	body, expected := r.Body, r.ContentLength
	if d.original != "" {
		entry, ok := bookEntry(ctx, w, client, d.original)
		if !ok {
			return
		}
		if inbox && !b.stable(*c, d.inbox, entry) {
			importChanged(w)
			return
		}
		d.entry = entry
		expected = entry.Size
		if expected <= 0 {
			importChanged(w)
			return
		}
		if expected > maxBookSize {
			writeErr(w, 413, "book_feed_size", "单个文件最多 512 MiB。")
			return
		}
		res, err := client.Download(ctx, d.original, "", "")
		if err != nil {
			bookDriveError(w, err)
			return
		}
		defer res.Body.Close()
		if res.ContentLength >= 0 && res.ContentLength != expected {
			importChanged(w)
			return
		}
		body = res.Body
	} else {
		controller := http.NewResponseController(w)
		if until, ok := ctx.Deadline(); ok && controller.SetReadDeadline(until) == nil {
			defer controller.SetReadDeadline(time.Time{})
		}
	}
	if expected > maxBookSize {
		writeErr(w, 413, "book_feed_size", "单个文件最多 512 MiB。")
		return
	}
	f, err := newBookTemp(b.a.o.Store.Dir())
	if err != nil {
		writeBookStorageError(w, err)
		return
	}
	d.file = f
	hash := sha256.New()
	temp := &bookTempWriter{dst: io.MultiWriter(f, hash)}
	d.size, err = io.Copy(temp, io.LimitReader(body, maxBookSize+1))
	if temp.err != nil {
		writeBookStorageError(w, temp.err)
		return
	}
	if d.size > maxBookSize {
		writeErr(w, 413, "book_feed_size", "单个文件最多 512 MiB。")
		return
	}
	if err != nil || expected >= 0 && expected != d.size {
		if d.original != "" {
			importChanged(w)
		} else {
			writeErr(w, 400, "book_import_incomplete", "文件未完整上传，请重新选择文件。")
		}
		return
	}
	d.digest = hex.EncodeToString(hash.Sum(nil))
	if err = bookfile.Check(f, d.size, d.format); err != nil {
		if !writeKindleError(w, err) {
			writeCatalogError(w, bookcatalog.ErrContent)
		}
		return
	}
	if d.original != "" {
		entry, ok := bookEntry(ctx, w, client, d.original)
		if !ok {
			return
		}
		if d.entry != entry {
			importChanged(w)
			return
		}
	}
	preview := describeImport(name, d)
	preview.Duplicate = findImported(ctx, client, st, d)
	if ctx.Err() != nil || !d.current(b.a.o.Store, client) {
		importExpired(w)
		return
	}
	preview.ID = rand.Text()
	const ttl = 15 * time.Minute
	d.expires = time.Now().Add(ttl)
	b.mu.Lock()
	b.drafts[preview.ID] = d
	held = true
	d.timer = time.AfterFunc(ttl, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.drafts[preview.ID] == d {
			b.discardLocked(preview.ID, d)
		}
	})
	b.mu.Unlock()
	writeJSON(w, 200, preview)
}

// 登出和到期不得从正在写网盘的请求脚下关掉文件。
func (b *bookImports) discardLocked(id string, d *bookDraft) {
	if d.saving {
		d.discard = true
		return
	}
	delete(b.drafts, id)
	d.timer.Stop()
	d.file.Close()
	<-b.slots
}

func (b *bookImports) remove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b.mu.Lock()
	if d := b.drafts[id]; d != nil && d.session == sessionHash(r) {
		b.discardLocked(id, d)
	}
	b.mu.Unlock()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (b *bookImports) save(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var id string
	var book checkedBook
	fields := map[string]any{"id": &id, "dir": &book.dir, "name": &book.name, "kind": &book.kind, "title": &book.title, "volume": &book.volume}
	if readSettingFields(w, r, fields) != nil || fields["id"] != nil ||
		!slices.Contains([]string{"comic", "novel"}, book.kind) || !validSkillText(book.title, 240, false) ||
		book.volume != "" && !validSkillText(book.volume, 80, false) || book.dir == "" {
		writeErr(w, 400, "bad_request", "请核对图书和保存目录。")
		return
	}
	b.mu.Lock()
	d := b.drafts[id]
	if d == nil || d.saving || d.session != sessionHash(r) || !time.Now().Before(d.expires) {
		b.mu.Unlock()
		importExpired(w)
		return
	}
	d.saving = true
	b.mu.Unlock()
	done := false
	defer func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		d.saving = false
		if done || d.discard || !time.Now().Before(d.expires) {
			b.discardLocked(id, d)
		}
	}()
	if !validName(book.name) || len(book.name) > 255 || strings.HasPrefix(book.name, ".") ||
		!validSkillText(book.name, 255, false) || !strings.EqualFold(path.Ext(book.name), "."+d.format) ||
		strings.ContainsAny(book.name, "<>:\"|?*") {
		writeErr(w, 400, "bad_name", "请检查文件名和扩展名。")
		return
	}
	cfg := b.a.o.Store.Lumibox()
	client := lumibox.New(cfg.URL, cfg.Token)
	book.current = func() bool { return d.current(b.a.o.Store, client) }
	if !book.current() {
		done = true
		importExpired(w)
		return
	}
	if !importPath(cfg, book.dir) {
		importForbidden(w)
		return
	}
	book.drive, book.source, book.revision = d.connection.drive, d.connection.source, d.connection.revision
	book.file, book.size, book.digest = d.file, d.size, d.digest
	book.original, book.entry = d.original, d.entry
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	result, ok := b.a.saveCheckedBook(ctx, w, client, book)
	if ok {
		done = true
		writeJSON(w, 200, result)
	}
}
