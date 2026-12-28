package bookcatalog

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type catalogTransport func(*http.Request) *http.Response

func (f catalogTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func jsonReply(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestOpenLibraryEditionAndPaging(t *testing.T) {
	hits := 0
	client := &http.Client{Transport: catalogTransport(func(r *http.Request) *http.Response {
		hits++
		values := r.URL.Query()
		if r.URL.Scheme != "https" || r.URL.Host != "openlibrary.org" || r.URL.Path != "/search.json" || values.Get("q") != "作品:甲 / 乙" || r.Header.Get("X-Goog-Api-Key") != "" || r.Header.Get("Authorization") != "" {
			t.Error("书目请求越界或检索词有误")
		}
		if hits == 1 {
			if values.Get("offset") != "0" {
				t.Error("偏移位置有误")
			}
			return jsonReply(`{"numFound":2,"docs":[{"key":"/works/OL123W","title":"作品","author_name":["甲"],"first_publish_year":1900,"editions":{"docs":[{"key":"/books/OL42M","title":"作品 · 译本","language":["chi"],"ebook_access":"borrowable","publish_year":[2024]}]}}]}`)
		}
		if values.Get("offset") != "1" {
			t.Error("翻页位置有误")
		}
		return jsonReply(`{"numFound":2,"docs":[{"key":"OL124W","title":"另一作品","first_publish_year":2021}]}`)
	})}
	m, err := Metadata(client, "openlibrary", "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := m.Search(t.Context(), "作品:甲 / 乙", "")
	if err != nil || p.Next == "" || len(p.Books) != 1 {
		t.Fatal("首个版次丢失")
	}
	b := p.Books[0]
	if b.Access != "borrow" || b.Href != "" || b.Title != "作品 · 译本" || b.Author != "甲" || b.Year != "2024" || b.Identifier != "OL42M" || b.InfoURL != openLibrary+"/books/OL42M" {
		t.Fatalf("版次或权限不符 %+v", b)
	}
	if _, _, err = m.Download(t.Context(), b); err != ErrTarget {
		t.Fatal("借阅不能成为下载")
	}
	p, err = m.Search(t.Context(), "其他检索", p.Next)
	if err != nil || p.Next != "" || len(p.Books) != 1 || p.Books[0].InfoURL != openLibrary+"/works/OL124W" || hits != 2 {
		t.Fatal("翻页未使用原请求中的条件")
	}
	if _, err := m.Search(t.Context(), "", "https://other.example.com/"); err != ErrTarget || hits != 2 {
		t.Fatal("任意地址不能成为书目游标")
	}
}

func TestGoogleRightsAndIsolation(t *testing.T) {
	key := rand.Text()
	hits := 0
	client := &http.Client{Transport: catalogTransport(func(r *http.Request) *http.Response {
		hits++
		if !strings.HasPrefix(r.URL.String(), googleVolumes+"?") || strings.Contains(r.URL.String(), key) || r.Header.Get("X-Goog-Api-Key") != key || r.Header.Get("Authorization") != "" || r.URL.Query().Get("q") != "作品 甲" {
			t.Error("接口或密钥位置错误")
		}
		if hits == 2 {
			response := jsonReply("{}")
			response.StatusCode = 302
			response.Header.Set("Location", "https://other.example.com/")
			return response
		}
		if hits == 3 {
			response := jsonReply("{}")
			response.StatusCode = 403
			return response
		}
		if hits == 4 {
			return jsonReply(`{"totalItems":1,"items":[{"id":"vol","volumeInfo":{"title":"` + key + `"}}]}`)
		}
		return jsonReply(`{"totalItems":6,"items":[
   {"id":"volume1","volumeInfo":{"title":"卷一","industryIdentifiers":[{"type":"ISBN_13","identifier":"9781234567897"}]},"accessInfo":{"viewability":"PARTIAL","accessViewStatus":"SAMPLE","epub":{"isAvailable":true,"acsTokenLink":"opaque"}}},
   {"id":"volume2","volumeInfo":{"title":"卷二","infoLink":"https://other.example.com/opaque"},"accessInfo":{"accessViewStatus":"FULL_PUBLIC_DOMAIN","publicDomain":true,"viewability":"ALL_PAGES","pdf":{"isAvailable":true,"downloadLink":"opaque"},"epub":{"isAvailable":true,"downloadLink":"opaque","acsTokenLink":"opaque"}}},
   {"id":"volume3","volumeInfo":{"title":"卷三"},"saleInfo":{"saleability":"FOR_SALE"},"accessInfo":{"epub":{"isAvailable":true,"downloadLink":"opaque"}}},
   {"id":"injected&key=value","volumeInfo":{"title":"非法编号"}}
  ]}`)
	})}
	provider, err := Metadata(client, "googlebooks", key)
	if err != nil {
		t.Fatal(err)
	}
	p, err := provider.Search(t.Context(), "作品 甲", "")
	if err != nil || len(p.Books) != 3 || p.Next == "" {
		t.Fatalf("卷资料缺失 %v", err)
	}
	a, b, c := p.Books[0], p.Books[1], p.Books[2]
	if a.Access != "preview" || a.Identifier != "9781234567897" || a.PreviewURL == "" || b.Format != "pdf" || b.Access != "read" || c.Access != "buy" {
		t.Fatalf("访问能力不符 %+v", p)
	}
	raw, _ := json.Marshal(p)
	for _, s := range []string{"opaque", key, "other.example.com"} {
		if strings.Contains(string(raw), s) {
			t.Fatal("返回了第三方不透明链接或密钥")
		}
	}
	for _, item := range p.Books {
		if item.Href != "" {
			t.Fatal("原站权限不能成为可直接下载的文件")
		}
	}
	if _, err = provider.Search(t.Context(), "", p.Next); err != ErrUnavailable || hits != 2 {
		t.Fatal("不应跟随跳转")
	}
	if _, err = provider.Search(t.Context(), "作品 甲", ""); err != ErrAPIKey || hits != 3 {
		t.Fatal("应提示检查接口密钥")
	}
	if p, err := provider.Search(t.Context(), "作品 甲", ""); err != ErrContent || len(p.Books) != 0 {
		t.Fatal("不能回传远端书目中的接口密钥")
	}
	if _, err = Metadata(client, "openlibrary", key); err != ErrTarget {
		t.Fatal("密钥不能跨站转发")
	}
}

func TestWebsiteAddress(t *testing.T) {
	if got, err := NormalizeWebsite("https://z-library.example/login/"); err != nil || got != "https://z-library.example/login/" {
		t.Error("原站登录路径应保留")
	}
	for _, raw := range []string{"http://books.example.com", "https://books.example.com/?key=value", "https://books.example.com/#key", "https://a@books.example.com/", "https://books.example.com/../path", "https://books.example.com/%2f"} {
		if _, err := NormalizeWebsite(raw); err == nil {
			t.Errorf("错误接受网址 %s", raw)
		}
	}
}
