package bookcatalog

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"mime"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

const (
	atomType        = "application/atom+xml"
	descriptionType = "application/opensearchdescription+xml"
)

type atomFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	ID      string      `xml:"http://www.w3.org/2005/Atom id"`
	Base    string      `xml:"http://www.w3.org/XML/1998/namespace base,attr"`
	Links   []atomLink  `xml:"http://www.w3.org/2005/Atom link"`
	Entries []atomEntry `xml:"http://www.w3.org/2005/Atom entry"`
}

type atomEntry struct {
	Base    string `xml:"http://www.w3.org/XML/1998/namespace base,attr"`
	Title   string `xml:"http://www.w3.org/2005/Atom title"`
	Authors []struct {
		Name string `xml:"http://www.w3.org/2005/Atom name"`
	} `xml:"http://www.w3.org/2005/Atom author"`
	Published string     `xml:"http://www.w3.org/2005/Atom published"`
	Issued    string     `xml:"issued"`
	Language  string     `xml:"language"`
	Links     []atomLink `xml:"http://www.w3.org/2005/Atom link"`
}

type atomLink struct {
	Base     string    `xml:"http://www.w3.org/XML/1998/namespace base,attr"`
	Rel      string    `xml:"rel,attr"`
	Href     string    `xml:"href,attr"`
	Type     string    `xml:"type,attr"`
	Length   string    `xml:"length,attr"`
	Price    *struct{} `xml:"price"`
	Indirect *struct{} `xml:"indirectAcquisition"`
}

type description struct {
	XMLName xml.Name `xml:"OpenSearchDescription"`
	Base    string   `xml:"http://www.w3.org/XML/1998/namespace base,attr"`
	URLs    []struct {
		XMLName  xml.Name
		Base     string `xml:"http://www.w3.org/XML/1998/namespace base,attr"`
		Type     string `xml:"type,attr"`
		Method   string `xml:"method,attr"`
		Rel      string `xml:"rel,attr"`
		Template string `xml:"template,attr"`
	} `xml:"Url"`
}

func mediaType(raw string) string {
	kind, params, err := mime.ParseMediaType(raw)
	if err != nil || kind == atomType && (params["type"] == "entry" || params["profile"] != "" && params["profile"] != "opds-catalog") {
		return ""
	}
	return kind
}

func opdsProfile(raw string) bool {
	kind, params, err := mime.ParseMediaType(raw)
	return err == nil && kind == atomType && params["profile"] == "opds-catalog"
}

// 一些服务的响应头省略 profile，改由目录中的关系或链接声明 OPDS。
func opdsLinks(links []atomLink) bool {
	for _, link := range links {
		if strings.HasPrefix(link.Rel, "http://opds-spec.org/") || opdsProfile(link.Type) {
			return true
		}
	}
	return false
}

func (f *atomFeed) catalogRoot(header string) bool {
	id, err := url.Parse(strings.TrimSpace(f.ID))
	if err != nil || !id.IsAbs() || strings.ContainsAny(f.ID, " \n\t\r") {
		return false
	}
	if opdsProfile(header) || opdsLinks(f.Links) {
		return true
	}
	for _, entry := range f.Entries {
		if opdsLinks(entry.Links) {
			return true
		}
	}
	return false
}

func (c *catalog) readXML(ctx context.Context, u *url.URL, kind string, doc any) error {
	resp, err := c.get(ctx, u, kind)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.ContentLength > maxFeed || mediaType(resp.Header.Get("Content-Type")) != kind {
		return ErrContent
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeed+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrUnavailable
	}
	if len(body) > maxFeed {
		return ErrContent
	}
	body = bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	if len(body) == 0 || body[0] != '<' {
		return ErrContent
	}
	decoder := xml.NewDecoder(bytes.NewReader(body))
	if decoder.Decode(doc) != nil || len(bytes.TrimSpace(body[decoder.InputOffset():])) != 0 {
		return ErrContent
	}
	if f, ok := doc.(*atomFeed); ok && u.String() == c.root.String() && !f.catalogRoot(resp.Header.Get("Content-Type")) {
		return ErrContent
	}
	return nil
}

func (c *catalog) feed(ctx context.Context, u *url.URL) (*atomFeed, error) {
	var f atomFeed
	if err := c.readXML(ctx, u, atomType, &f); err != nil {
		return nil, err
	}
	if len(f.Entries) > 1024 || len(f.Links) > 1024 {
		return nil, ErrContent
	}
	total := 0
	for _, entry := range f.Entries {
		total += len(entry.Links)
		if total > 4096 {
			return nil, ErrContent
		}
	}
	return &f, nil
}

// 解析 xml:base，若父级已经越界则整个子树都不可跟随。
func (c *catalog) base(parent *url.URL, ref string) *url.URL {
	if ref == "" {
		return parent
	}
	u, _ := c.resolve(parent, ref)
	return u
}

var optionalTerm = regexp.MustCompile(`\{[A-Za-z0-9_:.-]+\?\}`)

func (c *catalog) expand(base *url.URL, template, query string) (*url.URL, error) {
	if !strings.Contains(template, "{searchTerms}") || len(template) > 8192 || len(query) > 1024 {
		return nil, ErrNoSearch
	}
	// 未声明值的可选参数按 OpenSearch 留空。查询词既可在路径内，也可在查询串中。
	template = optionalTerm.ReplaceAllString(template, "")
	path, _, _ := strings.Cut(template, "?")
	if strings.Contains(path, "{searchTerms}") && (query == "." || query == ".." || strings.ContainsAny(query, "/\\%")) {
		return nil, ErrTarget
	}
	term := strings.ReplaceAll(url.QueryEscape(query), "+", "%20")
	if len(template)+strings.Count(template, "{searchTerms}")*(len(term)-len("{searchTerms}")) > 8192 {
		return nil, ErrTarget
	}
	ref := strings.ReplaceAll(template, "{searchTerms}", term)
	if strings.ContainsAny(ref, "{}") {
		return nil, ErrNoSearch
	}
	return c.resolve(base, ref)
}

func (c *catalog) searchURL(ctx context.Context, f *atomFeed, query string) (*url.URL, error) {
	base := c.base(c.root, f.Base)
	var descriptor *url.URL
	failure := ErrNoSearch
	for _, link := range f.Links {
		if link.Rel != "search" {
			continue
		}
		ref := c.base(base, link.Base)
		switch mediaType(link.Type) {
		case atomType:
			u, err := c.expand(ref, link.Href, query)
			if err == nil {
				return u, nil
			}
			if err == ErrTarget {
				failure = err
			}
		case descriptionType:
			if descriptor == nil {
				descriptor, _ = c.resolve(ref, link.Href)
				if descriptor == nil {
					failure = ErrTarget
				}
			}
		}
	}
	if descriptor == nil {
		return nil, failure
	}
	// 最多请求一份描述文档，不跟随描述中其他格式、联想词或网页的链接。
	var desc description
	if err := c.readXML(ctx, descriptor, descriptionType, &desc); err != nil {
		return nil, err
	}
	switch desc.XMLName.Space {
	case "http://a9.com/-/spec/opensearch/1.1/", "http://a9.com/-/spec/opensearch/1.0/":
	default:
		return nil, ErrContent
	}
	base = c.base(descriptor, desc.Base)
	for _, link := range desc.URLs {
		if link.XMLName.Space != desc.XMLName.Space || mediaType(link.Type) != atomType ||
			link.Method != "" && link.Method != "GET" || link.Rel != "" && link.Rel != "results" {
			continue
		}
		u, err := c.expand(c.base(base, link.Base), link.Template, query)
		if err == nil {
			return u, nil
		}
		if err == ErrTarget {
			failure = err
		}
	}
	return nil, failure
}

func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return -1
		}
		return r
	}, s))
}

func (c *catalog) page(f *atomFeed, u *url.URL) Page {
	var p Page
	base := c.base(u, f.Base)
	for _, link := range f.Links {
		if link.Rel == "next" && (link.Type == "" || mediaType(link.Type) == atomType) {
			if next, err := c.resolve(c.base(base, link.Base), link.Href); err == nil && next.String() != u.String() {
				p.Next = next.String()
				break
			}
		}
	}
	seen := make(map[string]bool)
	remaining := maxFeed
	for _, entry := range f.Entries {
		parent := c.base(base, entry.Base)
		b := entry.metadata()
		if parent == nil || b.Title == "" || len(b.Title) > 4096 || len(b.Author) > 4096 || len(b.Language) > 128 {
			continue
		}
		for _, link := range entry.Links {
			if link.Price != nil || link.Indirect != nil {
				continue
			}
			href, err := c.resolve(c.base(parent, link.Base), link.Href)
			if err != nil {
				continue
			}
			key := href.String()
			if seen[key] {
				continue
			}
			// 同一条目可以给出多种格式，限制展开后重复的书名、作者和长相对地址。
			size := len(key) + len(b.Title) + len(b.Author) + len(b.Language)
			if len(seen) >= 1024 || size > remaining {
				return p
			}
			switch link.Rel {
			case "subsection", "http://opds-spec.org/sort/new", "http://opds-spec.org/sort/popular", "http://opds-spec.org/sort/featured":
				if mediaType(link.Type) != atomType {
					continue
				}
				p.Folders = append(p.Folders, Folder{Title: b.Title, Href: key})
			case "http://opds-spec.org/acquisition", "http://opds-spec.org/acquisition/open-access":
				format := bookFormat(link.Type, href.Path)
				if format == "" {
					continue
				}
				b.Format, b.Size, b.Href = format, fileSize(link.Length), key
				b.acquisition = b.Href
				p.Books = append(p.Books, b)
			default:
				continue
			}
			seen[key] = true
			remaining -= size
		}
	}
	return p
}

// cursor 只能由上一次搜索返回，调用方在后端保存。翻页、进入分类时不重新读取根目录。
func (c *catalog) Search(ctx context.Context, query, cursor string) (Page, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	u := c.root
	if cursor != "" {
		var err error
		u, err = c.resolve(c.root, cursor)
		if err != nil {
			return Page{}, err
		}
	}
	f, err := c.feed(ctx, u)
	if err == nil && cursor == "" && strings.TrimSpace(query) != "" {
		u, err = c.searchURL(ctx, f, strings.TrimSpace(query))
		if err == nil {
			f, err = c.feed(ctx, u)
		}
	}
	if err == errMissing {
		return Page{}, ErrUnavailable
	}
	if err != nil {
		return Page{}, err
	}
	return c.page(f, u), nil
}
