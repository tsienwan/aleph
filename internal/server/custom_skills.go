package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/store"
)

// 自定义技能只保存说明文字。Requires 声明依赖的服务，不读取凭据、不授权、不执行。
type customSkill struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Instructions string   `json:"instructions"`
	Requires     []string `json:"requires"`
	Revision     string   `json:"revision"`
}

type customSkillFile struct {
	Version int           `json:"version"`
	Skills  []customSkill `json:"skills"`
}

var (
	skillServices = [...]string{"indexer", "lumibox", "meta", "books", "hermes", "openclaw", "codex", "hostower"}

	errSkillJSON     = errors.New("请求内容不是合法的 JSON。")
	errSkillFields   = errors.New("请检查技能名称、简介和使用说明的长度与内容。")
	errSkillRequires = errors.New("请选择可用的服务，不要重复选择。")
	errSkillName     = errors.New("该技能名称已被使用，请换一个名称。")
	errSkillLimit    = errors.New("最多保存 32 个自定义技能。")
	errSkillChanged  = errors.New("技能已更改或移除，请刷新后重试。")
	errSkillStorage  = errors.New("暂时无法读取或保存自定义技能。")
)

type customSkillSettings struct{ st *store.Store }

func registerCustomSkills(api *http.ServeMux, au *authn, st *store.Store) {
	s := customSkillSettings{st}
	api.HandleFunc("GET /api/v1/settings/custom-skills", s.list)
	api.HandleFunc("POST /api/v1/settings/custom-skills", au.fresh(s.change))
	api.HandleFunc("POST /api/v1/settings/custom-skills/{id}/read", au.fresh(s.readPage))
	api.HandleFunc("PUT /api/v1/settings/custom-skills/{id}", au.fresh(s.change))
	api.HandleFunc("DELETE /api/v1/settings/custom-skills/{id}", au.fresh(s.change))
}

func loadCustomSkills(raw string) (customSkillFile, error) {
	if raw == "" {
		return customSkillFile{Version: 1, Skills: []customSkill{}}, nil
	}
	var file customSkillFile
	if json.Unmarshal([]byte(raw), &file) != nil || file.Version != 1 || file.Skills == nil {
		return customSkillFile{}, errSkillStorage
	}
	return file, nil
}

func (s customSkillSettings) list(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		writeErr(w, 400, "bad_request", "不接受额外参数。")
		return
	}
	st := s.st.Get()
	file, err := loadCustomSkills(st.CustomSkills)
	if err != nil {
		writeErr(w, 500, "custom_skill_unavailable", errSkillStorage.Error())
		return
	}
	if !st.Hosts {
		// 名称和说明也可能包含主机信息，整条隐藏，原文留在本机。
		file.Skills = slices.DeleteFunc(file.Skills, func(x customSkill) bool { return slices.Contains(x.Requires, "hostower") })
	}
	writeJSON(w, 200, map[string]any{"skills": file.Skills})
}

// 技能和凭据逐项核对每种操作允许的字段。删除已读取的键，留给调用方核对缺失项。
func readSettingFields(w http.ResponseWriter, r *http.Request, fields map[string]any) error {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<10))
	if err != nil || !utf8.Valid(body) || r.URL.RawQuery != "" {
		return errSkillJSON
	}
	d := json.NewDecoder(bytes.NewReader(body))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return errSkillJSON
	}
	for d.More() {
		tok, err := d.Token()
		key, ok := tok.(string)
		if err != nil || !ok || fields[key] == nil {
			return errSkillJSON
		}
		if str, ok := fields[key].(*string); ok {
			// Decode 到 string 会把 null 当成空串，无法区分主动清空和类型错误。
			v, err := d.Token()
			s, ok := v.(string)
			if err != nil || !ok {
				return errSkillJSON
			}
			*str = s
		} else if d.Decode(fields[key]) != nil {
			return errSkillJSON
		}
		delete(fields, key)
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return errSkillJSON
	}
	return nil
}

func readCustomSkill(w http.ResponseWriter, r *http.Request, in *customSkill) error {
	fields := map[string]any{}
	if r.Method != http.MethodDelete {
		fields["name"], fields["description"] = &in.Name, &in.Description
		fields["instructions"], fields["requires"] = &in.Instructions, &in.Requires
	}
	if r.Method != http.MethodPost {
		fields["revision"] = &in.Revision
	}
	if err := readSettingFields(w, r, fields); err != nil {
		return err
	}
	// 表中剩下的是省略的必填字段。沿用对应的输入错误，不能把省略依赖当成清空。
	switch {
	case len(fields) == 0:
		return nil
	case fields["revision"] != nil:
		return errSkillChanged
	case len(fields) == 1 && fields["requires"] != nil:
		return errSkillRequires
	default:
		return errSkillFields
	}
}

func validSkillText(s string, limit int, multiline bool) bool {
	if strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > limit {
		return false
	}
	for _, r := range s {
		// 避免方向控制符改变预览中的阅读顺序。名称和简介只允许单行。
		if r >= '\u202a' && r <= '\u202e' || r >= '\u2066' && r <= '\u2069' ||
			!multiline && (r == '\u2028' || r == '\u2029') {
			return false
		}
		if unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\r' || r == '\t')) {
			return false
		}
	}
	return true
}

func (x *customSkill) validate(hosts bool, credentials []credentialInfo) error {
	if !validSkillText(x.Name, 48, false) || !validSkillText(x.Description, 180, false) || !validSkillText(x.Instructions, 8000, true) {
		return errSkillFields
	}
	x.Name = strings.TrimSpace(x.Name)
	x.Description = strings.TrimSpace(x.Description)
	x.Instructions = strings.TrimSpace(x.Instructions)
	switch strings.ToLower(x.Name) {
	case "aleph-resources", "ebook-library", "aleph-skill-creator", "aleph-production", "资源搜索与保存", "电子书检索与整理", "制作技能", "分工制作",
		"create-xiaohongshu", "create-douyin", "create-bilibili", "create-tiktok":
		return errSkillName
	}
	if x.Requires == nil || len(x.Requires) > len(skillServices)+len(credentials) {
		return errSkillRequires
	}
	for i, key := range x.Requires {
		known := slices.Contains(skillServices[:], key) || slices.ContainsFunc(credentials, func(c credentialInfo) bool { return c.ID == key })
		if !known || slices.Contains(x.Requires[:i], key) || key == "hostower" && !hosts {
			return errSkillRequires
		}
	}
	return nil
}

func (f *customSkillFile) edit(method string, x customSkill, hosts bool, credentials []credentialInfo) error {
	idx := -1
	if method != http.MethodPost {
		idx = slices.IndexFunc(f.Skills, func(y customSkill) bool { return y.ID == x.ID })
		if idx < 0 || x.Revision == "" || x.Revision != f.Skills[idx].Revision || !hosts && slices.Contains(f.Skills[idx].Requires, "hostower") {
			return errSkillChanged
		}
		if method == http.MethodDelete {
			f.Skills = slices.Delete(f.Skills, idx, idx+1)
			return nil
		}
	}
	if err := x.validate(hosts, credentials); err != nil {
		return err
	}
	for i, other := range f.Skills {
		if i != idx && strings.EqualFold(other.Name, x.Name) {
			return errSkillName
		}
	}
	x.Revision = store.NewID()
	if idx >= 0 {
		f.Skills[idx] = x
	} else {
		if len(f.Skills) >= 32 {
			return errSkillLimit
		}
		x.ID = store.NewID()
		f.Skills = append(f.Skills, x)
	}
	return nil
}

func (s customSkillSettings) save(method string, x customSkill) error {
	// 部署时禁用主机不会改动落盘的开关，写入时还要核对锁内的当前设置。
	disabled := s.st.HostsDisabled()
	return s.st.UpdateChecked(func(st *store.State) error {
		file, err := loadCustomSkills(st.CustomSkills)
		if err != nil {
			return err
		}
		// 和凭据删除用同一个 UpdateChecked，不能在检查后、保存前删掉依赖。
		var credentials []credentialInfo
		if slices.ContainsFunc(x.Requires, func(id string) bool { return strings.HasPrefix(id, "cred_") }) {
			credentials, err = credentialList(st.CustomCredentials)
			if err != nil {
				return errSkillStorage
			}
		}
		if err := file.edit(method, x, !disabled && st.Hosts, credentials); err != nil {
			return err
		}
		data, err := json.Marshal(file)
		if err != nil {
			return err
		}
		st.CustomSkills = string(data)
		return nil
	})
}

func (s customSkillSettings) change(w http.ResponseWriter, r *http.Request) {
	x := customSkill{ID: r.PathValue("id")}
	err := readCustomSkill(w, r, &x)
	if err == nil {
		err = s.save(r.Method, x)
	}
	switch err {
	case nil:
		s.list(w, r)
	case errSkillJSON:
		writeErr(w, 400, "bad_request", err.Error())
	case errSkillFields:
		writeErr(w, 400, "custom_skill_fields", err.Error())
	case errSkillRequires:
		writeErr(w, 400, "custom_skill_requires", err.Error())
	case errSkillName:
		writeErr(w, 409, "custom_skill_name", err.Error())
	case errSkillChanged:
		writeErr(w, 409, "custom_skill_changed", err.Error())
	case errSkillLimit:
		writeErr(w, 409, "custom_skill_limit", err.Error())
	default:
		writeErr(w, 500, "custom_skill_unavailable", errSkillStorage.Error())
	}
}
