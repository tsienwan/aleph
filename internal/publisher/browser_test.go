package publisher

import (
	"strings"
	"testing"
)

func TestLoginFillScope(t *testing.T) {
	id := strings.Repeat("a", 32)
	phone := LoginFill{Kind: "phone", ID: id, Digits: "01234567890"}
	sms := LoginFill{Kind: "sms", ID: id, Digits: "000123"}
	cmd := Command{Action: "fill", Platform: "xiaohongshu", Fill: &phone}
	if !cmd.Valid() || !sms.Valid() {
		t.Fatal("应能填入本人输入的数字")
	}
	for _, f := range []LoginFill{
		{"password", id, "1234"}, {"sms", id, "123456789"}, {"sms", id, "12\n3"},
		{"phone", id, ""}, {"sms", id, "１２３４"}, {"phone", id, "+1234"},
		{"phone", id, strings.Repeat("0", 16)}, {"phone", "bad", "1234"},
	} {
		if f.Valid() {
			t.Fatal("不应允许任意文本、字段或无效标记")
		}
	}
	for _, change := range []func(*Command){
		func(c *Command) { c.Fill = nil },
		func(c *Command) { c.Action = "view" },
		func(c *Command) { c.Action = "submit" },
		func(c *Command) { c.Platform = "douyin" },
		func(c *Command) { c.Touch = &Touch{} },
		func(c *Command) { c.Job = "send_" + strings.Repeat("a", 16) },
		func(c *Command) { c.Post = &Post{} },
	} {
		c := cmd
		change(&c)
		if c.Valid() {
			t.Fatal("登录填入操作不能和其他命令或平台混用")
		}
	}
}
