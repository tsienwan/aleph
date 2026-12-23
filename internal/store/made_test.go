package store

import (
	"errors"
	"testing"
)

// 发下一条消息时写回来的旧副本，不能把刚取来的文件盖掉。
func TestSetMade(t *testing.T) {
	c, err := OpenChats(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ch := Chat{ID: "c_1", Agent: "hermes", Messages: []Message{{Role: "user", Text: "做", At: 5}, {Role: "assistant", At: 5, Made: []Made{{Path: "/a.pdf", Name: "a.pdf"}, {Path: "/b.pdf", Name: "b.pdf"}}}}}
	if err := c.Put(ch); err != nil {
		t.Fatal(err)
	}
	old, _ := c.Get("c_1")
	if err := c.SetMade("c_1", 5, []Made{{Path: "/a.pdf", Name: "a.pdf", File: &Attachment{ID: "f_1"}}}); err != nil {
		t.Fatal(err)
	}
	old.Messages = append(old.Messages, Message{Role: "user", Text: "再来", At: 6})
	if err := c.Put(old); err != nil {
		t.Fatal(err)
	}
	now, _ := c.Get("c_1")
	if m := now.Messages[1].Made; len(now.Messages) != 3 || m[0].File == nil || m[1].File != nil {
		t.Fatalf("取来的文件丢了：%+v", now.Messages)
	}
	if !c.Files()["f_1"] {
		t.Fatal("取来的文件应该算在用")
	}
	if err := c.SetMade("c_1", 9, []Made{{Path: "/a.pdf"}}); !errors.Is(err, ErrNoChat) {
		t.Fatalf("没有那条回答时应该报错：%v", err)
	}
}
