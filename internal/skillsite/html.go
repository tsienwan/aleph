package skillsite

import (
	"html"
	"regexp"
	"strings"
)

var (
	tagName        = regexp.MustCompile(`(?i)^(/?)([a-z][a-z0-9:._-]*)`)
	tagAttr        = regexp.MustCompile(`^([^\s/="'<>]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'<>]+)))?`)
	hiddenCSS      = regexp.MustCompile(`(?i)(?:^|;)\s*(?:display\s*:\s*none|visibility\s*:\s*hidden)\b`)
	loginTitle     = regexp.MustCompile(`(?i)\b(?:sign|log)[ -]?in\b|登录|登入|登陆`)
	challengeTitle = regexp.MustCompile(`(?i)just a moment|attention required|security check|verify you are human|人机验证|安全验证|安全检查`)
)

// 属性单独解析，不能把引号内的 > 当成标签结尾。只识别显式隐藏，不推测外部样式或脚本执行后的可见性。
func readAttrs(src, name string, closing bool) (string, bool, error) {
	var hide bool
	for {
		src = strings.TrimLeft(src, " \t\r\n\f")
		if tail, ok := strings.CutPrefix(src, ">"); ok {
			return tail, hide, nil
		}
		if tail, ok := strings.CutPrefix(src, "/>"); ok && !closing {
			return tail, hide, nil
		}
		attr := tagAttr.FindStringSubmatch(src)
		if closing || attr == nil {
			return "", false, ErrContent
		}
		src = src[len(attr[0]):]
		k, v := strings.ToLower(attr[1]), html.UnescapeString(attr[2]+attr[3]+attr[4])
		switch {
		case k == "hidden", k == "aria-hidden" && strings.EqualFold(v, "true"), k == "style" && hiddenCSS.MatchString(v):
			hide = true
		case name == "input" && k == "type" && strings.EqualFold(v, "password"):
			return "", false, ErrLogin
		case k == "id" && (v == "challenge-form" || v == "cf-challenge-running"):
			return "", false, ErrChallenge
		case name == "script" && k == "src" && strings.Contains(v, "/cdn-cgi/challenge-platform/") && strings.Contains(v, "/orchestrate/"):
			return "", false, ErrChallenge
		}
	}
}

// 只取普通网页正文，不执行脚本、不追踪链接。不能确定隐藏块边界时放弃整页。
func htmlText(src string) (string, error) {
	var out, line strings.Builder
	flush := func() {
		if s := strings.Join(strings.Fields(line.String()), " "); s != "" {
			if out.Len() != 0 {
				out.WriteByte('\n')
			}
			out.WriteString(s)
		}
		line.Reset()
	}
	var skipped []string
	for src != "" {
		text, rest, found := strings.Cut(src, "<")
		if len(skipped) == 0 {
			line.WriteString(html.UnescapeString(text))
		}
		if !found {
			break
		}
		if strings.HasPrefix(rest, "!--") {
			_, src, found = strings.Cut(rest[3:], "-->")
			if !found {
				return "", ErrContent
			}
			continue
		}
		if len(rest) >= 8 && strings.EqualFold(rest[:8], "!doctype") {
			_, src, found = strings.Cut(rest, ">")
			if !found {
				return "", ErrContent
			}
			continue
		}
		tag := tagName.FindStringSubmatch(rest)
		if tag == nil {
			return "", ErrContent
		}
		name, closing := strings.ToLower(tag[2]), tag[1] != ""
		tail, hide, err := readAttrs(rest[len(tag[0]):], name, closing)
		if err != nil {
			return "", err
		}
		src = tail
		switch name {
		case "p", "div", "section", "article", "header", "main", "li", "br", "hr", "tr", "blockquote", "pre", "h1", "h2", "h3", "h4", "h5", "h6":
			flush()
		case "td", "th":
			line.WriteByte(' ')
		}
		n := len(skipped)
		if closing {
			if n > 0 && skipped[n-1] == name {
				skipped = skipped[:n-1]
			}
			continue
		}
		switch name {
		case "script", "style", "iframe", "textarea", "title", "xmp":
			// 原始文本中的标签形状不表示节点，尤其不能让脚本里的 </form> 提前结束隐藏块。
			body, tail, ok := rawElement(src, name)
			if !ok {
				return "", ErrContent
			}
			if name == "title" {
				title := strings.Join(strings.Fields(html.UnescapeString(body)), " ")
				if challengeTitle.MatchString(title) {
					return "", ErrChallenge
				}
				if loginTitle.MatchString(title) {
					return "", ErrLogin
				}
			}
			src = tail
			continue
		case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
			continue
		case "head", "form", "button", "select", "datalist", "template", "noscript", "object", "svg", "canvas", "audio", "video":
			hide = true
		}
		if hide || n > 0 && skipped[n-1] == name {
			if n >= 128 {
				return "", ErrContent
			}
			skipped = append(skipped, name)
		}
	}
	flush()
	if len(skipped) != 0 || out.Len() == 0 {
		return "", ErrContent
	}
	return out.String(), nil
}

func rawElement(src, name string) (string, string, bool) {
	for pos := 0; pos < len(src); {
		i := strings.Index(src[pos:], "</")
		if i < 0 {
			break
		}
		pos += i + 2
		if len(src)-pos >= len(name) && strings.EqualFold(src[pos:pos+len(name)], name) {
			if tail, ok := strings.CutPrefix(strings.TrimLeft(src[pos+len(name):], " \t\n\r\f"), ">"); ok {
				return src[:pos-2], tail, true
			}
		}
	}
	return "", "", false
}
