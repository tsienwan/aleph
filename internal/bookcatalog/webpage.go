package bookcatalog

import (
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/bookfile"
)

// 只解析静态文档的有限子集。登录须有明确的登录表单，搜索只接受 GET。
type webFields struct {
	action, query, user, pass string
	fields                    url.Values
	valid                     bool
}
type webRecord struct {
	href, title, author, language, format, size, year string
	direct                                            bool
}
type webPage struct {
	base          *url.URL
	login, search *webFields
	signIn, next  string
	signedIn      bool
	hasLogin      bool
	books         []webRecord
}

var (
	webTag       = regexp.MustCompile(`(?i)^<(/?)([a-z][a-z0-9:_-]*)(?:\s|/?>)`)
	webAttr      = regexp.MustCompile(`^([^\s/="'<>]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'<>]+)))?`)
	webFormat    = regexp.MustCompile(`(?i)\b(azw3|epub|mobi|pdf|txt|cbz|cbr|zip|fb2|djvu)\b`)
	loginLabel   = regexp.MustCompile(`(?i)(?:^|[\s/_-])(?:log[-_ ]?in|sign[-_ ]?in|登录|登入)(?:$|[\s/_.?-])`)
	loginLink    = regexp.MustCompile(`(?i)^(?:log[-_ ]?in|sign[-_ ]?in|登录|登入)(?:\.php|\.html?)?$`)
	logoutLabel  = regexp.MustCompile(`(?i)^(?:log[-_ ]?out|sign[-_ ]?out|退出登录|退出登錄|登出)(?:\.php|\.html?)?$`)
	logoutClass  = regexp.MustCompile(`(?i)(?:^|[\s_-])(?:log[-_]?out|sign[-_]?out)(?:$|[\s_-])`)
	webRawEnd    = regexp.MustCompile(`(?i)</(script|style|noscript|textarea|iframe|title)\s*>`)
	webFieldName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,63}$`)
	webDownload  = regexp.MustCompile(`(?i)^(?:download|下载|下載)(?:$|[\s（(])`)
	webChallenge = regexp.MustCompile(`(?i)(?:<title[^>]*>\s*(?:just a moment|attention required|security check|verify you are human|安全验证|人机验证)|id=["']challenge-form["'])`)
)

// 脚本和样式里的比较符、字符串等不是 HTML 属性。只认对应的结束标签。
func skipWebRaw(s, name string) string {
	for {
		m := webRawEnd.FindStringSubmatchIndex(s)
		if m == nil {
			return ""
		}
		if strings.EqualFold(s[m[2]:m[3]], name) {
			return s[m[1]:]
		}
		s = s[m[1]:]
	}
}

// 对无法识别的标签只丢弃本标签。保留引号内的 >，避免将属性中的文字当成后续表单。
func afterWebTag(s string) string {
	var quote rune
	for i, ch := range s {
		switch {
		case quote != 0:
			if ch == quote {
				quote = 0
			}
		case ch == '"' || ch == '\'':
			quote = ch
		case ch == '>':
			return s[i+1:]
		}
	}
	return ""
}

// 不把属性引号内的标签当成页面结构。标签、字段和结果均有限额。
func nextWebTag(s string) (string, map[string]string, string) {
	match := webTag.FindStringSubmatch(s)
	if match == nil {
		return "", nil, s[1:]
	}
	name := match[1] + strings.ToLower(match[2])
	s = s[1+len(name):]
	attr := map[string]string{}
	for i := 0; i < 96; i++ {
		s = strings.TrimLeft(s, " \t\r\n\f")
		if strings.HasPrefix(s, ">") {
			return name, attr, s[1:]
		}
		if strings.HasPrefix(s, "/>") {
			return name, attr, s[2:]
		}
		m := webAttr.FindStringSubmatch(s)
		if m == nil || len(m[0]) > 32768 {
			return name, nil, afterWebTag(s)
		}
		key := strings.ToLower(m[1])
		value := html.UnescapeString(m[2] + m[3] + m[4])
		if old, exists := attr[key]; exists && old != value {
			return name, nil, afterWebTag(s)
		}
		attr[key] = value
		s = s[len(m[0]):]
	}
	return name, nil, afterWebTag(s)
}

func (f *webFields) input(a map[string]string, method string) {
	name := a["name"]
	typ := strings.ToLower(a["type"])
	if _, ok := a["disabled"]; ok {
		return
	}
	if !webFieldName.MatchString(name) {
		if typ == "password" {
			f.valid = false
		}
		return
	}
	switch typ {
	case "password":
		if f.pass != "" || a["autocomplete"] == "new-password" {
			f.valid = false
		}
		f.pass = name
	case "search", "text", "email", "":
		switch strings.ToLower(name) {
		case "q", "query", "search", "searchterm", "keyword", "s", "searchtext":
			if f.query != "" {
				f.valid = false
			}
			f.query = name
		case "email", "login", "username", "user", "mail", "account":
			if f.user != "" {
				f.valid = false
			}
			f.user = name
		default:
			if typ == "search" {
				if f.query != "" {
					f.valid = false
				}
				f.query = name
			}
		}
	case "hidden":
		if method == "" || method == "get" {
			// 仅保留搜索选项，不把密码、验证令牌、跳转地址拼到查询里。
			switch strings.ToLower(name) {
			case "lang", "locale", "language", "scope", "sort", "order", "filter", "type", "category", "format", "field", "mode", "view", "page", "limit", "search_type":
				value := a["value"]
				if len(value) > 128 || len(f.fields[name]) >= 8 || strings.ContainsAny(value, ":/\\?&#") {
					f.valid = false
				} else {
					f.fields.Add(name, value)
				}
			}
			return
		}
		switch strings.ToLower(name) {
		case "csrf", "csrf_token", "csrfmiddlewaretoken", "_token", "authenticity_token", "_csrf", "__requestverificationtoken":
			if len(a["value"]) <= 2048 {
				f.fields.Set(name, a["value"])
			}
		}
	}
}

// 同一搜索框可能分别在桌面和手机导航里出现。只合并同源且解析后完全相同的入口。
func (f *webFields) sameSearch(other *webFields, base *url.URL) bool {
	if f.query != other.query || f.fields.Encode() != other.fields.Encode() {
		return false
	}
	c := catalog{root: base}
	a, err := c.resolve(base, f.action)
	b, otherErr := c.resolve(base, other.action)
	return err == nil && otherErr == nil && a.String() == b.String()
}

// 搜索结果可能把命中的字放在 mark 或多层 span 里。在完整的字段结束时再合并空白。
type webSlot struct {
	tag, name string
	depth     int
	text      strings.Builder
}

func (s *webSlot) close(card *webRecord) {
	s.depth--
	if s.depth != 0 {
		return
	}
	v := clean(strings.Join(strings.Fields(s.text.String()), " "))
	if s.name == "title" && card.title == "" {
		card.title = v
	} else if s.name == "author" && card.author == "" {
		card.author = v
	}
	s.text.Reset()
}

func parseWebPage(body string, u *url.URL) (*webPage, error) {
	if webChallenge.MatchString(body) {
		return nil, ErrWebChallenge
	}
	p := &webPage{base: u}
	var form *webFields
	var method string
	var loginForm, logoutForm, logoutButton, button bool
	var anchor map[string]string
	var text, skip string
	var skipDepth int
	var card *webRecord
	var slot webSlot
	var buttonText strings.Builder
	var tooManyLogins, tooManySearches, tooManySignIns bool
	for count := 0; body != ""; count++ {
		if count > 30000 {
			return nil, ErrContent
		}
		i := strings.IndexByte(body, '<')
		if i < 0 {
			break
		}
		if i > 0 && skip == "" && (button || anchor != nil || slot.depth > 0) {
			part := html.UnescapeString(body[:i])
			if button && buttonText.Len() <= 256 {
				buttonText.WriteString(part)
			}
			if anchor != nil && len(text)+len(part) < 4096 {
				text += part
			}
			if slot.depth > 0 && slot.text.Len() <= 4096 {
				slot.text.WriteString(part)
			}
		}
		body = body[i:]
		if strings.HasPrefix(body, "<!--") {
			_, body, _ = strings.Cut(body, "-->")
			continue
		}
		tag, a, rest := nextWebTag(body)
		// 自闭合图标没有后续结束标签，不能把后面的表单也当成图标内容跳过。
		if tag == "svg" && a != nil && strings.HasSuffix(body[:len(body)-len(rest)], "/>") {
			body = rest
			continue
		}
		body = rest
		switch tag {
		case "script", "style", "noscript", "textarea", "iframe", "title":
			body = skipWebRaw(body, tag)
			continue
		}
		if skip != "" {
			if tag == skip {
				skipDepth++
			}
			if tag == "/"+skip {
				skipDepth--
				if skipDepth == 0 {
					skip = ""
				}
			}
			continue
		}
		// 不用残缺的属性提交登录、认定身份或生成下载链接。
		if a == nil && tag != "" && !strings.HasPrefix(tag, "/") {
			if form != nil {
				form.valid = false
			}
			if tag != "template" && tag != "svg" {
				continue
			}
		}
		if card != nil && slot.depth > 0 {
			if tag == slot.tag {
				slot.depth++
			} else if tag == "/"+slot.tag {
				slot.close(card)
			}
		} else if card != nil && (a["slot"] == "title" || a["slot"] == "author") {
			switch tag {
			case "a", "div", "span", "h2", "h3":
				slot = webSlot{tag: tag, name: a["slot"], depth: 1}
			}
		}
		switch tag {
		case "template", "svg":
			skip, skipDepth = tag, 1
		case "form":
			method = strings.ToLower(a["method"])
			action := a["action"]
			if action == "" {
				action = u.String()
			}
			form = &webFields{action: action, fields: url.Values{}, valid: card == nil && form == nil}
			loginForm = loginLabel.MatchString(action + " " + a["id"] + " " + a["class"])
			logoutForm, logoutButton, button = false, false, false
			if target, err := (&catalog{root: u}).resolve(u, action); err == nil {
				logoutForm = logoutLabel.MatchString(path.Base(target.Path)) || logoutClass.MatchString(a["id"]+" "+a["class"])
			}
		case "input":
			if form != nil {
				form.input(a, method)
				if strings.EqualFold(a["type"], "submit") && logoutLabel.MatchString(a["value"]) {
					logoutButton = true
				}
			}
		case "button":
			buttonText.Reset()
			_, disabled := a["disabled"]
			button = form != nil && !disabled && (a["type"] == "" || strings.EqualFold(a["type"], "submit"))
			if button && (logoutLabel.MatchString(a["name"]) || logoutLabel.MatchString(strings.TrimSpace(a["aria-label"])) || logoutLabel.MatchString(strings.TrimSpace(a["title"]))) {
				logoutButton = true
			}
		case "/button":
			if button && logoutLabel.MatchString(strings.Join(strings.Fields(buttonText.String()), " ")) {
				logoutButton = true
			}
			button = false
		case "/form":
			if form != nil && form.valid {
				if form.pass == "" && form.user == "" && form.query == "" && (logoutForm || logoutButton) {
					if _, err := (&catalog{root: u}).resolve(u, form.action); err == nil {
						p.signedIn = true
					}
				} else if method == "post" && loginForm && form.pass != "" && form.user != "" && form.user != form.pass {
					if p.login != nil {
						tooManyLogins = true
					}
					p.hasLogin = true
					p.login = form
				} else if (method == "" || method == "get") && form.query != "" && form.pass == "" {
					if old := p.search; old != nil && !old.sameSearch(form, u) {
						tooManySearches = true
					}
					p.search = form
				}
			}
			form = nil
			button = false
		case "z-bookcard", "book-card":
			slot = webSlot{}
			format := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(a["extension"])), ".")
			card = &webRecord{href: a["href"], title: a["title"], author: a["author"], language: a["language"], year: a["year"], size: a["filesize"], format: format}
		case "/z-bookcard", "/book-card":
			if card != nil {
				p.books = append(p.books, *card)
			}
			card = nil
			slot = webSlot{}
		case "a":
			anchor = a
			text = ""
		case "/a":
			if anchor != nil {
				prev := p.signIn
				p.anchor(anchor, clean(strings.Join(strings.Fields(text), " ")), card)
				if prev != "" && prev != p.signIn {
					tooManySignIns = true
				}
			}
			anchor = nil
			text = ""
		}
		if len(p.books) > 1024 {
			return nil, ErrContent
		}
	}
	if tooManyLogins {
		p.login = nil
	}
	if tooManyLogins || tooManySignIns {
		p.signIn = ""
	}
	if tooManySearches {
		p.search = nil
	}
	return p, nil
}

func (p *webPage) anchor(a map[string]string, text string, card *webRecord) {
	href := strings.TrimSpace(a["href"])
	if href == "" || href[0] == '#' {
		return
	}
	u, err := url.Parse(href)
	if err != nil {
		return
	}
	bookLink := strings.Contains(strings.ToLower(u.Path), "/book/") || a["itemprop"] == "url" || a["data-title"] != ""
	if card != nil {
		if card.href == "" && bookLink {
			card.href = href
		}
		return
	}
	if strings.EqualFold(a["rel"], "next") {
		p.next = href
		return
	}
	if text == "" {
		text = a["title"]
	}
	if text == "" {
		text = strings.TrimSpace(a["aria-label"])
	}
	_, download := a["download"]
	classes := " " + strings.ToLower(strings.Join(strings.Fields(a["class"]), " ")) + " "
	direct := download || strings.Contains(classes, " dlbutton ") || strings.Contains(classes, " download ") || webDownload.MatchString(text) || a["rel"] == "enclosure"
	if !direct && !bookLink {
		if _, err := (&catalog{root: p.base}).resolve(p.base, href); err != nil {
			return
		}
		if logoutLabel.MatchString(path.Base(u.Path)) || logoutLabel.MatchString(text) || logoutClass.MatchString(a["id"]+" "+a["class"]) {
			p.signedIn = true
		} else if loginLink.MatchString(path.Base(u.Path)) || loginLink.MatchString(text) {
			p.hasLogin = true
			p.signIn = href
		}
		return
	}
	// 链接可能带临时签名。仅从路径提取扩展名，不从参数猜格式，也不选择声明互相矛盾的文件。
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(u.Path)), ".")
	format := strings.ToLower(strings.TrimSpace(a["data-format"]))
	for _, hint := range []string{bookFormat(a["type"], u.Path), ext} {
		if !bookfile.Supported(hint) {
			continue
		}
		if format != "" && format != hint {
			return
		}
		format = hint
	}
	if format == "" {
		format = strings.ToLower(webFormat.FindString(text))
	}
	if direct && format == "" && ext != "" {
		return
	}
	if title := a["data-title"]; title != "" {
		text = title
	}
	p.books = append(p.books, webRecord{title: text, author: a["data-author"], language: a["lang"], format: format, href: href, direct: direct})
}

func (s *formSite) results(p *webPage) (Page, error) {
	var out Page
	if p.next != "" {
		if u, err := s.resolve(p.base, p.next); err == nil {
			if s.privateLink(u) {
				return Page{}, ErrContent
			}
			out.Next = u.String()
		}
	}
	seen := map[string]bool{}
	for _, entry := range p.books {
		u, err := s.resolve(p.base, entry.href)
		if err != nil || seen[u.String()] || len(out.Books) >= 80 {
			continue
		}
		b := Book{Title: clean(entry.title), Author: clean(entry.author), Language: clean(entry.language), Size: clean(entry.size), Year: clean(entry.year), Format: entry.format}
		if !publicBook(b) || len(b.Size) > 48 || len(b.Year) > 12 || len(b.Format) > 12 {
			continue
		}
		values := strings.Join([]string{b.Title, b.Author, b.Language, b.Size, b.Year, b.Format}, " ")
		if !utf8.ValidString(values) || s.containsSecret(values) || s.privateLink(u) {
			return Page{}, ErrContent
		}
		seen[u.String()] = true
		if bookfile.Supported(b.Format) {
			b.Href = u.String()
			b.acquisition = b.Href
			b.edition = b.Format
			b.listing = s.root.String()
			if !entry.direct {
				b.listing = "detail|" + b.listing
			}
		} else {
			b.Format = ""
		}
		out.Books = append(out.Books, b)
	}
	if len(out.Books) == 0 && p.search == nil {
		return Page{}, ErrWebForm
	}
	return out, nil
}
