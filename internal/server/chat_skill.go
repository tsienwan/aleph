package server

import (
	"slices"
	"strings"

	"github.com/tsienwan/aleph/internal/store"
)

// 单聊只接收技能标识。图书检索和分工各有独立的授权流程，不能借聊天接口触发。
// 旧的创作请求仍用原平台字段，队列和重试只执行首次指定的技能，不重判需求。
func (c *chat) chatSkill(ref *store.SkillRef, platform string) (string, error) {
	if ref == nil {
		if platform != "" && validPlatform(platform) {
			return draftGuide(platform), nil
		}
		if platform != "" {
			return "", errSkillFields
		}
		return "", nil
	}
	if platform != "" || ref.ID == "" {
		return "", errSkillFields
	}
	if ref.Revision == "" {
		switch ref.ID {
		case "create-xiaohongshu", "create-douyin", "create-bilibili", "create-tiktok":
			return draftGuide(strings.TrimPrefix(ref.ID, "create-")), nil
		case "aleph-skill-creator":
			return creatorGuide(c.o.Store.Get().Hosts), nil
		default:
			return "", errSkillFields
		}
	}
	st := c.o.Store.Get()
	list, err := loadCustomSkills(st.CustomSkills)
	if err != nil {
		return "", err
	}
	for _, item := range list.Skills {
		if item.ID == ref.ID && item.Revision == ref.Revision &&
			(st.Hosts || !slices.Contains(item.Requires, "hostower")) {
			// 只分享所有者选用的说明，不拼入关联的凭据、服务地址或网页内容。
			return "（Aleph 的说明：本次使用已保存的文本技能。只使用现有权限，不要索取凭据。写入或对外操作前先向我确认。\n" +
				item.Instructions + "\n）", nil
		}
	}
	return "", errSkillChanged
}

// 这里只提供公开的服务类型供技能声明依赖。生成的技能还要由所有者检查、保存。
func creatorGuide(hosts bool) string {
	available := make([]string, 0, len(skillServices))
	for _, name := range skillServices {
		if hosts || name != "hostower" {
			available = append(available, name)
		}
	}
	return "（Aleph 的说明：请按我的需求制作可复用的文本技能。需求不清时先提问。仅编写说明，不调用工具、不执行任务，不包含密码、密钥或脚本。" +
		"只返回一个 aleph-skill 代码块，内容为 JSON。名称最多 48 字，简介 180 字，使用说明 8000 字。requires 只列必需的服务标识，无需服务时留空。可选服务为 " +
		strings.Join(available, ", ") + "。\n```aleph-skill\n{\"name\":\"技能名称\",\"description\":\"简介\",\"instructions\":\"使用说明\",\"requires\":[]}\n```\n）"
}
