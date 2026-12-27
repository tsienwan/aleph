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

func TestCorrectionFolderStyle(t *testing.T) {
	dir := t.TempDir()
	legacy := []byte(`{"version":9,"corrections":{
		"key":{"title":"雾港来信","year":2021,"source":"tmdb","id":"movie:3","revision":"first","at":1},
		"bad":{"title":"群星渡口","folder_style":"year","revision":"second","at":2}
	}}`)
	if err := os.WriteFile(filepath.Join(dir, "news.json"), legacy, 0600); err != nil {
		t.Fatal(err)
	}
	open := func() *News {
		t.Helper()
		n, err := OpenNews(dir)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	n := open()
	prev := n.Correction("key")
	if prev.Title != "雾港来信" || prev.Year != 2021 || prev.FolderStyle != "" || prev.Revision != "first" {
		t.Fatalf("旧记录应继续自动选择目录：%+v", prev)
	}
	if bad := n.Correction("bad"); bad.Title != "群星渡口" || bad.FolderStyle != "" {
		t.Fatalf("无效的目录格式应回到自动：%+v", bad)
	}
	for _, style := range []string{"title", "year", ""} {
		change := prev
		change.FolderStyle = style
		if changed, err := n.Correct("key", prev.Revision, change); !changed || err != nil {
			t.Fatalf("写入目录格式 %q 失败：%v", style, err)
		}
		n = open()
		got := n.Correction("key")
		if got.FolderStyle != style || got.Year != 2021 || got.Title != "雾港来信" || got.Source != "tmdb" || got.ID != "movie:3" ||
			got.Revision == "" || got.Revision == prev.Revision {
			t.Fatalf("重启后应保留独立的目录格式和作品资料：%+v", got)
		}
		if changed, err := n.Correct("key", prev.Revision, prev); changed || err != nil {
			t.Fatal("只改目录格式也应挡住旧版本覆盖")
		}
		prev = got
	}
	for _, bad := range []Correction{
		{Title: "星港", FolderStyle: "other", Year: 2021},
		{Title: "星港", FolderStyle: "year"},
		{Title: "星港", FolderStyle: "year", Year: 1899},
		{Title: "星港", FolderStyle: "year", Year: 2100},
		{FolderStyle: "title"},
	} {
		if changed, err := n.Correct("key", prev.Revision, bad); changed || err == nil || n.Correction("key") != prev {
			t.Fatalf("不应写入无效格式：%+v", bad)
		}
	}
	if !ValidFolderStyle("year", 1900) || !ValidFolderStyle("year", 2099) || !ValidFolderStyle("title", 0) {
		t.Fatal("可用的年份范围或纯片名格式有误")
	}
}
