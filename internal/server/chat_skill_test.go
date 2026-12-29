package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

// 技能附加的要求只在当前轮生效，重试和排队期间都不能替换所有者选中的版本。
func TestChatSkillDispatch(t *testing.T) {
	h := newHarness(t)
	f := newCue(t, h)
	cmd := func(id, chat, text string, skill *store.SkillRef, status int) string {
		t.Helper()
		data, err := json.Marshal(map[string]any{"id": id, "chat": chat, "text": text, "skill": skill})
		if err != nil {
			t.Fatal(err)
		}
		rec := h.do("POST", "/api/v1/chats/send", string(data))
		var out struct{ Chat string }
		if rec.Code != status || json.Unmarshal(rec.Body.Bytes(), &out) != nil || status == 200 && out.Chat == "" {
			t.Fatalf("技能调用返回 %d %s", rec.Code, rec.Body)
		}
		return out.Chat
	}
	for _, id := range []string{"", "ebook-library", "aleph-production", "aleph-resources", "create-unknown", "create-post:周刊"} {
		cmd("m_aaaaaaaa", "", "不要代为发布", &store.SkillRef{ID: id}, 400)
	}
	if h.do("POST", "/api/v1/chats/send", `{"text":"测试","draft":"xiaohongshu","skill":{"id":"create-tiktok"}}`).Code != 400 {
		t.Fatal("不能同时选两个技能")
	}
	a := cmd("m_aaaaaaaa", "", "帮我写一篇城市漫步的小红书图文", &store.SkillRef{ID: "create-xiaohongshu"}, 200)
	f.cue(t, 1, "message.delta", "delta", "第一步")
	first := f.got()[0]
	if !strings.Contains(first, "平台: 小红书") || !strings.Contains(first, "不要发布") {
		t.Fatalf("缺少创作约束：%s", first)
	}
	item := skillCall(h, "POST", "", skillBody("对照版本", "books"), 200, "")[0]
	ref := &store.SkillRef{ID: item.ID, Revision: item.Revision}
	cmd("m_bbbbbbbb", a, "使用「对照版本」技能", ref, 200)
	cmd("m_bbbbbbbb", a, "使用「对照版本」技能", ref, 200)
	v := h.view(a)
	if len(v.Chat.Queue) != 1 || v.Chat.Queue[0].Skill == nil || *v.Chat.Queue[0].Skill != *ref || v.Chat.Messages[0].Skill == nil ||
		v.Chat.Messages[0].Skill.ID != "create-xiaohongshu" || strings.Contains(v.Chat.Messages[0].Text, "draft") {
		t.Fatal("消息或队列丢了技能标识、重复投递或泄露了指令")
	}
	f.cue(t, 1, "run.completed", "output", "好的")
	f.cue(t, 2, "message.delta", "delta", "在核对")
	second := f.got()[1]
	if !strings.Contains(second, item.Instructions) || strings.Contains(second, "books") || strings.Contains(second, item.Revision) || strings.Contains(second, "draft") {
		t.Fatalf("技能应只带入已确认的说明：%q", second)
	}
	cmd("m_cccccccc", a, "再来一次", ref, 200)
	updated := skillBody("对照版本", "books")
	updated["revision"] = ref.Revision
	updated["instructions"] = "已经换成新的内容。"
	skillCall(h, "PUT", ref.ID, updated, 200, "")
	cmd("m_dddddddd", a, "显式重试", ref, 409)
	f.cue(t, 2, "run.completed", "output", "完成核对")
	waitIdle(t, h, a)
	v = h.view(a)
	last := v.Chat.Messages[len(v.Chat.Messages)-1]
	if len(f.got()) != 2 || last.State != "failed" || !strings.Contains(last.Error, errSkillChanged.Error()) || len(v.Chat.Queue) != 0 {
		t.Fatalf("旧版技能不应出队后变成普通消息或改用新版：%s %+v", v.line(), last)
	}
	b := cmd("m_eeeeeeee", "", "帮我制作一个读书技能", &store.SkillRef{ID: "aleph-skill-creator"}, 200)
	f.cue(t, 3, "run.completed", "output", "技能已生成")
	waitIdle(t, h, b)
	if !strings.Contains(f.got()[2], "aleph-skill") || !strings.Contains(f.got()[2], "不调用工具") || strings.Contains(creatorGuide(false), "hostower") {
		t.Fatal("制作技能的指令或隐藏服务不正确")
	}
}
