package store

import "testing"

// TestChatTitle：改标题不挪位置；自动起的不盖你改的；拿着旧副本写回来不会把新标题盖掉。
func TestChatTitle(t *testing.T) {
	c, err := OpenChats(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.Put(Chat{ID: "a", Title: "第一条消息"})
	c.Put(Chat{ID: "b", Title: "另一个"})
	stale, _ := c.Get("a")

	if ok, err := c.SetTitle("a", "整理照片", "auto"); !ok || err != nil {
		t.Fatalf("自动起标题失败：%v %v", ok, err)
	}
	if c.List()[0].ID != "b" {
		t.Fatal("改标题不该挪到最前面")
	}
	stale.Messages = append(stale.Messages, Message{Role: "assistant", Text: "好"})
	c.Put(stale)
	if got, _ := c.Get("a"); got.Title != "整理照片" || got.TitleBy != "auto" || len(got.Messages) != 1 {
		t.Fatalf("旧副本写回来盖掉了标题：%+v", got)
	}

	c.SetTitle("a", "我的相册", "user")
	if ok, _ := c.SetTitle("a", "别的", "auto"); ok {
		t.Fatal("自动起的不该盖掉你改的")
	}
	if got, _ := c.Get("a"); got.Title != "我的相册" || got.TitleBy != "user" {
		t.Fatalf("标题不对：%+v", got)
	}
	if _, err := c.SetTitle("zz", "x", "user"); err != ErrNoChat {
		t.Fatalf("没有这个会话时应该报 ErrNoChat：%v", err)
	}
}
