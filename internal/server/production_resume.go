package server

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 制作记录附在本来就会保存的对话里。没有另一份成稿、浏览器存档或后台执行队列。
// 删除第一步后不再列出项目，删除中间一步后不再复用依赖它的内容。
func (in productionTurn) step(id string, after int64) *store.ProductionStep {
	if in.Platforms == nil {
		return nil
	}
	// 同一项目在同一把锁里分配顺序。时钟回拨、精度不够时仍按提交先后恢复。
	st := &store.ProductionStep{Stage: in.Stage, Started: max(time.Now().UnixNano(), after+1), Platform: in.Platform}
	if len(in.Sources) == 0 {
		st.Root, st.Channels, st.Brief = id, strings.Join(in.Platforms, "\n"), in.Brief
	} else {
		st.Root, st.Parent = in.Sources[0], in.Sources[len(in.Sources)-1]
		if in.Stage == "adapt" {
			st.Notes = in.Notes
		}
	}
	return st
}

type productionBranch struct{ parent, stage, platform string }

type productionTree struct {
	latest map[productionBranch]store.Chat
	last   int64
}

// 调用方持有 c.mu。恢复和提交使用同一套分支选择。共用步骤影响全部平台，
// 只改一个平台时，另一个平台正常的制作、审核不必等它结束。
func (c *chat) productionTree(root, channel string) (productionTree, bool) {
	var tree productionTree
	if root == "" {
		return tree, true
	}
	tree.latest = map[productionBranch]store.Chat{}
	for _, ch := range c.o.Chats.List() {
		step := ch.ProductionStep
		if step == nil || step.Root != root {
			continue
		}
		tree.last = max(tree.last, step.Started)
		if channel != "" && channel != step.Platform && step.Stage != "concept" && step.Stage != "design" {
			continue
		}
		if c.busy[ch.ID] != "" || c.deleting[ch.ID] {
			return tree, false
		}
		k := productionBranch{step.Parent, step.Stage, step.Platform}
		if prev, exists := tree.latest[k]; !exists || prev.ProductionStep.Started < step.Started {
			tree.latest[k] = ch
		}
	}
	return tree, true
}

type productionHead struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Platforms []string `json:"platforms"`
	At        int64    `json:"at"`
}

func (c *chat) projects() []productionHead {
	heads := []productionHead{}
	if c.o.Chats == nil {
		return heads
	}
	rows := c.o.Chats.List()
	latest := map[string]int64{}
	for _, ch := range rows {
		if s := ch.ProductionStep; s != nil {
			latest[s.Root] = max(latest[s.Root], s.Started)
		}
	}
	for _, ch := range rows {
		if s := ch.ProductionStep; s != nil && ch.ID == s.Root && s.Stage == "concept" && ch.ProductionRequest != "" {
			heads = append(heads, productionHead{ch.ID, clip(strings.Join(strings.Fields(s.Brief), " "), 70), strings.Split(s.Channels, "\n"), latest[s.Root] / int64(time.Second)})
		}
	}
	slices.SortStableFunc(heads, func(i, j productionHead) int { return cmp.Compare(latest[j.ID], latest[i.ID]) })
	return heads
}

type resumedStep struct {
	Chat  string `json:"chat"`
	Agent string `json:"agent"`
	Text  string `json:"text"`
	Saved string `json:"saved,omitempty"`
}

// 只读恢复。重做选最后一次提交的分支，不能在失败时悄悄回退到旧版本。
// 无论页面怎样展示，提交下一步时仍要由 materialsMatch 逐项核实输入。
func (p production) resume(w http.ResponseWriter, r *http.Request) {
	c := p.c
	id := r.PathValue("id")
	c.mu.Lock()
	root, ok := c.o.Chats.Get(id)
	if !ok || c.deleting[id] || root.ProductionStep == nil || root.ProductionStep.Root != id || root.ProductionStep.Stage != "concept" || root.ProductionRequest == "" {
		c.mu.Unlock()
		writeErr(w, 404, "chat_not_found", "找不到这次制作的对话。")
		return
	}
	tree, idle := c.productionTree(id, "")
	if !idle {
		c.mu.Unlock()
		writeErr(w, 409, "chat_running", "还有步骤在执行，稍后再打开。")
		return
	}
	saved := map[string]string{}
	if c.o.Drafts != nil {
		for _, d := range c.o.Drafts.List() {
			if d.Group != "" && saved[d.Chat] == "" {
				saved[d.Chat] = d.ID
			}
		}
	}
	st := root.ProductionStep
	platforms := strings.Split(st.Channels, "\n")
	agents := make([]string, 2)
	teams := map[string][]string{}
	notes := map[string]string{}
	replaces := map[string]string{}
	read := func(i int, parent, key string) (resumedStep, bool) {
		ref, ok := tree.latest[productionBranch{parent, editionStages[i], key}]
		if !ok {
			return resumedStep{}, false
		}
		// 失败、已改动的步骤不能继续当作材料。重试时仍须指明准备替换哪一次提交。
		if i > 0 {
			replaces[key] = ref.ID
		}
		ch, ok := c.o.Chats.Get(ref.ID)
		if !ok || ch.ProductionRequest == "" || ch.ProductionTarget == "" {
			return resumedStep{}, false
		}
		if i == 2 {
			notes[key] = ref.ProductionStep.Notes
		}
		agent := digestFields(p.salt, ch.ProductionTarget)
		if i < 2 {
			agents[i] = agent
		} else {
			if teams[key] == nil {
				teams[key] = make([]string, len(editionStages)-2)
			}
			teams[key][i-2] = agent
		}
		// 最后一步可能已交给原助手发布。只取当初的第一份成稿，绝不纳入发布回复。
		if len(ch.Messages) < 2 || i < 4 && (len(ch.Messages) != 2 || len(ch.Queue) > 0) {
			return resumedStep{}, false
		}
		u, m := ch.Messages[0], ch.Messages[1]
		if u.Role != "user" || m.Role != "assistant" || m.Proactive || m.State != "completed" || m.Error != "" || strings.TrimSpace(m.Text) == "" {
			return resumedStep{}, false
		}
		delete(replaces, key)
		return resumedStep{ch.ID, agent, strings.TrimSpace(m.Text), saved[ch.ID]}, true
	}
	common := []resumedStep{}
	versions := map[string][]resumedStep{}
	parent := ""
	for i := range 2 {
		step, ok := read(i, parent, platforms[0])
		if !ok {
			break
		}
		common = append(common, step)
		parent = step.Chat
	}
	if len(common) == 2 {
		for _, key := range platforms {
			prev := parent
			for i := 2; i < len(editionStages); i++ {
				result, ok := read(i, prev, key)
				if !ok {
					break
				}
				versions[key] = append(versions[key], result)
				prev = result.Chat
			}
		}
	}
	c.mu.Unlock()
	var images []store.Attachment
	if len(root.Messages) > 0 {
		images = root.Messages[0].Files
	}
	writeJSON(w, 200, map[string]any{"brief": st.Brief, "platforms": platforms, "images": images, "assigned": agents, "teams": teams, "replaces": replaces, "notes": notes, "shared": common, "versions": versions})
}
