package server

import (
	"context"
	"net/http"
	"slices"

	"github.com/tsienwan/aleph/internal/skillsite"
)

// 只有本人在技能详情选中的站内路径可读。地址、请求头和凭据都不从技能正文或助手回复中解析。
type skillPageRequest struct {
	skill, revision, credential, credentialRevision, path string
}

func (s customSkillSettings) pageCredential(in skillPageRequest) (storedCredential, error) {
	st := s.st.Get()
	skills, err := loadCustomSkills(st.CustomSkills)
	if err != nil {
		return storedCredential{}, err
	}
	i := slices.IndexFunc(skills.Skills, func(x customSkill) bool { return x.ID == in.skill })
	if i < 0 || in.revision == "" || skills.Skills[i].Revision != in.revision ||
		!st.Hosts && slices.Contains(skills.Skills[i].Requires, "hostower") ||
		!slices.Contains(skills.Skills[i].Requires, in.credential) {
		return storedCredential{}, errSkillChanged
	}
	file, err := loadCredentials[storedCredential](st.CustomCredentials)
	if err != nil {
		return storedCredential{}, err
	}
	for _, c := range file.Credentials {
		if c.ID != in.credential || c.Kind != "cookie" || in.credentialRevision == "" || c.Revision != in.credentialRevision {
			continue
		}
		if !credentialID.MatchString(c.ID) || c.validate() != nil {
			return storedCredential{}, errCredentialChanged
		}
		return c, nil
	}
	return storedCredential{}, errCredentialChanged
}

func (s customSkillSettings) readPage(w http.ResponseWriter, r *http.Request) {
	s.previewPage(w, r, skillsite.Read)
}

func (s customSkillSettings) previewPage(w http.ResponseWriter, r *http.Request, read func(context.Context, string, string, string) (string, error)) {
	w.Header().Set("Cache-Control", "no-store")
	in := skillPageRequest{skill: r.PathValue("id")}
	fields := map[string]any{
		"revision": &in.revision, "credential": &in.credential, "credential_revision": &in.credentialRevision, "path": &in.path,
	}
	if readSettingFields(w, r, fields) != nil || len(fields) != 0 {
		writeErr(w, 400, "bad_request", "请检查网页读取参数。")
		return
	}
	c, err := s.pageCredential(in)
	var text string
	if err == nil {
		text, err = read(r.Context(), c.Origin, in.path, c.Secret)
		// 读取期间可能已轮换凭据、解除关联或关闭主机功能。此时丢弃正文。
		if _, changed := s.pageCredential(in); changed != nil {
			err = changed
		}
	}
	switch err {
	case nil:
		writeJSON(w, 200, map[string]string{"text": text})
	case errSkillChanged:
		writeErr(w, 409, "custom_skill_changed", err.Error())
	case errCredentialChanged:
		writeErr(w, 409, "credential_changed", err.Error())
	case errSkillStorage:
		writeErr(w, 500, "custom_skill_unavailable", err.Error())
	case errCredentialStorage:
		writeErr(w, 500, "save_failed", err.Error())
	case skillsite.ErrTarget:
		writeErr(w, 400, "skill_site_target", "只能读取已绑定的 HTTPS 公网站点。请检查站内路径。")
	case skillsite.ErrLogin:
		writeErr(w, 422, "skill_site_login", "网站拒绝访问。请检查权限，登录原网站后更新 Cookie。")
	case skillsite.ErrChallenge:
		writeErr(w, 422, "skill_site_challenge", "网站要求浏览器验证。请在原网站完成验证，服务器仍可能无法访问。")
	case skillsite.ErrContent:
		writeErr(w, 422, "skill_site_content", "无法安全提取正文。请换用较小的静态网页或纯文本页面。")
	default:
		writeErr(w, 422, "skill_site_unavailable", "网页读取失败。请检查地址和连接，跳转链接请改填最终路径。")
	}
}
