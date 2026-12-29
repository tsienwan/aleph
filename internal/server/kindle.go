package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/kindle"
	"github.com/tsienwan/aleph/internal/lumibox"
)

var (
	errKindle      = errors.New("无法读取这本 Kindle 书。文件可能损坏或格式暂不支持。")
	errKindleRange = errors.New("网盘没有返回所需的文件片段。请重新打开书籍，若仍失败，请检查网盘是否支持分段读取。")
	errKindleShort = fmt.Errorf("片段传输中断：%w", errKindleRange)
)

func writeKindleError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, kindle.ErrEncrypted):
		writeErr(w, http.StatusUnprocessableEntity, "kindle_encrypted", "这本书已加密，请用授权阅读器打开。")
	case errors.Is(err, kindle.ErrCompression):
		writeErr(w, http.StatusUnprocessableEntity, "kindle_compression", "无法解压这本 Kindle 书。压缩字典可能损坏，或解压后的正文超过 16 MiB。")
	case errors.Is(err, kindle.ErrHybrid):
		writeErr(w, http.StatusUnprocessableEntity, "kindle_hybrid", "暂不支持同时包含 MOBI 和 KF8 的双格式图书。")
	case errors.Is(err, errKindleRange):
		writeErr(w, http.StatusUnprocessableEntity, "kindle_range", errKindleRange.Error())
	case errors.Is(err, errKindle), errors.Is(err, kindle.ErrInvalid), errors.Is(err, kindle.ErrUnsupported):
		writeErr(w, http.StatusUnprocessableEntity, "bad_kindle", errKindle.Error())
	default:
		return false
	}
	return true
}

// 文件路径只能来自 resolve 或 resolveCover。连接编号在更换账号、令牌或网盘时都会变化。
type kindleFile struct {
	full, connection, version, etag string
	size                            int64
	mtime                           int64
}

type kindleIndex struct {
	kindleFile
	pages    []kindle.Page
	chapters []kindle.Chapter
}

type kindleBuilds struct {
	mu sync.Mutex
	m  map[string]*kindleBuild
}

type kindleBuild struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	index   *kindleIndex
	data    []byte
	mime    string
	err     error
}

func (b *kindleIndex) pageVersion() string {
	return jobID(b.version + "\x00" + b.etag)
}

func (a *lb) kindleFile(ctx context.Context, t target, full string) (kindleFile, error) {
	cfg := a.o.Store.Lumibox()
	if cfg.Connection == "" || !t.c.Matches(cfg.URL, cfg.Token) || !cfg.Libraries.Has(t.kind, t.dir) ||
		!inDriveScope(cfg, full) || path.Dir(full) != t.dir && path.Dir(full) != t.full {
		return kindleFile{}, errNotFound
	}
	e := t.e
	if full != t.full {
		var err error
		e, err = a.find(ctx, t.c, path.Dir(full), path.Base(full))
		if err != nil {
			return kindleFile{}, err
		}
	}
	if e.IsDir || e.Size <= 0 || e.Size >= 1<<32 {
		return kindleFile{}, errKindle
	}
	id := jobID("kindle\x00" + cfg.Connection + "\x00" + full + "\x00" + version(e))
	return kindleFile{full: full, connection: cfg.Connection, size: e.Size, mtime: e.Mtime, version: id}, nil
}

// 索引、正文和翻页共用两个名额。每次只在读网盘时占用一个上游名额，正文解码不阻塞目录和搜索。
func (a *lb) readKindle(ctx context.Context, t target, f *kindleFile, fn func(*kindleReader) error) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	select {
	case a.bookReads <- struct{}{}:
		defer func() { <-a.bookReads }()
	case <-ctx.Done():
		return ctx.Err()
	}
	r := &kindleReader{ctx: ctx, a: a, t: t, f: f}
	err := fn(r)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !f.current(a, t) {
		return errNotFound
	}
	return err
}

// 解析器顺序读取记录表、卷头和正文。小块合并到一个窗口，大块直接读到调用方提供的缓冲中。
// 不按图像条数发请求，也不把整本书或图片存进索引。
type kindleReader struct {
	ctx             context.Context
	a               *lb
	t               target
	f               *kindleFile
	start           int64
	window          []byte
	requests, bytes int
}

func (f kindleFile) current(a *lb, t target) bool {
	cfg := a.o.Store.Lumibox()
	return cfg.Connection == f.connection && t.c.Matches(cfg.URL, cfg.Token) &&
		cfg.Libraries.Has(t.kind, t.dir) && inDriveScope(cfg, f.full)
}

func (r *kindleReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off > r.f.size || int64(len(p)) > r.f.size-off {
		return 0, io.EOF
	}
	n := 0
	if i := off - r.start; i >= 0 && i < int64(len(r.window)) {
		n = copy(p, r.window[i:])
		p, off = p[n:], off+int64(n)
	}
	if len(p) == 0 {
		return n, nil
	}
	size := int(min(max(int64(len(p)), 64<<10), r.f.size-off))
	if r.requests >= 12 || size > (20<<20)-r.bytes {
		return n, errKindle
	}
	r.requests++
	r.bytes += size
	buf := p
	if size > len(p) {
		buf = make([]byte, size)
	}
	if err := r.readRange(buf, off); err != nil {
		return n, err
	}
	if size > len(p) {
		r.start, r.window = off, buf
		copy(p, buf)
	}
	return n + len(p), nil
}

func (r *kindleReader) readRange(buf []byte, off int64) error {
	if !r.f.current(r.a, r.t) || len(buf) == 0 || off < 0 || off >= r.f.size || int64(len(buf)) > r.f.size-off {
		return errKindle
	}
	if err := r.a.acquire(r.ctx); err != nil {
		return err
	}
	defer r.a.release()
	bounds := fmt.Sprintf("%d-%d", off, off+int64(len(buf))-1)
	res, err := r.t.c.Download(r.ctx, r.f.full, "bytes="+bounds, r.f.etag)
	if err != nil {
		var le *lumibox.Error
		if errors.As(err, &le) && le.Status == http.StatusRequestedRangeNotSatisfiable {
			return errKindleRange
		}
		return err
	}
	defer res.Body.Close()
	// 强标签不再匹配时立即丢弃旧索引。即使网盘没有修改时间，也能在重新打开时刷新。
	tag := res.Header.Get("ETag")
	if r.f.etag != "" && r.f.etag != tag {
		r.a.bookIndexes.drop(r.f.version)
		return errKindleRange
	}
	// 不能在网盘忽略 Range 时从头下载整本。仅在本来就请求整个小文件时接受 200。
	switch res.StatusCode {
	case http.StatusPartialContent:
		if res.Header.Get("Content-Range") != fmt.Sprintf("bytes %s/%d", bounds, r.f.size) {
			return errKindleRange
		}
	case http.StatusOK:
		if off != 0 || int64(len(buf)) != r.f.size {
			return errKindleRange
		}
	default:
		return errKindleRange
	}
	if res.ContentLength >= 0 && res.ContentLength != int64(len(buf)) {
		return errKindleRange
	}
	// 弱标签不能用作 If-Range。
	if strings.HasPrefix(tag, `"`) && strings.HasSuffix(tag, `"`) && len(tag) <= 256 {
		r.f.etag = tag
	}
	if _, err = io.ReadFull(res.Body, buf); err != nil {
		return errKindleShort
	}
	return nil
}

func (a *lb) indexKindle(ctx context.Context, t target, full string) (*kindleIndex, error) {
	f, err := a.kindleFile(ctx, t, full)
	if err != nil {
		return nil, err
	}
	return a.indexKindleFile(ctx, t, f)
}

func (a *lb) indexKindleFile(ctx context.Context, t target, f kindleFile) (*kindleIndex, error) {
	b, err := a.sharedKindle(ctx, t, f, nil)
	if err != nil {
		return nil, err
	}
	return b.index, nil
}

func (a *lb) kindlePage(ctx context.Context, t target, idx *kindleIndex, n int) ([]byte, string, error) {
	p := idx.pages[n]
	if p.Size <= 0 || p.Size > 32<<20 {
		return nil, "", errKindle
	}
	b, err := a.sharedKindle(ctx, t, idx.kindleFile, &p)
	if err != nil {
		return nil, "", err
	}
	return b.data, b.mime, nil
}

// 预读、翻页和封面可能同时请求同一页。只合并进行中的相同读取，不缓存图片。
// 每个等待者单独检查授权；最后一人取消时立即摘掉任务，之后的同页请求可以独立重试。
func (a *lb) sharedKindle(ctx context.Context, t target, f kindleFile, page *kindle.Page) (*kindleBuild, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !f.current(a, t) {
		return nil, errNotFound
	}
	key := f.version
	if page != nil {
		key = fmt.Sprintf("%s:%d:%d:%s", f.version, page.Offset, page.Size, f.etag)
	}
	// 检查索引缓存和登记任务要在同一把锁内。
	builds := &a.bookBuilds
	builds.mu.Lock()
	if page == nil {
		if v, ok := a.bookIndexes.get(key); ok {
			builds.mu.Unlock()
			return &kindleBuild{index: v.(*kindleIndex)}, nil
		}
	}
	b := builds.m[key]
	if b == nil {
		if builds.m == nil {
			builds.m = map[string]*kindleBuild{}
		}
		// 首个请求可能只是短暂显示的封面。共用任务由 readKindle 限时，最后一人离开时提前取消。
		work, cancel := context.WithCancel(context.WithoutCancel(ctx))
		b = &kindleBuild{done: make(chan struct{}), cancel: cancel}
		builds.m[key] = b
		go a.runKindle(work, t, f, key, page, b)
	}
	b.waiters++
	builds.mu.Unlock()

	select {
	case <-ctx.Done():
		builds.mu.Lock()
		b.waiters--
		last := b.waiters == 0 && builds.m[key] == b
		if last {
			delete(builds.m, key)
			b.cancel()
		}
		builds.mu.Unlock()
		if last {
			<-b.done // 返回前释放网盘读取名额，新请求可以独立重试
		}
		return nil, ctx.Err()
	case <-b.done:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !f.current(a, t) {
			return nil, errNotFound
		}
		return b, b.err
	}
}

func (a *lb) runKindle(ctx context.Context, t target, f kindleFile, key string, page *kindle.Page, b *kindleBuild) {
	defer b.cancel()
	b.err = a.readKindle(ctx, t, &f, func(r *kindleReader) error {
		if page != nil {
			b.data = make([]byte, page.Size)
			if err := r.readPage(b.data, page.Offset); err != nil {
				return err
			}
			if b.mime = imageType(b.data); b.mime == "" {
				return errKindle
			}
			return nil
		}
		pages, chapters, err := kindle.Comic(r, f.size)
		if err != nil {
			return err
		}
		if len(pages) == 0 {
			return errKindle
		}
		b.index = &kindleIndex{kindleFile: f, pages: pages, chapters: chapters}
		return nil
	})
	builds := &a.bookBuilds
	builds.mu.Lock()
	defer builds.mu.Unlock()
	defer close(b.done)
	if builds.m[key] != b {
		return // 所有请求均已取消，不能覆盖新任务的索引
	}
	delete(builds.m, key)
	if b.err == nil && b.index != nil {
		ttl := pagesTTL
		if f.mtime == 0 && f.etag == "" {
			ttl = listTTL
		}
		a.bookIndexes.putLimit(f.version, b.index, ttl, 16)
	}
}

// 仅传输中断和临时网关错误可重读一次。不能拼接两次响应，不能放宽版本、范围或授权检查。
func (r *kindleReader) readPage(buf []byte, off int64) error {
	err := r.readRange(buf, off)
	if err == nil || r.ctx.Err() != nil || err == errKindle || err == errKindleRange {
		return err
	}
	var le *lumibox.Error
	if errors.As(err, &le) && le.Status != http.StatusBadGateway && le.Status != http.StatusServiceUnavailable && le.Status != http.StatusGatewayTimeout {
		return err
	}
	select {
	case <-r.ctx.Done():
		return r.ctx.Err()
	case <-time.After(100 * time.Millisecond):
		return r.readRange(buf, off)
	}
}

// 只在书架请求封面且没有现成封面时取漫画第一页。封面仅存在 Aleph 的缩略图缓存中。
// 修改时间未知的文件不长期缓存，连接或授权改变后也不能用上一个账号的图片。
func (a *lb) kindleCover(ctx context.Context, c *lumibox.Client, dir string, e lumibox.Entry, full, connection string) ([]byte, string, error) {
	t := target{c: c, kind: "comic", dir: dir, full: path.Join(dir, e.Name), e: e}
	f, err := a.kindleFile(ctx, t, full)
	if err != nil || f.connection != connection {
		return nil, "", errNoCover
	}
	var saved string
	if f.mtime > 0 {
		saved = a.art.key("kindle\x00"+connection, full, f.version)
		if data, mime, ok := a.art.get(saved); ok && f.current(a, t) {
			return data, mime, nil
		}
	}
	idx, err := a.indexKindleFile(ctx, t, f)
	if err != nil || idx.pages[0].Size > maxCover {
		return nil, "", errNoCover
	}
	data, mime, err := a.kindlePage(ctx, t, idx, 0)
	if err != nil {
		return nil, "", errNoCover
	}
	data, mime = a.art.put(ctx, saved, data, mime, a.rx.ffmpeg)
	if !f.current(a, t) || ctx.Err() != nil {
		return nil, "", errNoCover
	}
	return data, mime, nil
}

func (a *lb) kindleText(ctx context.Context, t target, full string) (string, error) {
	f, err := a.kindleFile(ctx, t, full)
	if err != nil {
		return "", err
	}
	var text string
	err = a.readKindle(ctx, t, &f, func(r *kindleReader) error {
		var err error
		text, err = kindle.Text(r, f.size)
		return err
	})
	if err != nil {
		return "", err
	}
	return text, nil
}
