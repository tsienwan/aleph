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
		return errKindleRange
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
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !f.current(a, t) {
		return nil, errNotFound
	}
	// 按连接、完整路径、文件大小与修改时间合并。检查缓存和登记任务要在同一把锁内。
	builds := &a.bookBuilds
	builds.mu.Lock()
	if v, ok := a.bookIndexes.get(f.version); ok {
		builds.mu.Unlock()
		return v.(*kindleIndex), nil
	}
	b := builds.m[f.version]
	if b == nil {
		if builds.m == nil {
			builds.m = map[string]*kindleBuild{}
		}
		// 首个请求可能只是短暂显示的封面。共用任务由 readKindle 限时，最后一人离开时提前取消。
		work, cancel := context.WithCancel(context.WithoutCancel(ctx))
		b = &kindleBuild{done: make(chan struct{}), cancel: cancel}
		builds.m[f.version] = b
		go a.buildKindleIndex(work, t, f, b)
	}
	b.waiters++
	builds.mu.Unlock()

	select {
	case <-ctx.Done():
		builds.mu.Lock()
		b.waiters--
		last := b.waiters == 0 && builds.m[f.version] == b
		if last {
			delete(builds.m, f.version)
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
		return b.index, b.err
	}
}

func (a *lb) buildKindleIndex(ctx context.Context, t target, f kindleFile, b *kindleBuild) {
	defer b.cancel()
	var pages []kindle.Page
	var chapters []kindle.Chapter
	err := a.readKindle(ctx, t, &f, func(r *kindleReader) error {
		var err error
		pages, chapters, err = kindle.Comic(r, f.size)
		return err
	})
	if err == nil && len(pages) == 0 {
		err = errKindle
	}
	builds := &a.bookBuilds
	builds.mu.Lock()
	defer builds.mu.Unlock()
	defer close(b.done)
	if builds.m[f.version] != b {
		return // 所有请求均已取消，不能覆盖新任务的索引
	}
	delete(builds.m, f.version)
	b.err = err
	if err == nil {
		b.index = &kindleIndex{kindleFile: f, pages: pages, chapters: chapters}
		ttl := pagesTTL
		if f.mtime == 0 && f.etag == "" {
			ttl = listTTL
		}
		a.bookIndexes.putLimit(f.version, b.index, ttl, 16)
	}
}

func (a *lb) kindlePage(ctx context.Context, t target, b *kindleIndex, n int) ([]byte, string, error) {
	p := b.pages[n]
	if p.Size <= 0 || p.Size > 32<<20 {
		return nil, "", errKindle
	}
	f := b.kindleFile // 缓存只读，各页并发获取时不修改共享的 ETag
	var data []byte
	err := a.readKindle(ctx, t, &f, func(r *kindleReader) error {
		data = make([]byte, p.Size)
		return r.readRange(data, p.Offset)
	})
	if err != nil {
		return nil, "", err
	}
	if mime := imageType(data); mime != "" {
		return data, mime, nil
	}
	return nil, "", errKindle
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
