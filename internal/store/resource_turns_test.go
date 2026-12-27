package store

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestRememberResourceTurns(t *testing.T) {
	dir := t.TempDir()
	n, err := OpenNews(dir)
	if err != nil {
		t.Fatal(err)
	}
	rec := CardOrigin{Scope: NewID(), Turn: NewID()}
	n.s.ResourceTurns = make([]CardOrigin, maxResourceTurns)
	n.s.ResourceTurns[0] = CardOrigin{Scope: rec.Scope, Turn: "old"}
	for range 2 {
		if err := n.RememberResourceTurn(rec); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := OpenNews(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(reopened.ResourceTurns(rec.Scope), []string{rec.Turn}) ||
		len(reopened.ResourceTurns(NewID())) != 0 || len(reopened.s.ResourceTurns) != maxResourceTurns {
		t.Fatal("重启后须按原会话去重并限制历史轮次数")
	}
	reopened.path = filepath.Join(dir, "missing", "news.json")
	newer := CardOrigin{Scope: rec.Scope, Turn: NewID()}
	if reopened.RememberResourceTurn(newer) == nil || !slices.Contains(reopened.ResourceTurns(rec.Scope), newer.Turn) {
		t.Fatal("写入失败也不能在本次运行内回落到手动搜索")
	}
}
