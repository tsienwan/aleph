package bookcatalog

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestOPDS2NavigationAndRights(t *testing.T) {
	user, pass := rand.Text(), rand.Text()
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if name, pwd, ok := r.BasicAuth(); !ok || name != user || pwd != pass || r.Header.Get("Cookie") != "" {
			t.Error("凭据或会话异常")
		}
		w.Header().Set("Content-Type", opdsJSON+"; charset=utf-8")
		switch r.URL.Path {
		case "/v2/":
			io.WriteString(w, `{"metadata":{"title":"目录"},"links":[{"rel":"search","href":"find{?query,author}","templated":true,"type":"application/opds+json"}],"navigation":[{"title":{"zh":"漫画","en":"Comic"},"href":"shelf","type":"application/opds+json"},{"title":"无效","type":"application/opds+json","href":"//other.example.com/books"}]}`)
		case "/v2/find", "/v2/shelf":
			if r.URL.Path == "/v2/find" && r.URL.Query().Get("query") != "古城 + 甲 / 乙" {
				t.Error("检索条件没有按规范编码")
			}
			io.WriteString(w, `{"metadata":{"title":"结果"},"links":[{"rel":["next"],"href":"shelf","type":"application/opds+json"}],"groups":[{"metadata":{"title":"作品"},"publications":[
    {"metadata":{"title":"古城 卷一","identifier":"urn:isbn:9781234567897","published":"2025-03-01","language":["zh","en"],"author":[{"name":"甲"},"乙"],"translator":{"name":"丙"}},"links":[
    {"rel":"http://opds-spec.org/acquisition","href":"f.epub?ticket=opaque","type":"application/epub+zip","length":120},
    {"rel":"download","href":"f.cbz","type":"application/vnd.comicbook+zip"},
    {"rel":"http://opds-spec.org/acquisition","href":"//other.example.com/unsafe","type":"application/pdf"}]},
    {"metadata":{"title":"原站借阅"},"links":[{"rel":["acquisition","borrow"],"href":"borrow","type":"application/pdf"}]},
    {"metadata":{"title":"试读"},"links":[{"rel":"http://opds-spec.org/acquisition/sample","href":"sample","type":"application/pdf"}]},
    {"metadata":{"title":"按需购买"},"links":[{"rel":"http://opds-spec.org/acquisition/buy","href":"buy","type":"application/pdf"}]},
    {"metadata":{"title":"限制文件"},"links":[
    {"rel":"http://opds-spec.org/acquisition","href":"paid","type":"application/pdf","properties":{"price":{"value":1}}},
    {"rel":"http://opds-spec.org/acquisition","href":"indirect","type":"application/pdf","properties":{"indirectAcquisition":[]}},
    {"rel":"http://opds-spec.org/acquisition","href":"hold","type":"application/pdf","properties":{"availability":{"state":"reserved"}}}
    ]}
    ]}]}`)
		default:
			t.Error("错误跟随了不支持的链接")
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, err := newCatalog(srv.Client(), srv.URL+"/v2/", user, pass)
	if err != nil {
		t.Fatal(err)
	}
	if CheckOPDS(t.Context(), srv.Client(), srv.URL+"/v2/", user, pass) != "ok" {
		t.Fatal("未识别检索声明")
	}
	root, err := c.Search(t.Context(), "", "")
	if err != nil || len(root.Folders) != 1 || root.Folders[0].Title != "漫画" {
		t.Fatalf("导航失败 %v %+v", err, root)
	}
	p, err := c.Search(t.Context(), "古城 + 甲 / 乙", "")
	if err != nil || p.Next != root.Folders[0].Href || len(p.Books) != 6 {
		t.Fatalf("检索结果异常 %v %+v", err, p)
	}
	b := p.Books[0]
	if b.Author != "甲, 乙" || b.Translator != "丙" || b.Year != "2025" || b.Language != "zh, en" || b.Identifier != "9781234567897" || b.Size != "120 B" || b.Format != "epub" || p.Books[1].Format != "cbz" {
		t.Fatal("版次信息丢失")
	}
	if !b.Refreshable() || p.Books[1].Refreshable() {
		t.Fatal("只有明确编号且长度确定的版次可重新获取")
	}
	for i, access := range []string{"borrow", "preview", "buy", "catalog"} {
		v := p.Books[i+2]
		if v.Access != access || v.Href != "" {
			t.Fatal("受限文件不应允许保存")
		}
	}
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), srv.URL) || strings.Contains(string(raw), "opaque") {
		t.Fatal("书目暴露内部链接")
	}
	if _, err := c.Search(t.Context(), "", p.Next); err != nil || hits.Load() != 5 {
		t.Fatal("分页重复打开了根目录")
	}
}

func TestOPDSReflectedCredentials(t *testing.T) {
	user, pass := rand.Text(), rand.Text()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", opdsJSON)
		title := r.Header.Get("Authorization")
		if r.URL.Path == "/password" {
			title = pass
		}
		fmt.Fprintf(w, `{"metadata":{"title":"目录"},"navigation":[{"title":"栏目 %s","href":"shelf","type":"application/opds+json"}]}`, title)
	}))
	defer srv.Close()
	c, err := newCatalog(srv.Client(), srv.URL, user, pass)
	if err != nil {
		t.Fatal(err)
	}
	for _, cursor := range []string{"", "/password"} {
		if page, err := c.Search(t.Context(), "", cursor); err != ErrContent || len(page.Folders) != 0 {
			t.Fatal("不能通过目录标题回显凭据")
		}
	}
}

func TestRefreshSameEditionOnly(t *testing.T) {
	var version atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", booksType)
		n := version.Load()
		title, id, size := "图书", "urn:stable", 12
		switch n {
		case 2:
			title = "第二册"
		case 3:
			id = "urn:other"
		case 4:
			size = 13
		}
		fmt.Fprintf(w, feedStart+`<entry><id>%s</id><title>%s</title><link href="file?ticket=%d" type="text/plain" rel="http://opds-spec.org/acquisition" length="%d" /></entry></feed>`, id, title, n, size)
	}))
	defer srv.Close()
	c, err := newCatalog(srv.Client(), srv.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	page, err := c.Search(t.Context(), "", "")
	if err != nil || len(page.Books) != 1 {
		t.Fatal("目录不可用")
	}
	for i := int32(1); i <= 4; i++ {
		version.Store(i)
		b, err := c.Refresh(t.Context(), page.Books[0])
		if i == 1 && (err != nil || !strings.HasSuffix(b.Href, "ticket=1")) || i > 1 && err == nil {
			t.Fatalf("版次核验异常 %d", i)
		}
	}
}
