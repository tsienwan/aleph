package server

import (
	"context"
	"crypto/rand"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/bookcatalog"
	"github.com/tsienwan/aleph/internal/bookfile"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

const maxBookSize int64 = 512 << 20

// 先暂存并检查实际格式。浏览器按附件流式取走，不必把整本漫画读成 JS 数组。
type preparedBook struct {
	f                               *os.File
	session, revision, name, source string
	expires                         time.Time
}

func discardBook(f *os.File) {
	open, err := f.Stat()
	f.Close()
	if named, e := os.Lstat(f.Name()); err == nil && e == nil && os.SameFile(open, named) {
		os.Remove(f.Name())
	}
}

func (s *bookShelf) file(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	// 浏览器的链接预取和元数据检查不应消耗一次性的附件编号。
	for _, field := range []string{"Sec-Purpose", "Purpose", "X-Moz"} {
		if strings.Contains(strings.ToLower(r.Header.Get(field)), "prefetch") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	id := r.PathValue("id")
	s.mu.Lock()
	b := s.ready[id]
	if r.Method != http.MethodGet || r.URL.RawQuery != "" || b == nil || b.session != sessionHash(r) || !time.Now().Before(b.expires) {
		s.mu.Unlock()
		bookExpired(w)
		return
	}
	delete(s.ready, id)
	s.mu.Unlock()
	defer func() { discardBook(b.f); <-s.slots }()
	if account, ok := s.a.o.Store.Get().BookSource(b.source); !ok || account.Disabled || account.Revision != b.revision {
		bookChanged(w)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": b.name}))
	http.ServeContent(w, r, b.name, time.Time{}, b.f)
}

func (s *bookShelf) hold(f *os.File, c bookCandidate) string {
	ticket := rand.Text()
	const ttl = 3 * time.Minute
	b := &preparedBook{f, c.session, c.revision, c.name, c.source, time.Now().Add(ttl)}
	s.mu.Lock()
	s.ready[ticket] = b
	s.mu.Unlock()
	time.AfterFunc(ttl, func() {
		s.mu.Lock()
		cleanup := s.ready[ticket] == b
		if cleanup {
			delete(s.ready, ticket)
		}
		s.mu.Unlock()
		if cleanup {
			discardBook(f)
			<-s.slots
		}
	})
	return ticket
}

func bookMayWrite(cfg store.Lumibox, drive, dir string) bool {
	return drive != "" && cfg.Connection == drive && cfg.URL != "" && dir == cleanDir(dir) && validSkillText(dir, 2048, false) && resourceDirAllowed(cfg, dir)
}

func bookDriveError(w http.ResponseWriter, err error) {
	code, _ := lumiErr(err)
	writeErr(w, 502, code, "请检查 Lumibox 连接、目录权限和同名文件。")
}

func (s *bookShelf) save(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	req, ok := readBookSave(w, r)
	if ok {
		s.saveBook(w, r.Context(), r.PathValue("id"), sessionHash(r), req)
	}
}

type bookSave struct{ Dir, Revision, SourceID, Filename string }

func readBookSave(w http.ResponseWriter, r *http.Request) (bookSave, bool) {
	var req bookSave
	fields := map[string]any{"dir": &req.Dir, "revision": &req.Revision, "source_id": &req.SourceID, "filename": &req.Filename}
	if readSettingFields(w, r, fields) != nil || fields["dir"] != nil || fields["revision"] != nil {
		writeErr(w, 400, "bad_request", "请检查所选图书和目录。")
		return bookSave{}, false
	}
	return req, true
}

func (s *bookShelf) downloadCandidate(id, session string, req bookSave) (bookCandidate, bool) {
	s.mu.Lock()
	c, ok := s.candidates[id]
	s.mu.Unlock()
	if !ok || session == "" || c.session != session || c.revision != req.Revision || req.Revision == "" || c.name == "" || c.cursor != "" ||
		!time.Now().Before(c.expires) && (!c.book.Refreshable() || time.Since(c.expires) > 45*time.Minute) {
		return bookCandidate{}, false
	}
	// 队列可能在浏览器退出后才开始。访问网盘或来源前先确认原会话依然有效。
	if _, active := s.a.o.Store.CheckSession(session, time.Now().Unix()); !active {
		return bookCandidate{}, false
	}
	source, ok := s.a.o.Store.Get().BookSource(req.SourceID)
	if !ok || source.Disabled || source.Kind != "opds" && source.Kind != "webform" || source.ID != c.source || source.Revision != req.Revision {
		return bookCandidate{}, false
	}
	if req.Filename != "" {
		if !validName(req.Filename) || !strings.EqualFold(path.Ext(req.Filename), path.Ext(c.name)) || bookFileName(req.Filename, c.book.Format) != req.Filename {
			return bookCandidate{}, false
		}
		c.name = req.Filename
	}
	return c, true
}

type progressBookReader struct {
	ctx      context.Context
	reader   io.Reader
	n, total int64
}

func (p *progressBookReader) Read(b []byte) (int, error) {
	n, err := p.reader.Read(b)
	p.n += int64(n)
	reportBookProgress(p.ctx, p.n, p.total)
	return n, err
}

func (s *bookShelf) saveBook(w http.ResponseWriter, parent context.Context, id, session string, req bookSave) {
	dir, rev := req.Dir, req.Revision
	c, ok := s.downloadCandidate(id, session, req)
	if !ok {
		bookExpired(w)
		return
	}
	st := s.a.o.Store.Get()
	cfg := st.Lumibox
	account, found := st.BookSource(c.source)
	if !found || account.Disabled || account.Revision != rev || account.URL == "" {
		bookChanged(w)
		return
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	defer cancel()
	var client *lumibox.Client
	// 选择网盘时，在请求可能消耗次数的下载之前检查连接、写权限和同名文件。
	if dir != "" {
		if !bookMayWrite(cfg, c.drive, dir) {
			writeErr(w, 403, "lumibox_forbidden", "请选择当前连接允许写入的目录。")
			return
		}
		client = lumibox.New(cfg.URL, cfg.Token)
		listing, err := client.FreshDir(ctx, dir)
		if err != nil {
			bookDriveError(w, err)
			return
		}
		if !listing.Write || listing.Perms != nil && !slices.Contains(listing.Perms, "write") {
			writeErr(w, 403, "lumibox_forbidden", "这个目录不允许写入。")
			return
		}
		for _, item := range listing.Items {
			if strings.EqualFold(item.Name, c.name) && !previouslyImported(st, dir, c.name) {
				writeErr(w, 409, "lumibox_conflict", "这里已经有同名的文件或文件夹了。")
				return
			}
		}
	}
	select {
	case s.slots <- struct{}{}:
	default:
		bookBusy(w)
		return
	}
	var f *os.File
	held := false
	defer func() {
		if !held {
			if f != nil {
				discardBook(f)
			}
			<-s.slots
		}
	}()
	var err error
	f, err = os.CreateTemp("", "aleph-book-*")
	if err != nil {
		writeCatalogError(w, bookcatalog.ErrUnavailable)
		return
	}
	// 在系统允许时立即解除目录项，异常退出也不用留下文件。其余系统关闭后再删除。
	os.Remove(f.Name())
	current := func() bool {
		now := s.a.o.Store.Get()
		_, active := s.a.o.Store.CheckSession(c.session, time.Now().Unix())
		connected, ok := now.BookSource(c.source)
		return active && ok && connected == account && (client == nil || bookMayWrite(now.Lumibox, c.drive, dir) && client.Matches(now.Lumibox.URL, now.Lumibox.Token))
	}
	if !current() {
		bookChanged(w)
		return
	}
	s.mu.Lock()
	_, ok = s.candidates[id]
	if ok {
		delete(s.candidates, id)
	}
	s.mu.Unlock()
	if !ok {
		bookExpired(w)
		return
	}
	source, err := s.provider(account)
	if err != nil {
		writeCatalogError(w, err)
		return
	}
	if !time.Now().Before(c.expires) {
		fresh, ok := source.(interface {
			Refresh(context.Context, bookcatalog.Book) (bookcatalog.Book, error)
		})
		if !ok || time.Since(c.expires) > 45*time.Minute {
			bookExpired(w)
			return
		}
		c.book, err = fresh.Refresh(ctx, c.book)
		if err != nil {
			bookExpired(w)
			return
		}
		if !current() {
			bookChanged(w)
			return
		}
	}
	body, expected, err := source.Download(ctx, c.book)
	if err != nil {
		writeCatalogError(w, err)
		return
	}
	if expected > maxBookSize {
		body.Close()
		writeErr(w, 413, "book_feed_size", "单个文件最多 512 MiB。")
		return
	}
	progress := &progressBookReader{ctx: ctx, reader: body, total: expected}
	n, err := io.Copy(f, io.LimitReader(progress, maxBookSize+1))
	body.Close()
	if err != nil || expected >= 0 && n != expected || c.book.Bytes > 0 && c.book.Bytes != n {
		writeCatalogError(w, bookcatalog.ErrUnavailable)
		return
	}
	if n > maxBookSize {
		writeErr(w, 413, "book_feed_size", "单个文件最多 512 MiB。")
		return
	}
	if err := bookfile.Check(f, n, strings.ToLower(c.book.Format)); err != nil {
		if !writeKindleError(w, err) {
			writeCatalogError(w, bookcatalog.ErrContent)
		}
		return
	}
	if ctx.Err() != nil || !current() {
		bookChanged(w)
		return
	}
	if client == nil {
		ticket := s.hold(f, c)
		held = true
		writeJSON(w, 200, map[string]any{"name": c.name, "file": ticket, "size": n})
	} else {
		result, ok := s.a.saveCheckedBook(ctx, w, client, checkedBook{file: f, size: n, dir: dir, name: c.name, drive: c.drive, source: c.source, revision: rev, title: c.book.Title, current: current})
		if !ok {
			return
		}
		writeJSON(w, 200, map[string]any{"name": result.Name, "file": "", "size": result.Size, "path": result.Path, "reused": result.Reused})
	}
}
