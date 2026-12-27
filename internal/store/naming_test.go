package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCorrectionMigrationAndRestart(t *testing.T) {
	dir := t.TempDir()
	legacy := []byte(`{"version":8,"plans":{"5":{"title":"旧计划"}},"corrections":{"key":{"title":"未确认"}}}`)
	if err := os.WriteFile(filepath.Join(dir, "news.json"), legacy, 0600); err != nil {
		t.Fatal(err)
	}
	open := func() *News {
		n, err := OpenNews(dir)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	n := open()
	if n.Plans()["5"].Title != "旧计划" || n.Correction("key").Title != "" {
		t.Fatal("迁移要保留计划，不能导入未经确认的作品名")
	}
	if changed, err := n.Correct("key", "", Correction{Title: "星港漫游", Author: "林某"}); err != nil || !changed {
		t.Fatal(err)
	}
	n = open()
	v := n.Correction("key")
	if v.Title != "星港漫游" || v.Author != "林某" || v.Revision == "" {
		t.Fatalf("重启后没有恢复：%+v", v)
	}
	if changed, err := n.Correct("key", NewID(), Correction{}); changed || err != nil {
		t.Fatal("不该撤销其他设备的新记忆")
	}
	if changed, err := n.Correct("key", v.Revision, Correction{}); !changed || err != nil || open().Correction("key").Title != "" {
		t.Fatal("撤销后不应继续记住")
	}
	n.path = dir
	if changed, err := n.Correct("key", "", Correction{Title: "未写入"}); changed || err == nil || n.Correction("key").Title != "" {
		t.Fatal("写盘失败时不能显示为已保存")
	}
}
