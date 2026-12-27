package store

import "slices"

// 只记最近的会话摘要和轮次，供页面区分「已失效」和「旧消息没有回执」。
// 不保存标题、链接、密钥、候选或审批编号。这些标记不能用来创建待确认请求。
const maxResourceTurns = 2000

func (n *News) RememberResourceTurn(origin CardOrigin) error {
	if n == nil || origin.Scope == "" || origin.Turn == "" {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	before := n.s.ResourceTurns
	if slices.Contains(before, origin) {
		return nil
	}
	n.s.ResourceTurns = append(before[max(0, len(before)-maxResourceTurns+1):], origin)
	// 写入失败也先在本次运行中记住，不能因保存失败把这一轮误判成没有回执的旧消息。
	return n.save()
}

func (n *News) ResourceTurns(scope string) []string {
	if n == nil || scope == "" {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	var turns []string
	for _, origin := range n.s.ResourceTurns {
		if origin.Scope == scope {
			turns = append(turns, origin.Turn)
		}
	}
	return turns
}
