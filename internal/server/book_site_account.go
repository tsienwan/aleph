package server

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"github.com/tsienwan/aleph/internal/bookcatalog"
	"github.com/tsienwan/aleph/internal/booksite"
	"github.com/tsienwan/aleph/internal/store"
)

// 来源站会话与自建目录、技能凭据相互独立。站点密码只用于本次登录。
type bookSiteAccount struct {
	st    *store.Store
	login func(context.Context, string, string, string) (string, error)
	check func(context.Context, string, string) error
}

func registerBookSiteAccount(api *http.ServeMux, au *authn, st *store.Store) {
	b := bookSiteAccount{st: st, login: booksite.Login, check: booksite.Check}
	api.HandleFunc("GET /api/v1/settings/books/site", b.get)
	api.HandleFunc("PUT /api/v1/settings/books/site", au.fresh(b.change))
	api.HandleFunc("POST /api/v1/settings/books/site/check", au.fresh(b.change))
	api.HandleFunc("DELETE /api/v1/settings/books/site", au.fresh(b.change))
}

func bookSiteView(w http.ResponseWriter, site store.BookSite) {
	writeJSON(w, http.StatusOK, map[string]string{"origin": site.Origin, "revision": site.Revision})
}

func (b bookSiteAccount) get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.RawQuery != "" || r.ContentLength != 0 {
		writeErr(w, 400, "bad_request", "不接受额外参数。")
		return
	}
	bookSiteView(w, b.st.Get().BookSite)
}

func (b bookSiteAccount) change(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var revision, origin, user, password, cookie string
	fields := map[string]any{"revision": &revision}
	if r.Method == http.MethodPut {
		fields["origin"], fields["user"], fields["password"], fields["cookie"] = &origin, &user, &password, &cookie
	}
	if readSettingFields(w, r, fields) != nil {
		writeErr(w, 400, "bad_request", "请检查图书网站连接参数。")
		return
	}
	old := b.st.Get().BookSite
	if fields["revision"] != nil || revision != old.Revision || r.Method != http.MethodPut && (old.Origin == "" || old.Cookie == "" || revision == "") {
		bookChanged(w)
		return
	}
	if len(fields) != 0 {
		writeErr(w, 400, "bad_request", "请填写完整的图书网站连接参数。")
		return
	}
	if r.Method == http.MethodDelete {
		// 保留新编号，避免另一台设备上尚未完成的首次登录在断开后重建会话。
		b.replace(w, r, old, store.BookSite{Revision: store.NewID()})
		return
	}
	if r.Method == http.MethodPost {
		if b.verified(w, r, old, b.check(r.Context(), old.Origin, old.Cookie)) {
			bookSiteView(w, old)
		}
		return
	}

	origin, err := bookcatalog.NormalizeSource(origin)
	if err != nil {
		writeBookSiteError(w, booksite.ErrTarget)
		return
	}
	// 即便沿用原站点也不回填旧秘密。两种登录方式均只保存本次验证过的会话。
	if cookie != "" {
		if user != "" || password != "" {
			writeErr(w, 400, "credential_invalid", errCredentialInvalid.Error())
			return
		}
		cookie, err = normalizeCredentialCookie(cookie)
		if err == nil {
			cookie, err = booksite.NormalizeCookie(cookie)
		}
		if err != nil {
			writeErr(w, 400, "credential_cookie", errCredentialCookie.Error())
			return
		}
		err = b.check(r.Context(), origin, cookie)
	} else {
		user = strings.TrimSpace(user)
		addr, parseErr := mail.ParseAddress(user)
		if parseErr != nil || addr.Address != user || !validSkillText(user, 254, false) || !validSkillText(password, 1024, false) {
			writeErr(w, 400, "credential_invalid", errCredentialInvalid.Error())
			return
		}
		cookie, err = b.login(r.Context(), origin, user, password)
		if err == nil {
			cookie, err = booksite.NormalizeCookie(cookie)
		}
	}
	if b.verified(w, r, old, err) {
		b.replace(w, r, old, store.BookSite{Origin: origin, Cookie: cookie, Revision: store.NewID()})
	}
}

// 比较登录前的完整快照。过期的检查结果或错误都不能显示在新账号下。
func (b bookSiteAccount) verified(w http.ResponseWriter, r *http.Request, old store.BookSite, err error) bool {
	if r.Context().Err() != nil {
		return false
	}
	if b.st.Get().BookSite != old {
		bookChanged(w)
		return false
	}
	if err != nil {
		writeBookSiteError(w, err)
		return false
	}
	return true
}

func (b bookSiteAccount) replace(w http.ResponseWriter, r *http.Request, old, next store.BookSite) {
	changed := errors.New("图书网站会话已更改")
	err := b.st.UpdateChecked(func(st *store.State) error {
		if st.BookSite != old {
			return changed
		}
		if err := r.Context().Err(); err != nil {
			return err
		}
		st.BookSite = next
		return nil
	})
	switch err {
	case nil:
		bookSiteView(w, next)
	case changed:
		bookChanged(w)
	default:
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败。")
	}
}
