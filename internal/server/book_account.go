package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"github.com/tsienwan/aleph/internal/bookcatalog"
	"github.com/tsienwan/aleph/internal/store"
)

// 只管理本机所有者的阅读器连接。来源站登录在图书服务完成，助手拿不到阅读器凭据。
type bookSettings struct {
	st    *store.Store
	probe func(context.Context, string, string, string) string
}

func registerBookAccount(api *http.ServeMux, au *authn, st *store.Store) {
	b := bookSettings{st, bookcatalog.Probe}
	api.HandleFunc("GET /api/v1/settings/books", b.get)
	api.HandleFunc("PUT /api/v1/settings/books", au.fresh(b.connect))
	api.HandleFunc("POST /api/v1/settings/books/check", b.check)
	api.HandleFunc("DELETE /api/v1/settings/books", au.fresh(b.disconnect))
}

func bookView(w http.ResponseWriter, account store.BookAccount) {
	writeJSON(w, http.StatusOK, map[string]string{"url": account.URL, "revision": account.Revision})
}

func (b bookSettings) get(w http.ResponseWriter, _ *http.Request) {
	bookView(w, b.st.Get().BookAccount)
}

func bookChanged(w http.ResponseWriter) {
	writeErr(w, http.StatusConflict, "book_changed", "图书连接已更改，请重新打开设置。")
}

// 只返回已知状态，不把第三方的错误正文、账号或授权头传给浏览器。
func (b bookSettings) verify(w http.ResponseWriter, r *http.Request, before, target store.BookAccount) bool {
	result := b.probe(r.Context(), target.URL, target.User, target.Password)
	if r.Context().Err() != nil {
		return false
	}
	// 检查期间可能已换账号或断开，即便失败也不能把旧结果显示给新连接。
	if b.st.Get().BookAccount != before {
		bookChanged(w)
		return false
	}
	switch result {
	case "ok":
		return true
	case "credentials":
		writeErr(w, http.StatusUnprocessableEntity, "book_reader", "请检查 OPDS 阅读器账号和密码。")
	case "missing":
		writeErr(w, http.StatusUnprocessableEntity, "book_catalog", "请确认图书服务地址正确且已启用 OPDS 目录。")
	case "login":
		writeErr(w, http.StatusUnprocessableEntity, "book_login", "请在图书服务中重新登录 Z-Library，然后再检查连接。")
	default:
		writeErr(w, http.StatusBadGateway, "book_offline", "暂时无法访问图书服务，请稍后重试。原有设置已保留。")
	}
	return false
}

func (b bookSettings) connect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL      string  `json:"url"`
		User     string  `json:"user"`
		Password string  `json:"password"`
		Revision *string `json:"revision"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	old := b.st.Get().BookAccount
	if in.Revision == nil || *in.Revision != old.Revision {
		bookChanged(w)
		return
	}
	origin, err := bookcatalog.NormalizeService(in.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "book_address", "请填写图书服务的 HTTPS 地址，不含账号、参数或其他路径。")
		return
	}
	// 更改连接一律使用本次明确填写的凭据。旧连接在新连接验证成功前保持不变。
	user := strings.TrimSpace(in.User)
	if user == "" || len(user) > 256 || strings.Contains(user, ":") || strings.IndexFunc(user, unicode.IsControl) >= 0 ||
		strings.TrimSpace(in.Password) == "" || len(in.Password) > 1024 || strings.IndexFunc(in.Password, unicode.IsControl) >= 0 {
		writeErr(w, http.StatusBadRequest, "book_reader", "请检查 OPDS 阅读器账号和密码。")
		return
	}
	next := store.BookAccount{URL: origin, User: user, Password: in.Password, Revision: store.NewID()}
	if b.verify(w, r, old, next) {
		b.replace(w, old, next)
	}
}

func (b bookSettings) current(w http.ResponseWriter, r *http.Request) (store.BookAccount, bool) {
	var in struct {
		Revision string `json:"revision"`
	}
	if !readJSON(w, r, &in) {
		return store.BookAccount{}, false
	}
	old := b.st.Get().BookAccount
	if in.Revision == "" || old.Revision != in.Revision || old.URL == "" {
		bookChanged(w)
		return store.BookAccount{}, false
	}
	return old, true
}

func (b bookSettings) check(w http.ResponseWriter, r *http.Request) {
	current, ok := b.current(w, r)
	if ok && b.verify(w, r, current, current) {
		bookView(w, current)
	}
}

func (b bookSettings) disconnect(w http.ResponseWriter, r *http.Request) {
	if old, ok := b.current(w, r); ok {
		// 保留新编号，避免较早发起的首次连接在断开后仍把空配置认成原来的状态。
		b.replace(w, old, store.BookAccount{Revision: store.NewID()})
	}
}

func (b bookSettings) replace(w http.ResponseWriter, old, next store.BookAccount) {
	changed := errors.New("图书连接已更改")
	err := b.st.UpdateChecked(func(st *store.State) error {
		if st.BookAccount != old {
			return changed
		}
		st.BookAccount = next
		return nil
	})
	switch err {
	case nil:
		bookView(w, next)
	case changed:
		bookChanged(w)
	default:
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败。")
	}
}
