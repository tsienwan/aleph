package publisher

import (
	"strings"
	"testing"
)

func TestAccountPage(t *testing.T) {
	if AccountPage("douyin") != Origin("douyin")+"/creator-micro/home" ||
		Sites["douyin"] != Origin("douyin")+"/creator-micro/content/upload" ||
		AccountPage("xiaohongshu") != Sites["xiaohongshu"] || AccountPage("other") != "" {
		t.Fatal("平台账号入口和实际投稿入口不应混用")
	}
}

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
		{"dial", id, "00001"}, {"dial", id, "+1"}, {"dial", id, "3e2"},
	} {
		if f.Valid() {
			t.Fatal("不应允许任意文本、字段或无效标记")
		}
	}
	for _, change := range []func(*Command){
		func(c *Command) { c.Fill = nil },
		func(c *Command) { c.Action = "view" },
		func(c *Command) { c.Action = "submit" },
		func(c *Command) { c.Platform = "other" },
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

func TestLoginDialCommands(t *testing.T) {
	id := strings.Repeat("c", 32)
	for _, platform := range []string{"xiaohongshu", "douyin"} {
		tap := Command{Action: "touch", Platform: platform, Touch: &Touch{Dial: id}}
		search := Command{Action: "fill", Platform: platform, Fill: &LoginFill{Kind: "dial", ID: id, Digits: "1684"}}
		if !tap.Valid() || !search.Valid() {
			t.Fatal("应允许在已适配的登录页选择和筛选区号")
		}
		tap.Touch.Dial = "invalid"
		search.Touch = &Touch{Dial: id}
		if tap.Valid() || search.Valid() {
			t.Fatal("区号筛选不能夹带点击或使用无效标记")
		}
	}
}
