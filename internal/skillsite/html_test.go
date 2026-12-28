package skillsite

import (
	"strings"
	"testing"
)

func TestHTMLText(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"正文", `<!doctype html><HTML><head><title>窗口标题</title><meta name="x"></head><body>
			<h1>第一章 &amp; 第二章</h1><p>读 <b>书</b>。<br>待办&nbsp;事项</p>
			<div><a href="/login" data-tip='a>b'>内容</a><!-- 注释 --><img alt="省略">。</div></body></HTML>`,
			"第一章 & 第二章\n读 书。\n待办 事项\n内容。"},
		{"只解码一次", `<p>&lt;书&gt; &#20070; &amp;lt;</p>`, "<书> 书 &lt;"},
		{"跳过原始文本", `<p>公开<script>if (1<2) a = "</p>";</SCRIPT>
			<style>* {font: 1em}</style><iframe src="/frame">未加载</iframe><textarea>内部</textarea>文字</p>`, "公开 文字"},
		{"跳过表单", `<form action=/send>隐私<script>let end = "</form>"</script>仍在表单内</form>
			<select><option>选项</option></select><button>提交</button><p>正文</p>`, "正文"},
		{"显式隐藏", `<div hidden><div>未显示</div>同样不可见</div>
			<span aria-hidden="TRUE">跳过</span><div style="color:black; display: none !important">未显示</div>
			<div style='VISIBILITY:hidden'>跳过</div><span aria-hidden=false>可见</span>`, "可见"},
		{"模板和图形", `<template>模板</template><svg><path d="a"/><text>文字</text></svg><noscript>提示</noscript>正文`, "正文"},
		{"普通页面脚本", `<script src="/cdn-cgi/challenge-platform/scripts/jsd/main.js"></script><article>正文</article>`, "正文"},
		{"表格", `<table><tr><th>标题</th><th>次序</th></tr><tr><td>条目</td><td>1</td></tr></table>`, "标题 次序\n条目 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := htmlText(tc.src)
			if err != nil || got != tc.want {
				t.Fatalf("得到 %q 和 %v，期望 %q", got, err, tc.want)
			}
		})
	}
}

func TestHTMLTextReject(t *testing.T) {
	for _, tc := range []struct {
		src string
		err error
	}{
		{`<title>Sign in</title><body>欢迎回来</body>`, ErrLogin},
		{`<title>登录</title>`, ErrLogin},
		{`<p>开头</p><form><input type='PASSword' /></form>`, ErrLogin},
		{`<title>Just a moment...</title>请稍候`, ErrChallenge},
		{`<form id=challenge-form>等待中</form>`, ErrChallenge},
		{`<script src="/cdn-cgi/challenge-platform/h/g/orchestrate/"></script>`, ErrChallenge},
		{`<html><!-- 无正文 --><script>内容</script></html>`, ErrContent},
		{`<p>前文</p><!-- 后文`, ErrContent},
		{`<p>前文</p><div hidden><div>不可见</div>`, ErrContent},
		{`<p>前文</p><style>后文`, ErrContent},
		{`<p>前文</p><a href="未闭合>后文</a>`, ErrContent},
		{strings.Repeat("<div hidden>", 129) + strings.Repeat("</div>", 129) + "后文", ErrContent},
		{`<p>前文</p><script>` + strings.Repeat("</scripted>", 1000), ErrContent},
	} {
		if got, err := htmlText(tc.src); err != tc.err || got != "" {
			t.Errorf("内容 %.60q 的结果 %.30q 和错误 %v，期望拒绝并返回 %v", tc.src, got, err, tc.err)
		}
	}
}
