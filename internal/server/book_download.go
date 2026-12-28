package server

import (
	"context"
	"crypto/rand"
	"io"
	"mime"
	"net/http"
	"os"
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
	f                       *os.File
	session, revision, name string
	expires                 time.Time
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
	if s.a.o.Store.Get().BookAccount.Revision != b.revision {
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
	b := &preparedBook{f, c.session, c.revision, c.name, time.Now().Add(ttl)}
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
	var dir, rev string
	fields := map[string]any{"dir": &dir, "revision": &rev}
	if readSettingFields(w, r, fields) != nil || len(fields) != 0 {
		writeErr(w, 400, "bad_request", "请检查所选图书和目录。")
		return
	}
	id := r.PathValue("id")
	c, ok := s.lookup(id, sessionHash(r), rev)
	if !ok || rev == "" || c.cursor != "" || c.name == "" {
		bookExpired(w)
		return
	}
	st := s.a.o.Store.Get()
	account, cfg := st.BookAccount, st.Lumibox
	if account.Revision != rev || account.URL == "" {
		bookChanged(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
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
			if strings.EqualFold(item.Name, c.name) {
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
		return active && now.BookAccount == account && (client == nil || bookMayWrite(now.Lumibox, c.drive, dir) && client.Matches(now.Lumibox.URL, now.Lumibox.Token))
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
	if !ok || !time.Now().Before(c.expires) {
		bookExpired(w)
		return
	}
	source, err := s.open(account.URL, account.User, account.Password)
	if err != nil {
		writeCatalogError(w, err)
		return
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
	n, err := io.Copy(f, io.LimitReader(body, maxBookSize+1))
	body.Close()
	if err != nil || expected >= 0 && n != expected {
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
	ticket := ""
	if client == nil {
		ticket = s.hold(f, c)
		held = true
	} else {
		if err := client.Upload(ctx, dir, c.name, io.NewSectionReader(f, 0, n), n); err != nil {
			bookDriveError(w, err)
			return
		}
		s.a.cache.reset()
	}
	writeJSON(w, 200, map[string]any{"name": c.name, "file": ticket, "size": n})
}
