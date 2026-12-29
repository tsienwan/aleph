package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/tsienwan/aleph/internal/bookcatalog"
	"github.com/tsienwan/aleph/internal/skillsite"
	"github.com/tsienwan/aleph/internal/store"
)

// 连接、搜索和下载都用同一套公网拨号策略。在 DNS 解析之后检查实际拨号地址，不跟随跳转。
var bookClient = func() *http.Client {
	c := skillsite.PublicClient()
	c.Timeout = 10 * time.Minute
	return c
}()

type bookSettings struct {
	st       *store.Store
	probe    func(context.Context, string, string, string) string
	metadata func(context.Context, string, string) error
	webform  func(context.Context, string, string, string) error
}

func newBookSettings(st *store.Store, client *http.Client) bookSettings {
	return bookSettings{st: st, probe: func(ctx context.Context, url, user, password string) string {
		return bookcatalog.CheckOPDS(ctx, client, url, user, password)
	}, webform: func(ctx context.Context, address, user, secret string) error {
		return bookcatalog.CheckWebForm(ctx, client, address, user, secret)
	}, metadata: func(ctx context.Context, kind, key string) error {
		provider, err := bookcatalog.Metadata(client, kind, key)
		if err != nil {
			return err
		}
		// 只用固定检索词检查官方接口，不发送书架、用户搜索记录或来源名称。
		_, err = provider.Search(ctx, "book", "")
		return err
	}}
}

func registerBookAccount(api *http.ServeMux, au *authn, st *store.Store) {
	b := newBookSettings(st, bookClient)
	api.HandleFunc("GET /api/v1/settings/books", b.get)
	api.HandleFunc("PUT /api/v1/settings/books", au.fresh(b.connect))
	api.HandleFunc("POST /api/v1/settings/books/check", b.check)
	api.HandleFunc("DELETE /api/v1/settings/books", au.fresh(b.disconnect))
}

func bookView(w http.ResponseWriter, st store.State, saved *store.BookSource) {
	w.Header().Set("Cache-Control", "no-store")
	sources := make([]map[string]any, 0, len(st.BookSources))
	for _, b := range st.BookSources {
		sources = append(sources, map[string]any{
			"id": b.ID, "revision": b.Revision, "name": b.Name, "kind": b.Kind, "url": b.URL,
			"enabled": !b.Disabled, "authenticated": b.Password != "", "browse": b.Kind == "opds",
			"search": b.Kind == "opds" && !b.BrowseOnly || bookcatalog.IsMetadata(b.Kind) || b.Kind == "webform",
			"cookie": b.Kind == "webform" && b.User == "" && b.Password != "",
		})
	}
	a := st.DefaultBookAccount()
	view := map[string]any{"url": a.URL, "revision": a.Revision, "sources": sources}
	// 同名来源可以属于不同账号。页面只对本次保存的连接版本应用搜索范围。
	if saved != nil {
		view["saved_revision"] = saved.Revision
	}
	writeJSON(w, http.StatusOK, view)
}

func (b bookSettings) get(w http.ResponseWriter, _ *http.Request) {
	bookView(w, b.st.Get(), nil)
}

func bookChanged(w http.ResponseWriter) {
	writeErr(w, http.StatusConflict, "book_changed", "图书连接已更改，请重新打开设置。")
}
func badSource(w http.ResponseWriter) {
	writeErr(w, http.StatusBadRequest, "book_source", "请检查来源名称、类型和地址。")
}

// 只返回已知状态，不把第三方的错误正文、账号或授权头传给浏览器。
func (b bookSettings) verify(w http.ResponseWriter, r *http.Request, before bookSelection, target *store.BookSource) bool {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	result := "ok"
	var err error
	switch target.Kind {
	case "opds":
		result = b.probe(ctx, target.URL, target.User, target.Password)
		target.BrowseOnly = result == "browse"
	case "openlibrary", "googlebooks":
		err = b.metadata(ctx, target.Kind, target.Password)
	case "webform":
		err = b.webform(ctx, target.URL, target.User, target.Password)
	case "website":
		// 网站入口仅供浏览器打开。服务器不探测其登录状态，也不代为请求。
	default:
		badSource(w)
		return false
	}
	if r.Context().Err() != nil {
		return false
	}
	if !before.matches(b.st.Get()) {
		bookChanged(w)
		return false
	}
	if err != nil {
		writeCatalogError(w, err)
		return false
	}
	switch result {
	case "ok", "browse":
		return true
	case "credentials":
		writeErr(w, 422, "book_reader", "请检查 OPDS 阅读器账号和密码。")
	case "missing":
		writeErr(w, 422, "book_catalog", "请确认图书服务地址正确且已启用 OPDS 目录。")
	default:
		writeErr(w, 502, "book_offline", "暂时无法访问图书服务，请稍后重试。原有设置已保留。")
	}
	return false
}

// 单独比较这一个连接，编辑其他来源既不干扰验证，也不应使已签发的引用失效。
type bookSelection struct {
	source      store.BookSource
	legacy, add bool
}

func (s bookSelection) matches(st store.State) bool {
	if s.add {
		return true
	}
	if s.legacy {
		current, _ := st.BookSource("")
		return current.ID == s.source.ID && st.DefaultBookAccount() == s.source.BookAccount
	}
	current, ok := st.BookSource(s.source.ID)
	return ok && current == s.source
}
func selectSource(st store.State, id, rev string, add bool) (bookSelection, bool) {
	if add {
		return bookSelection{add: true}, id == "" && rev == ""
	}
	source, found := st.BookSource(id)
	if id == "" && !found {
		source.BookAccount = st.DefaultBookAccount()
	}
	return bookSelection{source: source, legacy: id == ""}, (found || id == "") && source.Revision == rev
}

func (b bookSettings) connect(w http.ResponseWriter, r *http.Request) {
	var id, name, kind, address, user, password, revision string
	var enabled *bool
	fields := map[string]any{"source_id": &id, "name": &name, "kind": &kind, "url": &address, "user": &user, "password": &password, "revision": &revision, "enabled": &enabled}
	if readSettingFields(w, r, fields) != nil || fields["enabled"] == nil && enabled == nil {
		badSource(w)
		return
	}
	st := b.st.Get()
	before, ok := selectSource(st, id, revision, id == "" && kind != "")
	if !ok || fields["revision"] != nil {
		bookChanged(w)
		return
	}
	old := before.source
	if id != "" && enabled != nil && fields["kind"] != nil && fields["name"] != nil && fields["url"] != nil && fields["user"] != nil && fields["password"] != nil {
		next := old
		next.Disabled = !*enabled
		if next.Disabled == old.Disabled {
			bookView(w, st, nil)
			return
		}
		next.Revision = store.NewID()
		b.replace(w, before, &next)
		return
	}
	if old.ID == "" && len(st.BookSources) >= 32 {
		badSource(w)
		return
	}
	if before.legacy {
		kind, name = "opds", old.Name
		if name == "" {
			name = "OPDS"
		}
	}
	name = strings.TrimSpace(name)
	if !validSkillText(name, 60, false) || old.ID != "" && kind != old.Kind || fields["source_id"] == nil && id == "" && before.legacy {
		badSource(w)
		return
	}
	next := store.BookSource{ID: old.ID, Name: name, Kind: kind, Disabled: old.Disabled}
	if next.ID == "" {
		next.ID = store.NewID()
	}
	if enabled != nil {
		next.Disabled = !*enabled
	}
	next.Revision = store.NewID()
	var err error
	switch kind {
	case "opds":
		next.URL, err = bookcatalog.NormalizeService(address)
		if err != nil {
			writeErr(w, 400, "book_address", "请填写 HTTPS 目录地址，不含账号、参数或片段。")
			return
		}
		user = strings.TrimSpace(user)
		if old.Password != "" && password == "" || (user == "") != (password == "") || len(user) > 256 || strings.Contains(user, ":") || strings.IndexFunc(user, unicode.IsControl) >= 0 ||
			password != "" && strings.TrimSpace(password) == "" || len(password) > 1024 || strings.IndexFunc(password, unicode.IsControl) >= 0 {
			writeErr(w, 400, "book_reader", "请检查 OPDS 阅读器账号和密码。")
			return
		}
		next.User, next.Password = user, password
	case "webform":
		next.URL, err = bookcatalog.NormalizeWebsite(address)
		if err != nil {
			badSource(w)
			return
		}
		user = strings.TrimSpace(user)
		if user == "" && password != "" {
			// 允许粘贴一整行 Cookie 请求头。仍由同一解析器拒绝多行、响应属性和验证令牌。
			if header, value, ok := strings.Cut(password, ":"); ok && strings.EqualFold(strings.Trim(header, " "), "Cookie") {
				password = value
			}
			password = strings.Trim(password, " ")
			if _, err := skillsite.ParseCookie(password); err != nil {
				writeCatalogError(w, bookcatalog.ErrWebCookie)
				return
			}
		}
		if old.Password != "" && old.URL != next.URL && password == "" || user != "" &&
			(!validSkillText(user, 256, false) || strings.TrimSpace(password) == "" || len(password) > 4096 || strings.IndexFunc(password, unicode.IsControl) >= 0) {
			writeCatalogError(w, bookcatalog.ErrWebLogin)
			return
		}
		next.User, next.Password = user, password
	case "website":
		next.URL, err = bookcatalog.NormalizeWebsite(address)
		if err != nil || user != "" || password != "" {
			badSource(w)
			return
		}
	case "googlebooks", "openlibrary":
		if address != "" || user != "" || kind == "openlibrary" && password != "" {
			badSource(w)
			return
		}
		if kind == "googlebooks" && !bookcatalog.ValidAPIKey(password) {
			writeCatalogError(w, bookcatalog.ErrAPIKey)
			return
		}
		next.Password = password
	default:
		badSource(w)
		return
	}
	if b.verify(w, r, before, &next) {
		b.replace(w, before, &next)
	}
}

func (b bookSettings) current(w http.ResponseWriter, r *http.Request) (bookSelection, bool) {
	var id, revision string
	fields := map[string]any{"source_id": &id, "revision": &revision}
	if readSettingFields(w, r, fields) != nil {
		badSource(w)
		return bookSelection{}, false
	}
	old, ok := selectSource(b.st.Get(), id, revision, false)
	if !ok || revision == "" || old.source.ID == "" {
		bookChanged(w)
		return bookSelection{}, false
	}
	return old, true
}

func (b bookSettings) check(w http.ResponseWriter, r *http.Request) {
	current, ok := b.current(w, r)
	if !ok {
		return
	}
	next := current.source
	if next.Kind == "website" || next.Disabled {
		badSource(w)
		return
	}
	if b.verify(w, r, current, &next) {
		if next.BrowseOnly != current.source.BrowseOnly {
			b.replace(w, current, &next)
			return
		}
		bookView(w, b.st.Get(), nil)
	}
}

func (b bookSettings) disconnect(w http.ResponseWriter, r *http.Request) {
	if old, ok := b.current(w, r); ok {
		b.replace(w, old, nil)
	}
}

func (b bookSettings) replace(w http.ResponseWriter, old bookSelection, next *store.BookSource) {
	changed := errors.New("图书连接已更改")
	limit := errors.New("来源数已达上限")
	err := b.st.UpdateChecked(func(st *store.State) error {
		if !old.matches(*st) {
			return changed
		}
		if old.source.ID == "" {
			if len(st.BookSources) >= 32 {
				return limit
			}
			st.BookSources = append(st.BookSources, *next)
			return nil
		}
		i := slices.IndexFunc(st.BookSources, func(s store.BookSource) bool { return s.ID == old.source.ID })
		if next == nil || old.source.Revision != next.Revision {
			st.BookImports.Forget(old.source.ID)
		}
		// 从“没有可用目录”到重新停用也必须更新空配置的编号。
		if old.source.Kind == "opds" && (next == nil || next.Disabled) {
			st.BookEpoch = store.NewID()
		}
		if next == nil {
			st.BookSources = slices.Delete(st.BookSources, i, i+1)
		} else {
			st.BookSources[i] = *next
		}
		return nil
	})
	switch err {
	case nil:
		bookView(w, b.st.Get(), next)
	case changed:
		bookChanged(w)
	case limit:
		badSource(w)
	default:
		writeErr(w, 500, "save_failed", "保存失败。")
	}
}
