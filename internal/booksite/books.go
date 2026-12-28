package booksite

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/bookcatalog"
	"github.com/tsienwan/aleph/internal/bookfile"
	"github.com/tsienwan/aleph/internal/skillsite"
)

// Book 只导出显示资料。下载时要再次核对来源和登录会话，不接受前端给出的站点编号或链接。
type Book struct {
	Title, Author, Language, Year, Format, Size string
	id, hash, origin                            string
	session                                     [32]byte
}

type entry struct {
	ID                                                       json.Number
	Hash, Title, Author, Language, Extension, FilesizeString string
	Year, Filesize                                           json.RawMessage
}

var bookHash = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func scalar(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	if number.Match(raw) {
		return string(raw)
	}
	return ""
}

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return ' '
		}
		return r
	}, html.UnescapeString(s))
	return strings.Join(strings.Fields(s), " ")
}

func (s session) echoed(text string) bool {
	return strings.Contains(text, s.key) || strings.Contains(text, url.QueryEscape(s.key)) ||
		strings.Contains(strings.ToLower(text), "remix_user") || text == s.id
}

func Search(ctx context.Context, origin, cookie, query string, page int) ([]Book, bool, error) {
	c, err := connect(origin, cookie)
	if err != nil {
		return nil, false, err
	}
	defer c.http.CloseIdleConnections()
	return c.search(ctx, query, page)
}

func (c *client) search(ctx context.Context, query string, page int) ([]Book, bool, error) {
	query = strings.TrimSpace(query)
	if page < 1 || query == "" || !utf8.ValidString(query) || utf8.RuneCountInString(query) > 160 ||
		strings.IndexFunc(query, unicode.IsControl) >= 0 {
		return nil, false, ErrContent
	}
	const limit = 20
	result, err := c.api(ctx, "/eapi/book/search", url.Values{
		"message": {query}, "page": {strconv.Itoa(page)}, "limit": {strconv.Itoa(limit)},
	})
	if err != nil {
		return nil, false, err
	}
	current, err := result.Pagination.Current.Int64()
	if result.Books == nil || result.Pagination.Current != "" && (err != nil || current != int64(page)) {
		return nil, false, ErrContent
	}
	books := make([]Book, 0, limit)
	fingerprint := sha256.Sum256([]byte(c.header()))
	for _, item := range result.Books {
		if !number.MatchString(item.ID.String()) || !bookHash.MatchString(item.Hash) {
			continue
		}
		b := Book{
			Title: clean(item.Title), Author: clean(item.Author), Language: clean(item.Language),
			Year: clean(scalar(item.Year)), Size: clean(item.FilesizeString),
			Format: strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(item.Extension), ".")),
			id:     item.ID.String(), hash: item.Hash, origin: c.origin, session: fingerprint,
		}
		if b.Size == "" {
			if n, err := strconv.ParseUint(scalar(item.Filesize), 10, 63); err == nil && n > 0 {
				b.Size = fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
			}
		}
		if b.Title == "" || len(b.Title) > 3072 || len(b.Author) > 1024 || len(b.Language) > 128 ||
			len(b.Year) > 32 || len(b.Size) > 48 || len(b.Format) > 16 {
			continue
		}
		for _, text := range []string{b.Title, b.Author, b.Language, b.Year, b.Size, b.Format} {
			if c.echoed(text) || strings.Contains(text, "://") {
				return nil, false, ErrContent
			}
		}
		books = append(books, b)
		if len(books) == limit {
			break
		}
	}
	if len(result.Books) > 0 && len(books) == 0 {
		return nil, false, ErrContent
	}
	// 有的响应没有总页数。满页时仍允许主动翻页，不在后台自动请求下一页。
	more := len(result.Books) >= limit
	if result.Pagination.TotalPages != "" {
		total, err := result.Pagination.TotalPages.Int64()
		if err != nil || total < 0 {
			return nil, false, ErrContent
		}
		more = int64(page) < total
	}
	return books, len(books) > 0 && more, nil
}

func Download(ctx context.Context, origin, cookie string, book Book) (io.ReadCloser, int64, error) {
	c, err := connect(origin, cookie)
	if err != nil {
		return nil, -1, err
	}
	defer c.http.CloseIdleConnections()
	files := skillsite.PublicClient()
	defer files.CloseIdleConnections()
	files.Timeout = 15 * time.Minute
	return c.download(ctx, files, book)
}

// 只接受已授权来源的文件接口给出的直达地址。CDN 和来源站分开连接，绝不转发账号或跟随重定向。
func (c *client) download(ctx context.Context, files *http.Client, book Book) (io.ReadCloser, int64, error) {
	if book.origin != c.origin || book.session != sha256.Sum256([]byte(c.header())) ||
		!number.MatchString(book.id) || !bookHash.MatchString(book.hash) {
		return nil, -1, ErrTarget
	}
	if !bookfile.Supported(strings.ToLower(book.Format)) {
		return nil, -1, ErrContent
	}
	result, err := c.api(ctx, "/eapi/book/"+book.id+"/"+book.hash+"/file", nil)
	if err != nil {
		return nil, -1, err
	}
	link := result.File.DownloadLink
	if link == "" {
		link = result.DownloadLink
	}
	target, err := c.fileURL(link)
	if err != nil {
		return nil, -1, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
	if err != nil {
		return nil, -1, ErrTarget
	}
	if req.URL.Scheme+"://"+req.URL.Host == c.origin {
		req.Header.Set("Cookie", c.header())
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := request(files, req)
	if err != nil {
		return nil, -1, err
	}
	kind := strings.ToLower(resp.Header.Get("Content-Type"))
	const maxBookBytes = 512 << 20
	if resp.StatusCode != http.StatusOK || resp.ContentLength == 0 || resp.ContentLength > maxBookBytes ||
		strings.Contains(kind, "html") || strings.Contains(kind, "json") {
		resp.Body.Close()
		return nil, -1, ErrContent
	}
	return &fileStream{
		body: resp.Body, buf: bufio.NewReaderSize(resp.Body, 64<<10), key: []byte(c.key), left: maxBookBytes,
	}, resp.ContentLength, nil
}

// 未声明长度的响应也受上限约束。多看一段，避免站点在分块边界回显会话密钥。
type fileStream struct {
	body io.ReadCloser
	buf  *bufio.Reader
	key  []byte
	left int64
}

func (s *fileStream) Close() error { return s.body.Close() }

func (s *fileStream) Read(p []byte) (int, error) {
	n := min(len(p), 32<<10)
	if n == 0 {
		return 0, nil
	}
	chunk, err := s.buf.Peek(n + len(s.key) - 1)
	if err != nil && err != io.EOF {
		return 0, ErrUnavailable
	}
	if len(chunk) == 0 {
		return 0, io.EOF
	}
	if int64(len(chunk)) > s.left || bytes.Contains(chunk, s.key) {
		return 0, ErrContent
	}
	n = copy(p[:n], chunk)
	_, _ = s.buf.Discard(n)
	s.left -= int64(n)
	return n, nil
}

func (c *client) fileURL(raw string) (string, error) {
	if raw == "" || strings.ContainsAny(raw, "#\\") || strings.HasPrefix(raw, "//") {
		return "", ErrTarget
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" || u.Path == "" {
		return "", ErrTarget
	}
	base := c.origin
	if u.IsAbs() || u.Host != "" {
		if u.Scheme != "https" || u.Host == "" || (u.Port() != "" && u.Port() != "443") {
			return "", ErrTarget
		}
		base, err = bookcatalog.NormalizeOrigin("https://" + u.Host)
		if err != nil {
			return "", ErrTarget
		}
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil || c.echoed(raw) || c.echoed(decoded) {
		return "", ErrTarget
	}
	return skillsite.PageURL(base, u.RequestURI())
}
