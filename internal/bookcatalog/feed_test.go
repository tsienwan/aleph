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

func TestBrowseAndDownload(t *testing.T) {
	const catalog = feedStart + `
		<entry xml:base="../"><title>分类</title>
			<link rel="subsection" href="by-tag/" type="application/atom+xml;profile=opds-catalog"/>
		</entry></feed>`
	const listing = feedStart + `
		<link rel="next" href="?page=2" />
		<entry xml:base="files/" xmlns:d="http://purl.org/dc/terms/">
			<title> 星港&#x202e; · 第 1 卷</title>
			<author><name>甲</name></author><author><name>乙</name></author>
			<d:issued>2024-03-15</d:issued><d:language>zh</d:language>
			<link rel="http://opds-spec.org/acquisition" href="first.azw3?ticket=private" type="application/x-mobipocket-ebook" length="1048576"/>
			<link rel="http://opds-spec.org/acquisition/open-access" href="first.cbz" type="application/vnd.comicbook+zip"/>
		</entry></feed>`
	user, pass := rand.Text(), rand.Text()
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if name, secret, ok := r.BasicAuth(); !ok || name != user || secret != pass || r.Method != "GET" || r.Header.Get("Cookie") != "" {
			t.Error("请求未按要求使用阅读器凭据")
		}
		w.Header().Set("Set-Cookie", "ignored=1")
		w.Header().Set("Content-Type", booksType)
		switch r.RequestURI {
		case "/library/index/":
			io.WriteString(w, catalog)
		case "/library/by-tag/":
			io.WriteString(w, listing)
		case "/library/by-tag/?page=2":
			io.WriteString(w, feedStart+"</feed>")
		case "/library/by-tag/files/first.azw3?ticket=private":
			w.Header().Set("Content-Type", "application/octet-stream")
			io.WriteString(w, "example")
		default:
			t.Errorf("非预期路径 %q", r.RequestURI)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, err := newCatalog(srv.Client(), srv.URL+"/library/index/", user, pass)
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.Search(t.Context(), "", "")
	if err != nil || len(p.Folders) != 1 || p.Folders[0].Title != "分类" || p.Folders[0].Href != srv.URL+"/library/by-tag/" {
		t.Fatalf("根目录异常 %+v %v", p, err)
	}
	p, err = c.Search(t.Context(), "", p.Folders[0].Href)
	if err != nil || len(p.Books) != 2 || p.Next != srv.URL+"/library/by-tag/?page=2" {
		t.Fatalf("分类异常 %+v %v", p, err)
	}
	b := p.Books[0]
	if b.Title != "星港 · 第 1 卷" || b.Author != "甲, 乙" || b.Year != "2024" || b.Language != "zh" || b.Format != "azw3" || b.Size != "1.0 MiB" || p.Books[1].Format != "cbz" {
		t.Fatalf("书目异常 %+v", p.Books)
	}
	if raw, err := json.Marshal(p); err != nil || strings.Contains(string(raw), srv.URL) || strings.Contains(string(raw), "private") {
		t.Fatal("不应序列化地址")
	}
	p, err = c.Search(t.Context(), "忽略此词", p.Next)
	if err != nil || len(p.Books) != 0 || p.Next != "" {
		t.Fatalf("下一页异常 %+v %v", p, err)
	}
	// API 处理下一次请求时会重新创建来源，并使用后端缓存的原始书目。
	other, err := newCatalog(srv.Client(), srv.URL+"/library/index/", user, pass)
	if err != nil {
		t.Fatal(err)
	}
	body, n, err := other.Download(t.Context(), b)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(body)
	body.Close()
	if err != nil || string(data) != "example" || n != int64(len(data)) {
		t.Fatalf("获取异常 %d %v", n, err)
	}
	b.Href = srv.URL + "/admin"
	if _, _, err := other.Download(t.Context(), b); err != ErrTarget || calls.Load() != 4 {
		t.Errorf("不应跟随手填链接或重复搜索 %v %d", err, calls.Load())
	}
}

func TestSearchDiscovery(t *testing.T) {
	for _, tc := range []struct {
		name, feed, query, wantPath string
		calls                       int32
		want                        error
	}{
		{"直接模板", rootFeed, "漫画 / 甲&乙?#", "/opds/find", 2, nil},
		{"描述文件", feedStart + `<link rel="search" type="application/opensearchdescription+xml" href="meta/search.xml"/></feed>`, "星港 + volume 1", "/opds/result", 3, nil},
		{"没有搜索", feedStart + "</feed>", "漫画", "", 1, ErrNoSearch},
		{"忽略网页", feedStart + `<link rel="search" type="text/html" href="find?q={searchTerms}"/></feed>`, "漫画", "", 1, ErrNoSearch},
		{"未知必填参数", feedStart + `<link rel="search" type="application/atom+xml" href="find?q={searchTerms}&amp;n={count}"/></feed>`, "漫画", "", 1, ErrNoSearch},
		{"越界描述", feedStart + `<link rel="search" type="application/opensearchdescription+xml" href="//other.example.com/search.xml"/></feed>`, "漫画", "", 1, ErrTarget},
		{"越界模板", feedStart + `<link rel="search" type="application/atom+xml" href="https://other.example.com/{searchTerms}"/></feed>`, "漫画", "", 1, ErrTarget},
		{"目录穿越", feedStart + `<link rel="search" type="application/atom+xml" href="/books/{searchTerms}/index"/></feed>`, "..", "", 1, ErrTarget},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" {
					t.Error("匿名目录不应发送密码")
				}
				calls.Add(1)
				w.Header().Set("Content-Type", rootType)
				switch r.URL.Path {
				case "/opds/":
					io.WriteString(w, tc.feed)
				case "/opds/meta/search.xml":
					w.Header().Set("Content-Type", descriptionType)
					io.WriteString(w, `<OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/">
						<Url type="text/html" template="/html?q={searchTerms}"/>
						<Url type="application/atom+xml" method="POST" template="/write?q={searchTerms}"/>
						<Url type="application/atom+xml" template="../result?q={searchTerms}&amp;page={startPage?}"/>
						</OpenSearchDescription>`)
				case tc.wantPath:
					if r.URL.Query().Get("q") != tc.query || r.URL.Query().Get("page") != "" {
						t.Error("查询词编码错误")
					}
					io.WriteString(w, feedStart+`<entry><title>星港</title><link rel="http://opds-spec.org/acquisition" href="/file" type="application/epub+zip"/></entry></feed>`)
				default:
					t.Error("请求了未声明的接口")
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			c, err := newCatalog(srv.Client(), srv.URL, "", "")
			if err != nil {
				t.Fatal(err)
			}
			p, err := c.Search(t.Context(), tc.query, "")
			if err != tc.want || calls.Load() != tc.calls || err == nil && (len(p.Books) != 1 || p.Books[0].Format != "epub") {
				t.Errorf("搜索结果异常 %+v %v 请求 %d 次", p, err, calls.Load())
			}
		})
	}
}

func TestNoUnsupportedLinks(t *testing.T) {
	const denied = feedStart + `
		<link rel="next" href="//other.example.com/next" />
		<entry xmlns:opds="http://opds-spec.org/2010/catalog">
			<title>试读</title>
			<link rel="subsection" type="application/atom+xml" href="http://other.example.com/folder"/>
			<link rel="http://opds-spec.org/acquisition/buy" href="buy" type="application/pdf"/>
			<link rel="http://opds-spec.org/acquisition/borrow" href="borrow" type="application/pdf"/>
			<link rel="http://opds-spec.org/acquisition/sample" href="sample" type="application/pdf"/>
			<link rel="http://opds-spec.org/acquisition" href="paid" type="application/pdf"><opds:price>1</opds:price></link>
			<link rel="http://opds-spec.org/acquisition" href="indirect" type="application/pdf"><opds:indirectAcquisition type="text/html"/></link>
			<link rel="http://opds-spec.org/acquisition" href="login.pdf" type="text/html"/>
			<link rel="http://opds-spec.org/acquisition" href="//other.example.com/file" type="application/pdf"/>
			<link rel="http://opds-spec.org/acquisition" href="/file" type="application/pdf" xml:base="//other.example.com/"/>
		</entry></feed>`
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", rootType)
		io.WriteString(w, denied)
	}))
	defer srv.Close()
	c, err := newCatalog(srv.Client(), srv.URL, rand.Text(), rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.Search(t.Context(), "", "")
	if err != nil || len(p.Books) != 1 || len(p.Folders) != 0 || p.Next != "" || p.Books[0].Href != "" || p.Books[0].Access != "preview" {
		t.Fatalf("只可说明提供试读，不应显示获取链接 %+v %v", p, err)
	}
	for _, target := range []string{"//other.example.com/foo", "https://example.com/", "http://" + c.root.Host + "/", "https://user@" + c.root.Host + "/", srv.URL + "/books#part", "javascript:alert(1)"} {
		if _, err := c.Search(t.Context(), "", target); err != ErrTarget {
			t.Errorf("越界翻页 %q %v", target, err)
		}
	}
	if calls.Load() != 1 {
		t.Error("不应请求越界链接")
	}
}

func TestDownloadErrors(t *testing.T) {
	for _, tc := range []struct {
		code int
		want error
	}{
		{200, ErrContent}, {401, ErrLogin}, {403, ErrLogin}, {404, ErrUnavailable}, {429, ErrLimit}, {500, ErrUnavailable}, {302, ErrTarget},
	} {
		t.Run(fmt.Sprint(tc.code), func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Location", "/redirected")
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(tc.code)
				io.WriteString(w, "<html/>")
			}))
			defer srv.Close()
			c, err := newCatalog(srv.Client(), srv.URL, "", "")
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := c.Download(t.Context(), Book{Href: srv.URL, acquisition: srv.URL, Format: "pdf"}); err != tc.want || calls.Load() != 1 {
				t.Errorf("获取错误未处理 %v %d", err, calls.Load())
			}
		})
	}
}

func TestCandidateLimits(t *testing.T) {
	c, err := newCatalog(http.DefaultClient, "https://books.example.com", "", "")
	if err != nil {
		t.Fatal(err)
	}
	e := atomEntry{Title: strings.Repeat("a", 4096)}
	for i := range 1025 {
		e.Links = append(e.Links, atomLink{Rel: "http://opds-spec.org/acquisition", Href: fmt.Sprint(i), Type: "application/pdf"})
	}
	f := &atomFeed{Entries: []atomEntry{e}}
	if n := len(c.page(f, c.root).Books); n == 0 || n >= maxFeed/4096 {
		t.Errorf("展开过多 %d", n)
	}
	f.Entries[0].Title = "短"
	if n := len(c.page(f, c.root).Books); n != 1024 {
		t.Errorf("条数异常 %d", n)
	}
	for _, s := range []string{".", "..", "../x", "%2e%2e"} {
		if _, err := c.expand(c.root, "find/{searchTerms}", s); err != ErrTarget {
			t.Errorf("未拒绝危险路径 %q", s)
		}
	}
	if got, err := c.expand(c.root, "find/{searchTerms}", "书 + 1"); err != nil || got.EscapedPath() != "/opds/find/%E4%B9%A6%20%2B%201" {
		t.Errorf("搜索路径转义错误 %v %v", got, err)
	}
}

func TestBookFormats(t *testing.T) {
	for _, tc := range []struct{ content, path, format string }{
		{"application/epub+zip", "/book", "epub"},
		{"application/vnd.amazon.ebook", "/book", "azw3"},
		{"application/x-mobipocket-ebook", "/book", "mobi"},
		{"application/x-mobipocket-ebook", "/book.AZW3", "azw3"},
		{"application/zip", "/story.cbz", "cbz"},
		{"application/vnd.comicbook-rar", "/story", "cbr"},
		{"application/zip", "/story", "zip"},
		{"application/pdf", "/story", "pdf"},
		{"text/plain;charset=UTF-8", "/story", "txt"},
		{"application/x-fictionbook+xml", "/story", "fb2"},
		{"image/vnd.djvu", "/story", "djvu"},
		{"application/octet-stream", "/story.azw3", "azw3"},
		{"application/octet-stream", "/story", ""},
		{"text/html", "/story.pdf", ""},
		{"application/vnd.adobe.adept+xml", "/story.epub", ""},
	} {
		if got := bookFormat(tc.content, tc.path); got != tc.format {
			t.Errorf("%s %s 得到 %s，期望 %s", tc.content, tc.path, got, tc.format)
		}
	}
}
