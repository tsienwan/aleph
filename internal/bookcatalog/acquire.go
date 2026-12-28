package bookcatalog

import (
	"context"
	"fmt"
	"io"
	"path"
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
	b := Book{Title: clean(entry.Title), Language: clean(entry.Language)}
	for _, date := range []string{entry.Issued, entry.Published} {
		date = strings.TrimSpace(date)
		if len(date) >= 4 {
			if year, err := strconv.Atoi(date[:4]); err == nil && year >= 1000 {
				b.Year = date[:4]
				break
			}
		}
	}
	var authors []string
	for _, author := range entry.Authors {
		if name := clean(author.Name); name != "" {
			authors = append(authors, name)
		}
	}
	b.Author = strings.Join(authors, ", ")
	return b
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
	return struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, maxDownload+1), resp.Body}, resp.ContentLength, nil
}
