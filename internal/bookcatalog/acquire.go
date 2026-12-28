package bookcatalog

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/tsienwan/aleph/internal/bookfile"
)

func bookFormat(raw, name string) string {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	switch mediaType(raw) {
	case "application/pdf":
		return "pdf"
	case "application/epub+zip":
		return "epub"
	case "application/x-azw3", "application/azw3", "application/vnd.amazon.ebook", "application/x-mobi8-ebook", "application/vnd.amazon.mobi8-ebook":
		return "azw3"
	case "application/x-mobipocket-ebook", "application/x-mobi":
		if ext == "azw3" {
			return ext
		}
		return "mobi"
	case "application/vnd.comicbook+zip", "application/x-cbz":
		return "cbz"
	case "application/vnd.comicbook-rar", "application/x-cbr":
		return "cbr"
	case "application/x-rar-compressed", "application/vnd.rar":
		if ext == "cbr" {
			return ext
		}
	case "application/zip", "application/x-zip-compressed":
		if ext == "cbz" || ext == "epub" {
			return ext
		}
		return "zip"
	case "application/x-fictionbook+xml", "application/fb2+xml":
		return "fb2"
	case "image/vnd.djvu", "image/x-djvu":
		return "djvu"
	case "text/plain":
		return "txt"
	case "application/octet-stream":
		if bookfile.Supported(ext) {
			return ext
		}
	}
	return ""
}

func fileSize(raw string) string {
	n, err := strconv.ParseInt(raw, 10, 64)
	switch {
	case err != nil || n < 1:
		return ""
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func (entry atomEntry) metadata() Book {
	b := Book{Title: clean(entry.Title), Language: clean(entry.Language), Translator: clean(entry.Translator)}
	if isbn := strings.TrimPrefix(clean(entry.Identifier), "urn:isbn:"); validISBN(isbn) {
		b.Identifier = isbn
	}
	for _, date := range []string{entry.Issued, entry.Published} {
		if b.Year = yearOf(date); b.Year != "" {
			break
		}
	}
	var authors []string
	for _, author := range entry.Authors {
		if name := clean(author.Name); name != "" {
			authors = append(authors, name)
		}
	}
	b.Author = strings.Join(authors, ", ")
	if b.Author == "" {
		b.Author = clean(entry.AuthorText)
	}
	return b
}

func yearOf(date string) string {
	date = strings.TrimSpace(date)
	if len(date) >= 4 {
		if year, err := strconv.Atoi(date[:4]); err == nil && year >= 1000 {
			return date[:4]
		}
	}
	return ""
}
func validISBN(s string) bool {
	if len(s) != 13 && len(s) != 10 {
		return false
	}
	for i, c := range s {
		if (c < '0' || c > '9') && !(i == 9 && len(s) == 10 && c == 'X') {
			return false
		}
	}
	return true
}

// 只有目录明确提供了版本编号和确切字节数，过期引用才有机会在原页更新一次。
func (b Book) Refreshable() bool {
	return b.edition != "" && b.listing != "" && b.Bytes > 0 && b.Href != "" && b.acquisition == b.Href
}
func (c *catalog) Refresh(ctx context.Context, b Book) (Book, error) {
	if !b.Refreshable() {
		return Book{}, ErrTarget
	}
	page, err := c.Search(ctx, "", b.listing)
	if err != nil {
		return Book{}, err
	}
	var result Book
	for _, v := range page.Books {
		if v.edition != b.edition || v.Format != b.Format {
			continue
		}
		if result.Href != "" || v.Title != b.Title || v.Author != b.Author || v.Year != b.Year || v.Identifier != b.Identifier || v.Language != b.Language || v.Bytes != b.Bytes || v.Translator != b.Translator {
			return Book{}, ErrContent
		}
		result = v
	}
	if result.Href == "" {
		return Book{}, ErrContent
	}
	return result, nil
}

// Download 仅返回本目录给出的直接获取流。调用方在文件落盘后按签名核实内容，
// 有长度时可提前拒绝超大文件，无长度时多留一个字节用于区分恰好达到上限与超限。
func (c *catalog) Download(ctx context.Context, b Book) (io.ReadCloser, int64, error) {
	if b.Href == "" || b.Href != b.acquisition || !bookfile.Supported(b.Format) {
		return nil, 0, ErrTarget
	}
	u, err := c.resolve(c.root, b.Href)
	if err != nil {
		return nil, 0, err
	}
	resp, err := c.get(ctx, u, "*/*")
	if err == errMissing {
		return nil, 0, ErrUnavailable
	}
	if err != nil {
		return nil, 0, err
	}
	raw := resp.Header.Get("Content-Type")
	// 有些目录统一返回二进制流或 ZIP，最终格式仍以正文校验为准。
	kind := mediaType(raw)
	if resp.ContentLength == 0 || raw != "" && kind != "application/octet-stream" && bookFormat(raw, "book."+b.Format) != b.Format {
		resp.Body.Close()
		return nil, 0, ErrContent
	}
	if etag := resp.Header.Get("ETag"); resp.ContentLength > 0 && resp.ContentLength <= maxDownload &&
		strings.EqualFold(resp.Header.Get("Accept-Ranges"), "bytes") && strongTag.MatchString(etag) && resp.Header.Get("Content-Encoding") == "" {
		return &resumableBook{ctx: ctx, c: c, u: u, resp: resp, total: resp.ContentLength, tag: etag}, resp.ContentLength, nil
	}
	return struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, maxDownload+1), resp.Body}, resp.ContentLength, nil
}

var strongTag = regexp.MustCompile(`^"[!#-~]{1,512}"$`)

// 只恢复在同一请求内中断的流。未拿到强 ETag、字节总数或明确 Range 支持时，不能拼接两个版本。
type resumableBook struct {
	ctx         context.Context
	c           *catalog
	u           *url.URL
	resp        *http.Response
	total, read int64
	tag         string
	retried     bool
}

func (b *resumableBook) Close() error { return b.resp.Body.Close() }
func (b *resumableBook) Read(p []byte) (int, error) {
	n, err := b.resp.Body.Read(p)
	b.read += int64(n)
	if err == nil || b.retried || b.read == 0 || b.read >= b.total || b.ctx.Err() != nil {
		return n, err
	}
	b.retried = true
	b.resp.Body.Close()
	next, e := b.c.getRange(b.ctx, b.u, "*/*", b.read, b.tag)
	if e != nil {
		return n, e
	}
	expected := fmt.Sprintf("bytes %d-%d/%d", b.read, b.total-1, b.total)
	if next.Header.Get("ETag") != b.tag || next.Header.Get("Content-Range") != expected ||
		next.Header.Get("Content-Encoding") != "" || next.ContentLength != b.total-b.read {
		next.Body.Close()
		return n, ErrContent
	}
	b.resp = next
	if n > 0 {
		return n, nil
	}
	return b.resp.Body.Read(p)
}
