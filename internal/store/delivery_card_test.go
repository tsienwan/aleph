package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewsLegacyDeliveriesHaveNoCard(t *testing.T) {
	dir := t.TempDir()
	const prior = `{"version":7,"origins":{"42":"instance"},"agent":{"42":1},
		"owners":{"42":{"grant":"first","created":2,"card":{"scope":"sample","turn":"untrusted"}}},
		"deliveries":{"pending":{"connection":"instance","owner":{"grant":"second","card":{"scope":"sample","turn":"untrusted"}}}}}`
	if err := os.WriteFile(filepath.Join(dir, "news.json"), []byte(prior), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := OpenNews(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(n.CardReceipts("instance", "sample")) != 0 || !n.FromGrant("instance", 42, 2, "first") ||
		n.Deliveries()["pending"].Owner.Grant != "second" {
		t.Fatal("旧任务和待核对记录应保留原授权，但不能补发会话卡片")
	}
}
