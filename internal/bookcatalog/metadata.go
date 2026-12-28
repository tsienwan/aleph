package bookcatalog

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/httpx"
)

const (
	openLibrary   = "https://openlibrary.org"
	googleVolumes = "https://www.googleapis.com/books/v1/volumes"
	googleBooks   = "https://books.google.com/books"
	pageSize      = 20
)

var (
	apiKey  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
	openKey = regexp.MustCompile(`^OL[0-9]{1,16}[WM]$`)
)

func ValidAPIKey(key string) bool { return apiKey.MatchString(key) }
func IsMetadata(kind string) bool { return kind == "openlibrary" || kind == "googlebooks" }

// 书目接口和 OPDS 授权分离，不能借目录地址转发官方密钥。
type metadata struct {
	client    *http.Client
	kind, key string
}

func Metadata(client *http.Client, kind, key string) (Provider, error) {
	if !IsMetadata(kind) || kind == "openlibrary" && key != "" {
		return nil, ErrTarget
	}
	if kind == "googlebooks" && !ValidAPIKey(key) {
		return nil, ErrAPIKey
	}
	c := *client
	c.CheckRedirect, c.Jar = httpx.NoRedirect, nil
	return &metadata{client: &c, kind: kind, key: key}, nil
}

func (*metadata) Download(context.Context, Book) (io.ReadCloser, int64, error) {
	// 预览、借阅、跨站文件和 Adobe 凭证都由原平台处理。
	return nil, 0, ErrTarget
}

// Open Library 的匿名配额按实例共用，两个账号同时搜索也不会突发并行请求。
var openPace struct {
	sync.Mutex
	next time.Time
}

func waitOpen(ctx context.Context) error {
	openPace.Lock()
	now := time.Now()
	if openPace.next.Before(now) {
		openPace.next = now
	}
	wait := openPace.next.Sub(now)
	if wait > 3*time.Second {
		openPace.Unlock()
		return ErrLimit
	}
	openPace.next = openPace.next.Add(time.Second)
	openPace.Unlock()
	if wait == 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (m *metadata) Search(ctx context.Context, query, cursor string) (Page, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	offset := 0
	if cursor != "" {
		// 只保留页码及查询条件，绝不使用第三方返回的下一页地址。
		raw, q, found := strings.Cut(cursor, ":")
		n, err := strconv.Atoi(raw)
		if !found || err != nil || n < 1 || n > 1000000 {
			return Page{}, ErrTarget
		}
		offset, query = n, q
	}
	query = strings.TrimSpace(query)
	if query == "" || len(query) > 1024 || !utf8.ValidString(query) {
		return Page{}, ErrNoSearch
	}
	endpoint := googleVolumes
	params := url.Values{"q": {query}}
	if m.kind == "openlibrary" {
		if err := waitOpen(ctx); err != nil {
			return Page{}, err
		}
		endpoint = openLibrary + "/search.json"
		params.Set("fields", "key,title,author_name,first_publish_year,editions,editions.key,editions.title,editions.ebook_access,editions.language,editions.publish_year")
		params.Set("limit", strconv.Itoa(pageSize))
		params.Set("offset", strconv.Itoa(offset))
	} else {
		params.Set("startIndex", strconv.Itoa(offset))
		params.Set("maxResults", strconv.Itoa(pageSize))
		params.Set("fields", "totalItems,items(id,volumeInfo(title,subtitle,authors,publishedDate,language,industryIdentifiers),accessInfo(accessViewStatus,viewability,publicDomain,epub,pdf),saleInfo(saleability))")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return Page{}, ErrTarget
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Aleph (personal book catalog)")
	if m.kind == "googlebooks" {
		req.Header.Set("X-Goog-Api-Key", m.key)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return Page{}, ErrUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 429:
		return Page{}, ErrLimit
	case 400, 401, 403:
		if m.kind == "googlebooks" {
			return Page{}, ErrAPIKey
		}
		return Page{}, ErrUnavailable
	default:
		return Page{}, ErrUnavailable
	}
	if mediaType(resp.Header.Get("Content-Type")) != "application/json" || resp.ContentLength > maxFeed {
		return Page{}, ErrContent
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeed+1))
	if err != nil {
		return Page{}, ErrUnavailable
	}
	if len(body) > maxFeed {
		return Page{}, ErrContent
	}
	var page Page
	var n, total int
	if m.kind == "openlibrary" {
		page, n, total, err = parseOpenLibrary(body)
	} else {
		page, n, total, err = parseGoogleBooks(body)
		if page.echoes(m.key) {
			return Page{}, ErrContent
		}
	}
	if err == nil && n > 0 && offset+n < total && offset+n <= 1000000 {
		page.Next = strconv.Itoa(offset+n) + ":" + query
	}
	return page, err
}

func publicBook(b Book) bool {
	return b.Title != "" && len(b.Title) <= 4096 && len(b.Author) <= 4096 && len(b.Language) <= 128 && len(b.Translator) <= 4096
}

func parseOpenLibrary(body []byte) (Page, int, int, error) {
	type edition struct {
		Key, Title string
		Language   []string
		Year       json.RawMessage `json:"publish_year"`
		Access     string          `json:"ebook_access"`
	}
	var data struct {
		Total int `json:"numFound"`
		Docs  []struct {
			Key, Title string
			Authors    []string `json:"author_name"`
			FirstYear  int      `json:"first_publish_year"`
			Editions   struct{ Docs []edition }
		}
	}
	if json.Unmarshal(body, &data) != nil || data.Docs == nil || len(data.Docs) > pageSize {
		return Page{}, 0, 0, ErrContent
	}
	var p Page
	for _, doc := range data.Docs {
		b := Book{Title: clean(doc.Title), Author: clean(strings.Join(doc.Authors, ", ")), Access: "catalog"}
		key := strings.TrimPrefix(doc.Key, "/works/")
		path := "/works/"
		if len(doc.Editions.Docs) > 0 {
			// 权限、语言和年份都取同一个版次，作品级首版年份不能当成当前版年份。
			e := doc.Editions.Docs[0]
			key = strings.TrimPrefix(e.Key, "/books/")
			if !strings.HasSuffix(key, "M") {
				continue
			}
			path = "/books/"
			if t := clean(e.Title); t != "" {
				b.Title = t
			}
			b.Language = clean(strings.Join(e.Language, ", "))
			b.Year = yearOf(strings.Trim(string(e.Year), "[]\""))
			switch e.Access {
			case "public":
				b.Access = "read"
			case "borrowable":
				b.Access = "borrow"
			case "printdisabled":
				b.Access = "catalog"
			}
		} else {
			if !strings.HasSuffix(key, "W") {
				continue
			}
			b.Year = yearOf(strconv.Itoa(doc.FirstYear))
		}
		if !openKey.MatchString(key) || !publicBook(b) {
			continue
		}
		b.Identifier = key
		b.InfoURL = openLibrary + path + key
		p.Books = append(p.Books, b)
	}
	return p, len(data.Docs), data.Total, nil
}

func parseGoogleBooks(body []byte) (Page, int, int, error) {
	type file struct {
		IsAvailable                bool
		DownloadLink, ACSTokenLink string
	}
	var data struct {
		TotalItems *int
		Items      []struct {
			ID         string
			VolumeInfo struct {
				Title, Subtitle, PublishedDate, Language string
				Authors                                  []string
				IndustryIdentifiers                      []struct{ Type, Identifier string }
			}
			AccessInfo struct {
				AccessViewStatus, Viewability string
				PublicDomain                  bool
				EPUB, PDF                     file
			}
			SaleInfo struct{ Saleability string }
		}
	}
	if json.Unmarshal(body, &data) != nil || data.TotalItems == nil || len(data.Items) > pageSize {
		return Page{}, 0, 0, ErrContent
	}
	var p Page
	for _, v := range data.Items {
		if !apiKey.MatchString(v.ID) {
			continue
		}
		info, a := v.VolumeInfo, v.AccessInfo
		b := Book{Title: clean(info.Title), Author: clean(strings.Join(info.Authors, ", ")), Language: clean(info.Language), Year: yearOf(info.PublishedDate), Identifier: v.ID, Access: "catalog"}
		if subtitle := clean(info.Subtitle); b.Title != "" && subtitle != "" {
			b.Title += " · " + subtitle
		}
		if !publicBook(b) {
			continue
		}
		for _, id := range info.IndustryIdentifiers {
			if id.Type == "ISBN_13" && validISBN(id.Identifier) {
				b.Identifier = id.Identifier
				break
			}
		}
		b.InfoURL = googleBooks + "?id=" + v.ID
		// 仅构造公开卷页；下载地址、地区参数和授权凭证均不返回给浏览器。
		switch {
		case a.AccessViewStatus == "FULL_PUBLIC_DOMAIN" && a.PublicDomain && a.Viewability == "ALL_PAGES":
			b.Access = "read"
			for _, format := range []struct {
				item file
				name string
			}{{a.EPUB, "epub"}, {a.PDF, "pdf"}} {
				if format.item.IsAvailable && format.item.DownloadLink != "" && format.item.ACSTokenLink == "" {
					if b.Format != "" {
						b.Format += " / "
					}
					b.Format += format.name
				}
			}
		case a.AccessViewStatus == "SAMPLE" || a.Viewability == "PARTIAL":
			b.Access = "preview"
			b.PreviewURL = b.InfoURL + "&printsec=frontcover"
		case v.SaleInfo.Saleability == "FOR_SALE":
			b.Access = "buy"
		}
		p.Books = append(p.Books, b)
	}
	return p, len(data.Items), *data.TotalItems, nil
}
