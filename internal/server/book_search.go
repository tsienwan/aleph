package server

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/tsienwan/aleph/internal/bookcatalog"
	"github.com/tsienwan/aleph/internal/bookfile"
	"github.com/tsienwan/aleph/internal/store"
)

// 页面和书目只给浏览器短期编号。下一页、子目录、下载三者都不接受客户端提供的网址。
type bookCandidate struct {
	book                           bookcatalog.Book
	session, revision, drive, name string
	cursor                         string
	expires                        time.Time
}

type bookShelf struct {
	a              *lb
	open           func(string, string, string) (bookcatalog.Provider, error)
	mu             sync.Mutex
	candidates     map[string]bookCandidate
	order          []string
	ready          map[string]*preparedBook
	slots, lookups chan struct{}
}

func newBookShelf(a *lb) *bookShelf {
	return &bookShelf{a: a, open: bookcatalog.New,
		candidates: make(map[string]bookCandidate), ready: make(map[string]*preparedBook),
		slots: make(chan struct{}, 3), lookups: make(chan struct{}, 3)}
}

// 按创建顺序淘汰旧编号。已使用的下载不再持有书目，即使有多台设备浏览，内存也有上限。
// 调用方持锁，一个页面的目录和书目一起登记。
func (s *bookShelf) remember(c bookCandidate) string {
	const capacity = 2048
	for len(s.order) > 0 {
		first := s.order[0]
		old, ok := s.candidates[first]
		if len(s.order) < capacity && ok && old.expires.After(time.Now()) {
			break
		}
		delete(s.candidates, first)
		s.order = s.order[1:]
	}
	id := rand.Text()
	s.candidates[id] = c
	s.order = append(s.order, id)
	return id
}

func (s *bookShelf) lookup(id, session, revision string) (bookCandidate, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.candidates[id]
	return c, ok && c.session == session && c.revision == revision && time.Now().Before(c.expires)
}

func (s *bookShelf) register(api *http.ServeMux, au *authn) {
	api.HandleFunc("POST /api/v1/books/search", s.find)
	api.HandleFunc("POST /api/v1/books/{id}/download", au.fresh(s.save))
	api.HandleFunc("GET /api/v1/books/{id}/file", s.file)
}

func writeCatalogError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, bookcatalog.ErrLogin):
		writeErr(w, 422, "book_reader", "请检查 OPDS 阅读器账号和密码。")
	case errors.Is(err, bookcatalog.ErrNoSearch):
		writeErr(w, 422, "book_feed_search", "这个目录没有提供可用的搜索入口，请直接浏览目录。")
	case errors.Is(err, bookcatalog.ErrLimit):
		writeErr(w, 429, "book_feed_limit", "图书目录的访问或下载额度已用完，请稍后再试。")
	case errors.Is(err, bookcatalog.ErrTarget):
		writeErr(w, 400, "book_feed_target", "只支持同一 HTTPS 服务提供的目录和下载链接，不跟随跳转。")
	case errors.Is(err, bookcatalog.ErrContent):
		writeErr(w, 422, "book_feed_content", "无法确认书目或文件格式，请核对版本。")
	default:
		writeErr(w, 502, "book_feed_unavailable", "未收到可用的图书目录或文件，请检查连接。")
	}
}

func bookBusy(w http.ResponseWriter) {
	writeErr(w, 429, "book_feed_busy", "正在处理其他图书，请稍后再试。")
}

func bookExpired(w http.ResponseWriter) {
	writeErr(w, 409, "book_feed_expired", "这条结果已失效或已使用。请检查下载记录后重新搜索。")
}

// 书名里的卷次优先保留。只让经过验证的格式决定扩展名。
func bookFileName(title, format string) string {
	ext := strings.ToLower(format)
	if !bookfile.Supported(ext) {
		return ""
	}
	stem := strings.Trim(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r) || unicode.In(r, unicode.Cf):
			return -1
		case strings.ContainsRune("/\\:*?\"<>|", r):
			return ' '
		default:
			return r
		}
	}, title), " .")
	stem = strings.Join(strings.Fields(stem), " ")
	if strings.HasSuffix(strings.ToLower(stem), "."+ext) {
		stem = strings.TrimRight(stem[:len(stem)-len(ext)-1], " .")
	}
	if stem == "" {
		return ""
	}
	if len(stem) > 220 {
		runes := []rune(stem)
		stem = string(runes[:30]) + "…" + string(runes[len(runes)-20:])
	}
	return stem + "." + ext
}

type bookResult struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Author   string `json:"author"`
	Year     string `json:"year"`
	Language string `json:"language"`
	Format   string `json:"format"`
	Size     string `json:"size"`
	Name     string `json:"name"`
}

type bookFolder struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (s *bookShelf) find(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var query, rev, cursor string
	fields := map[string]any{"query": &query, "revision": &rev, "cursor": &cursor}
	if readSettingFields(w, r, fields) != nil || len(fields) != 0 || query != "" && !validSkillText(query, 160, false) || len(cursor) > 128 {
		writeErr(w, 400, "bad_request", "请检查图书检索条件。")
		return
	}
	session := sessionHash(r)
	account := s.a.o.Store.Get().BookAccount
	if rev == "" || account.Revision != rev || account.URL == "" || session == "" {
		bookChanged(w)
		return
	}
	if cursor != "" {
		c, ok := s.lookup(cursor, session, rev)
		if !ok || c.cursor == "" {
			bookExpired(w)
			return
		}
		query, cursor = "", c.cursor
	}
	select {
	case s.lookups <- struct{}{}:
		defer func() { <-s.lookups }()
	default:
		bookBusy(w)
		return
	}
	source, err := s.open(account.URL, account.User, account.Password)
	if err != nil {
		writeCatalogError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	page, err := source.Search(ctx, strings.TrimSpace(query), cursor)
	if r.Context().Err() != nil {
		return
	}
	st := s.a.o.Store.Get()
	if st.BookAccount != account {
		bookChanged(w)
		return
	}
	if err != nil {
		writeCatalogError(w, err)
		return
	}
	s.respond(w, page, st.Lumibox, session, rev)
}

func (s *bookShelf) respond(w http.ResponseWriter, page bookcatalog.Page, cfg store.Lumibox, session, rev string) {
	root := ""
	var comic, novel []string
	if cfg.URL != "" && cfg.Connection != "" && !cfg.ReadOnly {
		root = cfg.Root()
		comic = resourceDirs(cfg, cfg.Libraries.Comic)
		novel = resourceDirs(cfg, cfg.Libraries.Novel)
	}
	rows := make([]bookResult, 0, len(page.Books))
	folders := make([]bookFolder, 0, len(page.Folders))
	base := bookCandidate{session: session, revision: rev, expires: time.Now().Add(15 * time.Minute)}
	s.mu.Lock()
	for _, b := range page.Books {
		name := bookFileName(b.Title, b.Format)
		id := ""
		if name != "" && b.Href != "" {
			c := base
			c.book, c.name, c.drive = b, name, cfg.Connection
			id = s.remember(c)
		}
		rows = append(rows, bookResult{id, b.Title, b.Author, b.Year, b.Language, strings.ToUpper(b.Format), b.Size, name})
	}
	for _, folder := range page.Folders {
		if folder.Href == "" {
			continue
		}
		c := base
		c.cursor = folder.Href
		folders = append(folders, bookFolder{s.remember(c), folder.Title})
	}
	next := ""
	if page.Next != "" {
		base.cursor = page.Next
		next = s.remember(base)
	}
	s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"items": rows, "folders": folders, "next": next, "root": root, "comic": comic, "novel": novel})
}
