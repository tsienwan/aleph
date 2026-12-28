package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/tsienwan/aleph/internal/bookcatalog"
	"github.com/tsienwan/aleph/internal/skillsite"
	"github.com/tsienwan/aleph/internal/store"
)

// 凭据只保管在本机。列表和技能只读这一份公开信息，不提供取回账号或秘密的接口。
type credentialInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Origin   string `json:"origin"`
	Revision string `json:"revision"`
}

type storedCredential struct {
	credentialInfo
	User   string `json:"user"`
	Secret string `json:"secret"`
}

type credentialFile[T credentialInfo | storedCredential] struct {
	Version     int `json:"version"`
	Credentials []T `json:"credentials"`
}

const maxCredentials = 50

var (
	credentialID           = regexp.MustCompile(`^cred_[0-9a-f]{16}$`)
	errCredentialInvalid   = errors.New("请检查凭据的名称、类型、账号和密钥。")
	errCredentialOrigin    = errors.New("服务地址只接受 HTTPS 来源，不含账号、路径、参数或片段。")
	errCredentialCookie    = errors.New("请填写单行登录 Cookie，格式为 名称=值，多个用分号分隔。请勿填写验证令牌。")
	errCredentialChanged   = errors.New("凭据已更改或移除，请刷新后重试。")
	errCredentialDuplicate = errors.New("该凭据名称已被使用，请换一个名称。")
	errCredentialInUse     = errors.New("仍有技能使用这份凭据，请先移除引用。")
	errCredentialTarget    = errors.New("不能更换已有凭据的类型或服务地址，请新建凭据。")
	errCredentialLimit     = errors.New("最多保存 50 份自定义凭据。")
	errCredentialStorage   = errors.New("暂时无法读取或保存凭据。")
)

type credentialSettings struct{ st *store.Store }

func registerCredentials(api *http.ServeMux, au *authn, st *store.Store) {
	s := credentialSettings{st}
	api.HandleFunc("GET /api/v1/settings/credentials", s.list)
	api.HandleFunc("POST /api/v1/settings/credentials", au.fresh(s.change))
	api.HandleFunc("PUT /api/v1/settings/credentials/{id}", au.fresh(s.change))
	api.HandleFunc("DELETE /api/v1/settings/credentials/{id}", au.fresh(s.change))
}

func loadCredentials[T credentialInfo | storedCredential](raw string) (credentialFile[T], error) {
	if raw == "" {
		return credentialFile[T]{Version: 1, Credentials: []T{}}, nil
	}
	var file credentialFile[T]
	if json.Unmarshal([]byte(raw), &file) != nil || file.Version != 1 || file.Credentials == nil || len(file.Credentials) > maxCredentials {
		return credentialFile[T]{}, errCredentialStorage
	}
	return file, nil
}

func credentialList(raw string) ([]credentialInfo, error) {
	file, err := loadCredentials[credentialInfo](raw)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, x := range file.Credentials {
		if !credentialID.MatchString(x.ID) || seen[x.ID] || x.Revision == "" {
			return nil, errCredentialStorage
		}
		seen[x.ID] = true
	}
	return file.Credentials, nil
}

func (s credentialSettings) list(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		writeErr(w, 400, "bad_request", "不接受额外参数。")
		return
	}
	list, err := credentialList(s.st.Get().CustomCredentials)
	if err != nil {
		writeErr(w, 500, "save_failed", errCredentialStorage.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"credentials": list})
}

func readCredential(w http.ResponseWriter, r *http.Request, x *storedCredential) error {
	fields := map[string]any{}
	if r.Method != http.MethodDelete {
		fields["name"], fields["kind"], fields["origin"] = &x.Name, &x.Kind, &x.Origin
		fields["user"], fields["secret"] = &x.User, &x.Secret
	}
	if r.Method != http.MethodPost {
		fields["revision"] = &x.Revision
	}
	if err := readSettingFields(w, r, fields); err != nil {
		return err
	}
	if fields["revision"] != nil {
		return errCredentialChanged
	}
	if len(fields) != 0 {
		return errCredentialInvalid
	}
	return nil
}

// 只接受请求的 Cookie 值，不接受响应的 Set-Cookie 属性、重复名称或浏览器验证令牌。
// 解析失败统一返回固定错误，不把原值或解析器的错误传到页面和日志。
func normalizeCredentialCookie(raw string) (string, error) {
	if len(raw) > 4096 || !validSkillText(raw, 4096, false) {
		return "", errCredentialCookie
	}
	raw = strings.Trim(raw, " ")
	if name, value, ok := strings.Cut(raw, ":"); ok && strings.EqualFold(name, "Cookie") {
		raw = value
	}
	cookies, err := skillsite.ParseCookie(raw)
	if err != nil {
		return "", errCredentialCookie
	}
	parts := make([]string, 0, len(cookies))
	for _, c := range cookies {
		parts = append(parts, c.String())
	}
	value := strings.Join(parts, "; ")
	if len(value) > 4096 {
		return "", errCredentialCookie
	}
	return value, nil
}

func (x *storedCredential) validate() error {
	if !validSkillText(x.Name, 48, false) || x.Kind != "cookie" && !validSkillText(x.Secret, 4096, false) {
		return errCredentialInvalid
	}
	x.Name = strings.TrimSpace(x.Name)
	x.Origin = strings.TrimSpace(x.Origin)
	switch x.Kind {
	case "password":
		if !validSkillText(x.User, 256, false) {
			return errCredentialInvalid
		}
	case "bearer", "api_key":
		if x.User != "" {
			return errCredentialInvalid
		}
	case "cookie":
		if x.User != "" {
			return errCredentialInvalid
		}
		if x.Origin == "" {
			return errCredentialOrigin
		}
		value, err := normalizeCredentialCookie(x.Secret)
		if err != nil {
			return err
		}
		x.Secret = value
	default:
		return errCredentialInvalid
	}
	if x.Origin != "" {
		// 图书入口还接受 /opds，此处不允许任何子路径。只整理地址，不连接服务。
		u, err := url.Parse(x.Origin)
		if err != nil || u.Path != "" && u.Path != "/" {
			return errCredentialOrigin
		}
		x.Origin, err = bookcatalog.NormalizeOrigin(x.Origin)
		if err != nil {
			return errCredentialOrigin
		}
	}
	return nil
}

func (s credentialSettings) save(method string, x storedCredential) ([]credentialInfo, error) {
	// 返回这次写入的快照。并发重命名或移除后再添加同名项时，不能给技能选中另一份凭据。
	var saved []credentialInfo
	err := s.st.UpdateChecked(func(st *store.State) error {
		file, err := loadCredentials[storedCredential](st.CustomCredentials)
		if err != nil {
			return err
		}
		list := file.Credentials
		idx := -1
		if method != http.MethodPost {
			idx = slices.IndexFunc(list, func(c storedCredential) bool { return c.ID == x.ID })
			if !credentialID.MatchString(x.ID) || idx < 0 || x.Revision == "" || list[idx].Revision != x.Revision {
				return errCredentialChanged
			}
		}
		if method == http.MethodDelete {
			// 直接检查完整技能库，包括当前因禁用主机而隐藏的技能，不向页面返回引用者。
			skills, err := loadCustomSkills(st.CustomSkills)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(skills.Skills, func(y customSkill) bool { return slices.Contains(y.Requires, x.ID) }) {
				return errCredentialInUse
			}
			list = slices.Delete(list, idx, idx+1)
		} else {
			if err := x.validate(); err != nil {
				return err
			}
			if idx >= 0 && (x.Kind != list[idx].Kind || x.Origin != list[idx].Origin) {
				return errCredentialTarget
			}
			switch strings.ToLower(x.Name) {
			case "资源搜索", "联网查资料", "图书账号", "z-library":
				return errCredentialDuplicate
			}
			if slices.Contains(skillServices[:], strings.ToLower(x.Name)) {
				return errCredentialDuplicate
			}
			for i, c := range list {
				if i != idx && strings.EqualFold(c.Name, x.Name) {
					return errCredentialDuplicate
				}
			}
			x.Revision = store.NewID()
			if idx >= 0 {
				list[idx] = x
			} else {
				if len(list) >= maxCredentials {
					return errCredentialLimit
				}
				x.ID = "cred_" + store.NewID()
				list = append(list, x)
			}
		}
		file.Credentials = list
		data, err := json.Marshal(file)
		if err != nil {
			return err
		}
		st.CustomCredentials = string(data)
		saved, err = credentialList(st.CustomCredentials)
		return err
	})
	return saved, err
}

func (s credentialSettings) change(w http.ResponseWriter, r *http.Request) {
	x := storedCredential{}
	x.ID = r.PathValue("id")
	var saved []credentialInfo
	err := readCredential(w, r, &x)
	if err == nil {
		saved, err = s.save(r.Method, x)
	}
	switch err {
	case nil:
		writeJSON(w, 200, map[string]any{"credentials": saved})
	case errSkillJSON:
		writeErr(w, 400, "bad_request", err.Error())
	case errCredentialInvalid:
		writeErr(w, 400, "credential_invalid", err.Error())
	case errCredentialOrigin:
		writeErr(w, 400, "credential_origin", err.Error())
	case errCredentialCookie:
		writeErr(w, 400, "credential_cookie", err.Error())
	case errCredentialChanged:
		writeErr(w, 409, "credential_changed", err.Error())
	case errCredentialDuplicate:
		writeErr(w, 409, "credential_duplicate", err.Error())
	case errCredentialInUse:
		writeErr(w, 409, "credential_in_use", err.Error())
	case errCredentialTarget:
		writeErr(w, 409, "credential_target", err.Error())
	case errCredentialLimit:
		writeErr(w, 409, "credential_limit", err.Error())
	default:
		writeErr(w, 500, "save_failed", errCredentialStorage.Error())
	}
}
