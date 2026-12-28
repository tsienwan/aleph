package server

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/tsienwan/aleph/internal/bookfile"
	"github.com/tsienwan/aleph/internal/booksite"
)

// 搜索结果里的站点编号和文件标识只留在服务端。候选绑定当次登录会话、图书账号及网盘连接。
type bookCandidate struct {
	book                           booksite.Book
	session, revision, drive, name string
	expires                        time.Time
}

type bookShelf struct {
	a          *lb
	search     func(context.Context, string, string, string, int) ([]booksite.Book, bool, error)
	download   func(context.Context, string, string, booksite.Book) (io.ReadCloser, int64, error)
	mu         sync.Mutex
	candidates map[string]bookCandidate
	ready      map[string]*preparedBook
	slots      chan struct{}
	lookups    chan struct{}
}

func newBookShelf(a *lb) *bookShelf {
	return &bookShelf{a: a, search: booksite.Search, download: booksite.Download,
		candidates: make(map[string]bookCandidate), ready: make(map[string]*preparedBook),
		slots: make(chan struct{}, 3), lookups: make(chan struct{}, 3)}
}

func (s *bookShelf) register(api *http.ServeMux, au *authn) {
	api.HandleFunc("POST /api/v1/books/search", s.find)
	api.HandleFunc("POST /api/v1/books/{id}/download", au.fresh(s.save))
	api.HandleFunc("GET /api/v1/books/{id}/file", s.file)
}

func writeBookSiteError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, booksite.ErrLogin):
		writeErr(w, 422, "book_site_login", "登录未通过或已过期，请核对账号或更新图书网站的 Cookie。")
	case errors.Is(err, booksite.ErrChallenge):
		writeErr(w, 422, "skill_site_challenge", "网站要求浏览器验证。请在原网站完成验证，服务器仍可能无法访问。")
	case errors.Is(err, booksite.ErrLimit):
		writeErr(w, 429, "book_site_limit", "图书网站的访问或下载额度已用完，请稍后再试。")
	case errors.Is(err, booksite.ErrTarget):
		writeErr(w, 400, "book_site_target", "请核对图书网站的 HTTPS 地址。Aleph 不会跟随登录或下载时的跳转。")
	case errors.Is(err, booksite.ErrContent):
		writeErr(w, 422, "book_site_content", "无法确认书目或文件格式。请核对版本，检查下载额度后再试。")
	default:
		writeErr(w, 502, "book_site_unavailable", "图书网站没有返回可用结果，请检查网站连接和登录状态。")
	}
}

func bookBusy(w http.ResponseWriter) {
	writeErr(w, 429, "book_site_busy", "正在处理其他图书，请稍后再试。")
}

func bookExpired(w http.ResponseWriter) {
	writeErr(w, 409, "book_site_expired", "这条结果已失效或已使用。请检查下载记录后重新搜索。")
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

func (s *bookShelf) find(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var query, rev string
	var page int
	fields := map[string]any{"query": &query, "revision": &rev, "page": &page}
	if readSettingFields(w, r, fields) != nil || len(fields) != 0 || !validSkillText(query, 160, false) || page < 1 || page > 10000 {
		writeErr(w, 400, "bad_request", "请填写书名、作者或 ISBN。")
		return
	}
	session := sessionHash(r)
	account := s.a.o.Store.Get().BookSite
	if rev == "" || account.Revision != rev || account.Cookie == "" || session == "" {
		bookChanged(w)
		return
	}
	select {
	case s.lookups <- struct{}{}:
		defer func() { <-s.lookups }()
	default:
		bookBusy(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	books, more, err := s.search(ctx, account.Origin, account.Cookie, strings.TrimSpace(query), page)
	if r.Context().Err() != nil {
		return
	}
	st := s.a.o.Store.Get()
	if st.BookSite != account {
		bookChanged(w)
		return
	}
	if err != nil {
		writeBookSiteError(w, err)
		return
	}
	cfg := st.Lumibox
	drive := cfg.URL != "" && cfg.Connection != "" && !cfg.ReadOnly
	root := ""
	var comic, novel []string
	if drive {
		root = cfg.Root()
		comic = resourceDirs(cfg, cfg.Libraries.Comic)
		novel = resourceDirs(cfg, cfg.Libraries.Novel)
	}
	rows := make([]bookResult, 0, min(len(books), 50))
	now := time.Now()
	s.mu.Lock()
	for id, c := range s.candidates {
		if !c.expires.After(now) || c.revision != rev {
			delete(s.candidates, id)
		}
	}
	for _, b := range books {
		if len(rows) == 50 {
			break
		}
		name := bookFileName(b.Title, b.Format)
		id := ""
		if name != "" {
			if len(s.candidates) >= 500 {
				var oldest string
				for key, c := range s.candidates {
					if oldest == "" || c.expires.Before(s.candidates[oldest].expires) {
						oldest = key
					}
				}
				delete(s.candidates, oldest)
			}
			id = rand.Text()
			s.candidates[id] = bookCandidate{b, session, rev, cfg.Connection, name, now.Add(15 * time.Minute)}
		}
		rows = append(rows, bookResult{id, b.Title, b.Author, b.Year, b.Language, strings.ToUpper(b.Format), b.Size, name})
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"items": rows, "page": page, "more": more && page < 10000, "root": root, "comic": comic, "novel": novel})
}
