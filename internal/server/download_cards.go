package server

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// Card 是会话里始终不变的编号。操作只认当前的 requestView.ID，绝不把卡片编号当作授权。
type downloadCard struct {
	requestView
	Card       string `json:"card"`
	Turn       string `json:"turn"`
	DoneBytes  int64  `json:"done_bytes,omitempty"`
	TotalBytes int64  `json:"total_bytes,omitempty"`
	Speed      int64  `json:"speed,omitempty"`
	Error      string `json:"error,omitempty"`

	task, created int64
}

// 拒绝和过期只留一条只读的结果，不再持有候选、目录列表、审批凭据或密钥。
// 这些和待确认项同样只在内存里；交给网盘的卡片则跟随投递回执持久化。
type endedCard struct {
	card                     store.DownloadCard
	connection, grant, state string
}

func (s *agentRes) endCardLocked(p approval, state string) {
	if p.card == nil {
		return
	}
	const keep = 200
	if len(s.endedCards) >= keep {
		s.endedCards = slices.Delete(s.endedCards, 0, len(s.endedCards)-keep+1)
	}
	s.endedCards = append(s.endedCards, endedCard{*p.card, p.connection, p.GrantID, state})
}

// cardSnapshot 先按原始会话、连接和授权版本筛选，同名助手、同编号网盘任务都不参与匹配。
func (s *agentRes) cardSnapshot(scope string, conf store.Lumibox) ([]downloadCard, bool) {
	s.rs.mu.Lock()
	defer s.rs.mu.Unlock()
	s.purgeLocked(time.Now())
	grants := make(map[string]store.ResourceGrant)
	for _, g := range s.st.AgentRes().Active() {
		if (g.Mode == "confirm" || g.Mode == "auto") && g.Hash != "" && g.Revision != "" {
			grants[g.ID] = g
		}
	}
	out := []downloadCard{}
	seen := map[string]bool{}
	add := func(c *store.DownloadCard, grant, state string) *downloadCard {
		if c == nil || c.Scope != scope || c.Turn == "" || c.ID == "" || seen[c.ID] {
			return nil
		}
		g, ok := grants[grant]
		if !ok || g.Revision != c.Revision {
			return nil
		}
		seen[c.ID] = true
		out = append(out, downloadCard{Card: c.ID, Turn: c.Turn, requestView: requestView{
			State: state, GrantID: grant, Name: g.Name, Title: c.Title, Source: c.Source,
			Size: c.Size, Folder: c.Folder, Filename: c.Filename, at: c.At,
		}})
		return &out[len(out)-1]
	}
	for _, p := range s.approvals {
		if p.connection == conf.Connection {
			if row := add(p.card, p.GrantID, p.State); row != nil {
				row.requestView = p.view()
				row.at = p.card.At
			}
		}
	}
	for _, e := range s.endedCards {
		if e.connection == conf.Connection {
			add(&e.card, e.grant, e.state)
		}
	}
	needTasks := false
	if a := s.rs.a; a.news != nil {
		for _, receipt := range a.news.CardReceipts(conf.Connection, scope) {
			row := add(&receipt.DownloadCard, receipt.Grant, "submitted")
			if row == nil {
				continue
			}
			if receipt.Key != "" {
				if _, busy := a.delivering.Load(receipt.Key); busy {
					row.State = "submitting"
				} else {
					row.State, row.ID = "uncertain", deliveryID(receipt.Key)
				}
			} else if receipt.Task > 0 && receipt.Created > 0 {
				row.task, row.created = receipt.Task, receipt.Created
				needTasks = true
			}
		}
	}
	slices.SortFunc(out, func(a, b downloadCard) int {
		return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.Card, b.Card))
	})
	return out, needTasks
}

func (s *agentRes) downloadCards(ctx context.Context, scope string) []downloadCard {
	conf := s.st.Lumibox()
	if scope == "" || conf.URL == "" || conf.Connection == "" {
		return []downloadCard{}
	}
	cl := lumibox.New(conf.URL, conf.Token)
	rows, query := s.cardSnapshot(scope, conf)
	if query {
		// 一个会话里所有正在跟踪的任务共用一次查询。慢请求不能挡住改目录或拒绝。
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		tasks, err := cl.Tasks(ctx)
		known := map[int64]lumibox.Task{}
		if err == nil {
			for _, task := range tasks {
				if task.Kind == "offline" {
					known[task.ID] = task
				}
			}
		}
		// 查任务时原请求可能已处理或已撤权。重新核对卡片和任务归属，不能把重用编号的进度串进来。
		before := rows
		rows, _ = s.cardSnapshot(scope, conf)
		if err == nil {
			// 网盘已从列表清除的任务不再显示进度卡，保留防重复投递的回执。
			// 查询途中刚提交的任务要等下一轮，不能当成已被清理。
			rows = slices.DeleteFunc(rows, func(row downloadCard) bool {
				_, exists := known[row.task]
				return row.task > 0 && !exists && slices.ContainsFunc(before, func(old downloadCard) bool {
					return old.Card == row.Card && old.task == row.task
				})
			})
		}
		indexKey := s.st.Get().Indexer.Key
		for i := range rows {
			row := &rows[i]
			if row.task == 0 {
				continue
			}
			t, ok := known[row.task]
			if !ok || t.CreatedAt != row.created || taskStates[t.State] == "" {
				row.State = "unavailable"
				continue
			}
			row.State, row.DoneBytes, row.TotalBytes = t.State, t.DoneBytes, t.TotalBytes
			if t.State == "running" {
				row.Speed = t.Speed
			}
			if t.State == "failed" {
				row.Error = resourceText(t.Error, 200, conf.Token, indexKey)
			}
		}
	}
	if !s.rs.a.currentConnection(cl, conf.Connection) {
		return []downloadCard{}
	}
	return rows
}
