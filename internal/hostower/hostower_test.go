package hostower

import (
	"strings"
	"testing"
)

// 主机的别名：和真名分开放，没有就是空的；它是别处来的文字，去掉看不见的字符、限长。
func TestAlias(t *testing.T) {
	hosts, err := ParseMetrics(strings.NewReader(`hostower_host_up{host="db-1"} 1
hostower_host_up{host="web-1"} 1
hostower_host_alias{host="web-1",alias="官网 \"主站\" \\ 1"} 1
hostower_host_cpu_percent{host="web-1"} 12.5
`))
	if err != nil || len(hosts) != 2 {
		t.Fatalf("主机：%+v %v", hosts, err)
	}
	if h := hosts[0]; h.Name != "db-1" || h.Alias != "" || h.Shown() != "db-1" {
		t.Errorf("没有别名的写真名：%+v", h)
	}
	if h := hosts[1]; h.Name != "web-1" || h.Alias != `官网 "主站" \ 1` || h.Shown() != h.Alias || !h.Up || h.CPU != 12.5 {
		t.Errorf("有别名的写别名，真名和状态照旧：%+v", h)
	}
	for in, want := range map[string]string{
		"":                             "",
		"  东京   一号  ":                  "东京 一号",
		"第一行\n第二行\t完":                  "第一行 第二行 完",
		"a\x00b\x1b[31mc\x7f":          "ab[31mc",
		"\u202egpj.exe\u200b":          "gpj.exe",
		"\u200b\u3164 \u2060":          "", // 只剩看不见的：当没有别名
		"<b>粗</b>":                     "<b>粗</b>",
		strings.Repeat("长", 40):        strings.Repeat("长", maxAlias),
		strings.Repeat("a", 31) + " b": strings.Repeat("a", 31),
	} {
		if got := cleanAlias(in); got != want {
			t.Errorf("cleanAlias(%q) = %q，应该是 %q", in, got, want)
		}
	}
	// 清掉以后什么都不剩：还是写真名，不会空着。
	hosts, _ = ParseMetrics(strings.NewReader("hostower_host_up{host=\"web-1\"} 1\nhostower_host_alias{host=\"web-1\",alias=\"\u200b\"} 1\n"))
	if len(hosts) != 1 || hosts[0].Shown() != "web-1" {
		t.Errorf("空的别名：%+v", hosts)
	}
}
