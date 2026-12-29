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
	source                         string
	session, revision, drive, name string
	cursor                         string
	expires                        time.Time
}

type bookShelf struct {
	a              *lb
	client         *http.Client
	open           func(string, string, string) (bookcatalog.Provider, error)
	mu             sync.Mutex
	candidates     map[string]bookCandidate
	order          []string
	ready          map[string]*preparedBook
	slots, lookups chan struct{}
	jobs           bookJobs
}

func newBookShelf(a *lb) *bookShelf {
	return &bookShelf{a: a, client: bookClient,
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
		if len(s.order) < capacity && ok && old.expires.Add(45*time.Minute).After(time.Now()) {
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
	s.registerJobs(api, au)
	api.HandleFunc("POST /api/v1/books/search", s.find)
	api.HandleFunc("POST /api/v1/books/{id}/download", au.fresh(s.save))
	api.HandleFunc("GET /api/v1/books/{id}/file", s.file)
}

func writeCatalogError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, bookcatalog.ErrWebForm):
		writeErr(w, 422, "book_form", "没有找到可用的网页搜索表单。")
	case errors.Is(err, bookcatalog.ErrWebCookie):
		writeErr(w, 422, "book_form_cookie", "Cookie 格式不正确。仅填写登录所需的名称和值，用英文分号分隔，不含验证令牌。")
	case errors.Is(err, bookcatalog.ErrWebLoginForm):
		writeErr(w, 422, "book_form_signin", "找不到明确的登录表单。可在原站登录后改用 Cookie。")
	case errors.Is(err, bookcatalog.ErrWebRequired):
		writeErr(w, 422, "book_form_required", "网站要求登录。请选择账号和密码或 Cookie 后重试。")
	case errors.Is(err, bookcatalog.ErrWebLogin):
		writeErr(w, 422, "book_form_login", "请到原站登录并更新凭据。")
	case errors.Is(err, bookcatalog.ErrWebIdentity):
		writeErr(w, 422, "book_form_identity", "网页中没有可识别的登录标志，无法确认登录。可改用网页来源。")
	case errors.Is(err, bookcatalog.ErrWebLoop):
		writeErr(w, 422, "book_form_loop", "网站要求跳回当前页面，无法确认登录状态。请在浏览器打开原站，获取文件后导入。")
	case errors.Is(err, bookcatalog.ErrWebRedirect):
		writeErr(w, 422, "book_form_redirect", "网站要求跳转，Aleph 已停止访问。请核对浏览器最终打开的首页地址。")
	case errors.Is(err, bookcatalog.ErrWebForbidden):
		writeErr(w, 422, "book_form_forbidden", "网站拒绝了 Aleph 的访问（403）。可改用网页来源，在原站获取文件后导入。")
	case errors.Is(err, bookcatalog.ErrWebConnect):
		writeErr(w, 502, "book_form_connect", "Aleph 无法连接网站。请检查服务器到该网站的网络连接。")
	case errors.Is(err, bookcatalog.ErrWebMissing):
		writeErr(w, 422, "book_form_missing", "网站找不到请求的页面或文件（404）。请核对来源地址或重新搜索。")
	case errors.Is(err, bookcatalog.ErrWebResponse):
		writeErr(w, 502, "book_form_response", "网站未返回可读取的内容。请核对地址，或稍后重试。")
	case errors.Is(err, bookcatalog.ErrWebChallenge):
		writeErr(w, 422, "book_form_challenge", "请到原站完成验证。")
	case errors.Is(err, bookcatalog.ErrWebDownload):
		writeErr(w, 422, "book_form_download", "该版本需要在原站获取。")
	case errors.Is(err, bookcatalog.ErrAPIKey):
		writeErr(w, 422, "book_key", "请检查 Google Books API 密钥和权限。")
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
	ID         string `json:"id"`
	Title      string `json:"title"`
	Author     string `json:"author"`
	Year       string `json:"year"`
	Language   string `json:"language"`
	Format     string `json:"format"`
	Size       string `json:"size"`
	Name       string `json:"name"`
	Access     string `json:"access"`
	Identifier string `json:"identifier,omitempty"`
	Translator string `json:"translator,omitempty"`
	InfoURL    string `json:"info_url,omitempty"`
	PreviewURL string `json:"preview_url,omitempty"`
}

type bookFolder struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (s *bookShelf) provider(account store.BookSource) (bookcatalog.Provider, error) {
	switch account.Kind {
	case "opds":
		if s.open != nil {
			return s.open(account.URL, account.User, account.Password)
		}
		return bookcatalog.NewWithClient(s.client, account.URL, account.User, account.Password)
	case "webform":
		return bookcatalog.WebForm(s.client, account.URL, account.User, account.Password)
	default:
		return bookcatalog.Metadata(s.client, account.Kind, account.Password)
	}
}

func (s *bookShelf) find(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var query, rev, cursor, id string
	fields := map[string]any{"query": &query, "revision": &rev, "cursor": &cursor, "source_id": &id}
	if readSettingFields(w, r, fields) != nil || fields["query"] != nil || fields["cursor"] != nil || fields["revision"] != nil || query != "" && !validSkillText(query, 160, false) || len(cursor) > 128 {
		writeErr(w, 400, "bad_request", "请检查图书检索条件。")
		return
	}
	session := sessionHash(r)
	account, found := s.a.o.Store.Get().BookSource(id)
	if !found || account.Disabled || rev == "" || account.Revision != rev || session == "" {
		bookChanged(w)
		return
	}
	if account.Kind != "opds" && account.Kind != "webform" && !bookcatalog.IsMetadata(account.Kind) {
		badSource(w)
		return
	}
	if cursor == "" && (query != "" && account.BrowseOnly || query == "" && account.Kind != "opds") {
		writeCatalogError(w, bookcatalog.ErrNoSearch)
		return
	}
	if cursor != "" {
		c, ok := s.lookup(cursor, session, rev)
		if !ok || c.source != account.ID || c.cursor == "" {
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
	source, err := s.provider(account)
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
	if now, ok := st.BookSource(account.ID); !ok || now != account {
		bookChanged(w)
		return
	}
	if err != nil {
		writeCatalogError(w, err)
		return
	}
	s.respond(w, page, st.Lumibox, session, account)
}

func (s *bookShelf) respond(w http.ResponseWriter, page bookcatalog.Page, cfg store.Lumibox, session string, account store.BookSource) {
	root := ""
	var comic, novel []string
	if cfg.URL != "" && cfg.Connection != "" && !cfg.ReadOnly {
		root = cfg.Root()
		comic = resourceDirs(cfg, cfg.Libraries.Comic)
		novel = resourceDirs(cfg, cfg.Libraries.Novel)
	}
	rows := make([]bookResult, 0, len(page.Books))
	folders := make([]bookFolder, 0, len(page.Folders))
	base := bookCandidate{source: account.ID, session: session, revision: account.Revision, expires: time.Now().Add(15 * time.Minute)}
	s.mu.Lock()
	for _, b := range page.Books {
		name := ""
		id := ""
		if (account.Kind == "opds" || account.Kind == "webform") && b.Href != "" && b.Bytes <= maxBookSize {
			name = bookFileName(b.Title, b.Format)
		}
		if name != "" {
			c := base
			c.book, c.name, c.drive = b, name, cfg.Connection
			id = s.remember(c)
			b.Access = "download"
		} else if b.Access == "" || b.Access == "download" {
			b.Access = "catalog"
		}
		rows = append(rows, bookResult{ID: id, Title: b.Title, Author: b.Author, Year: b.Year, Language: b.Language, Format: strings.ToUpper(b.Format), Size: b.Size, Name: name,
			Access: b.Access, Identifier: b.Identifier, Translator: b.Translator, InfoURL: b.InfoURL, PreviewURL: b.PreviewURL})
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
