package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"unicode"

	"github.com/tsienwan/aleph/internal/lumibox"
)

// epub 只取文字：按书脊（spine）的顺序读出每一章，把 XHTML 变成纯文本，段落之间空一行。
// 书里的样式、脚本、图片一概不用，界面照旧按纯文本显示，所以书里的内容不会在页面上执行任何东西。

const (
	maxEpubPart     = 4 << 20 // 一章 XHTML 最多读多少字节
	maxEpubChapters = 2000
	maxEpubWhole    = 32 << 20 // 不超过这么大的书整本取回来解压
	maxEpubTotal    = 64 << 20 // 解开的章节加起来最多这么多，免得很小的压缩包解出没完没了的内容
)

var errBadEpub = errors.New("这个 epub 读不出来")

// readInner 读压缩包里的一个文件。
type readInner func(inner string) ([]byte, error)

// epubText 把一本 epub 变成纯文本。章节之间用空行隔开，每章的标题（h1–h3）单独成行。
func epubText(ctx context.Context, read readInner, limit int) (string, error) {
	container, err := read("META-INF/container.xml")
	if err != nil {
		return "", errBadEpub
	}
	var c struct {
		Rootfiles []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if xml.Unmarshal(container, &c) != nil || len(c.Rootfiles) == 0 || c.Rootfiles[0].Path == "" {
		return "", errBadEpub
	}
	opfPath := c.Rootfiles[0].Path
	opf, err := read(opfPath)
	if err != nil {
		return "", errBadEpub
	}
	var pkg struct {
		Items []struct {
			ID   string `xml:"id,attr"`
			Href string `xml:"href,attr"`
			Type string `xml:"media-type,attr"`
		} `xml:"manifest>item"`
		Spine []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"spine>itemref"`
	}
	if xml.Unmarshal(opf, &pkg) != nil || len(pkg.Spine) == 0 {
		return "", errBadEpub
	}
	hrefs := map[string]string{}
	for _, it := range pkg.Items {
		if strings.Contains(it.Type, "html") {
			hrefs[it.ID] = it.Href
		}
	}
	base := path.Dir(opfPath)
	var out strings.Builder
	total := 0
	for i, ref := range pkg.Spine {
		if i >= maxEpubChapters || out.Len() >= limit || total >= maxEpubTotal {
			break
		}
		if err := ctx.Err(); err != nil {
			return "", err // 页面已经关掉了，不接着解
		}
		href, ok := hrefs[ref.IDRef]
		if !ok {
			continue
		}
		if u, err := url.PathUnescape(strings.SplitN(href, "#", 2)[0]); err == nil {
			href = u
		}
		inner := path.Clean(path.Join(base, href))
		if inner == ".." || strings.HasPrefix(inner, "../") {
			continue
		}
		b, err := read(inner)
		if err != nil {
			continue // 坏掉的一章跳过，不影响整本
		}
		total += len(b)
		text := htmlText(b)
		if text == "" {
			continue
		}
		if out.Len() > 0 {
			out.WriteString("\n\n")
		}
		out.WriteString(text)
	}
	if out.Len() == 0 {
		return "", errBadEpub
	}
	s := out.String()
	if len(s) > limit {
		s = strings.ToValidUTF8(s[:limit], "")
	}
	return s, nil
}

var (
	blockTags = set("p", "div", "br", "h1", "h2", "h3", "h4", "h5", "h6", "li", "tr", "section", "article", "blockquote", "pre", "hr", "dt", "dd", "figcaption", "table")
	skipTags  = set("head", "script", "style", "title", "svg", "math", "nav")
)

// htmlText 把一章 XHTML 变成纯文本：块级元素各占一段，段落之间空一行，连续的空白合成一个。
func htmlText(b []byte) string {
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity
	var paras []string
	var cur strings.Builder
	skip := 0
	flush := func() {
		s := strings.Join(strings.FieldsFunc(cur.String(), func(r rune) bool { return unicode.IsSpace(r) && r != '\u3000' }), " ")
		s = strings.Trim(s, " ") // 中文段首的全角空格是缩进，留着
		if strings.TrimSpace(s) != "" {
			paras = append(paras, s)
		}
		cur.Reset()
	}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			break // 后面坏了就用已经读出来的部分
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if skipTags[name] {
				skip++
			} else if blockTags[name] {
				flush()
			}
		case xml.EndElement:
			name := strings.ToLower(t.Name.Local)
			if skipTags[name] {
				if skip > 0 {
					skip--
				}
			} else if blockTags[name] {
				flush()
			}
		case xml.CharData:
			if skip == 0 {
				cur.Write(t)
			}
		}
	}
	flush()
	return strings.Join(paras, "\n\n")
}

// epubFromLumibox 解析 Lumibox 里的一本 epub。不大的书整本取回来在本地解压：
// 一本书常有几十上百章，逐章向 Lumibox 要，网盘在远处时每一章都要等一个来回，整本要十几秒。
// 太大的书才逐章要，免得整本放进内存。
func (a *lb) epubFromLumibox(ctx context.Context, c *lumibox.Client, file string) (string, error) {
	if read, ok := a.epubWhole(ctx, c, file); ok {
		return epubText(ctx, read, maxText)
	}
	read := func(inner string) ([]byte, error) {
		if err := a.acquire(ctx); err != nil {
			return nil, err
		}
		defer a.release()
		res, err := c.ArchiveFile(ctx, file, inner)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		return io.ReadAll(io.LimitReader(res.Body, maxEpubPart))
	}
	return epubText(ctx, read, maxText)
}

// epubWhole 把整本 epub 取回来，返回在内存里读包内文件的函数；书太大、大小不明或取不到时返回 false。
func (a *lb) epubWhole(ctx context.Context, c *lumibox.Client, file string) (readInner, bool) {
	if err := a.acquire(ctx); err != nil {
		return nil, false
	}
	defer a.release()
	res, err := c.Download(ctx, file, "", "")
	if err != nil {
		return nil, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength <= 0 || res.ContentLength > maxEpubWhole {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxEpubWhole+1))
	if err != nil || int64(len(b)) != res.ContentLength {
		return nil, false
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, false
	}
	files := make(map[string]*zip.File, len(z.File))
	for _, f := range z.File {
		files[f.Name] = f
	}
	return func(inner string) ([]byte, error) {
		f, ok := files[inner]
		if !ok {
			return nil, errBadEpub
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, maxEpubPart))
	}, true
}
