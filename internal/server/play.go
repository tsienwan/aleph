package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 播放和阅读。所有接口都只认“库目录下的一个名字”（name）和它里面的“一部分”（part，一集或一话），
// 两者都不能带路径分隔符（只有季文件夹里的一集是“Season 01/文件名”，见 seasons.go）；漫画的某一页必须出现在刚列出来的页面清单里。所以这些接口读不到库以外的东西。

const (
	pagesTTL    = 10 * time.Minute
	maxPage     = 64 << 20 // 一页漫画最多转发多少字节
	maxText     = 16 << 20 // 一本小说最多转发多少字节
	maxProgress = 300      // 最多记多少项的进度
)

var (
	// 浏览器能直接播放的只有一部分格式；其余的照样转发，放不了时界面会说明。
	videoTypes = map[string]string{"mp4": "video/mp4", "m4v": "video/mp4", "webm": "video/webm", "mov": "video/quicktime", "mkv": "video/x-matroska",
		"ts": "video/mp2t", "avi": "video/x-msvideo", "wmv": "video/x-ms-wmv", "flv": "video/x-flv"}
	pageTypes  = map[string]string{"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "webp": "image/webp", "gif": "image/gif", "avif": "image/avif", "bmp": "image/bmp"}
	pageArcExt = set("cbz", "zip", "azw3", "mobi")
	textExt    = set("txt", "md", "epub", "azw3", "mobi")
	kindleExt  = set("azw3", "mobi")
	// PDF 在漫画库和小说库里都能打开：原样转发，由浏览器里的 pdf.js 一页一页画出来（见 doc）
	docExt = set("pdf")
)

var errNotFound = errors.New("没有这一项")

func validName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\\x00")
}

// naturalLess 按“第 2 话排在第 10 话前面”的顺序比较两个名字。
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// target 是库里的一项。
type target struct {
	c      *lumibox.Client
	kind   string
	dir    string // 所在的库目录
	full   string // 在 Lumibox 里的完整路径
	e      lumibox.Entry
	series bool // 下载计划已确定是剧集，即使当前目录里只有第一集。
}

// locate 按类型和名字找出库里的一项；找不到或参数不对时已经写好响应。
func (a *lb) locate(w http.ResponseWriter, r *http.Request, ctx context.Context) (target, bool) {
	q := r.URL.Query()
	t, err := a.lookup(ctx, q.Get("kind"), q.Get("dir"), q.Get("name"))
	if err != nil {
		a.notFoundOrFail(w, err)
		return target{}, false
	}
	return t, true
}

// lookup 按类型、目录和名字找出库里的一项；不在选定的库目录里的一律当作没有。
func (a *lb) lookup(ctx context.Context, kind, dir, name string) (target, error) {
	return a.lookupIn(ctx, a.o.Store.Lumibox(), kind, dir, name)
}

func (a *lb) lookupIn(ctx context.Context, cfg store.Lumibox, kind, dir, name string) (target, error) {
	dir = libDir(cfg.Libraries, kind, dir)
	if cfg.URL == "" || dir == "" || !validName(name) {
		return target{}, errNotFound
	}
	c := lumibox.New(cfg.URL, cfg.Token)
	e, err := a.find(ctx, c, dir, name)
	if err != nil {
		return target{}, err
	}
	return target{c: c, kind: kind, dir: dir, full: path.Join(dir, name), e: e}, nil
}

func (a *lb) notFoundOrFail(w http.ResponseWriter, err error) {
	if writeKindleError(w, err) {
		return
	}
	if errors.Is(err, errNotFound) {
		writeErr(w, http.StatusNotFound, "not_found", "没有这一项。")
		return
	}
	fail(w, err)
}

func (a *lb) find(ctx context.Context, c *lumibox.Client, dir, name string) (lumibox.Entry, error) {
	entries, err := a.list(ctx, c, dir)
	if err != nil {
		return lumibox.Entry{}, err
	}
	for _, e := range entries {
		if e.Name == name {
			return e, nil
		}
	}
	return lumibox.Entry{}, errNotFound
}

// part 是一项里的一部分：一集、一话或者一卷。ID 为空表示这一项本身就是一个文件（或一个装着图片的文件夹）。
// Same 是和前一项同一集、或者同一部电影的另一个版本：接着放下一集时要跳过。
type part struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Same  bool   `json:"same,omitempty"`
}

// parts 列出一项里能打开的部分。
func (a *lb) parts(ctx context.Context, t target) ([]part, error) {
	stem, ext := splitExt(t.e.Name)
	if !t.e.IsDir {
		ok := map[string]bool{"video": videoExt[ext], "comic": pageArcExt[ext] || docExt[ext], "novel": textExt[ext] || docExt[ext]}[t.kind]
		if !ok {
			return []part{}, nil
		}
		return []part{{ID: "", Title: stem}}, nil
	}
	inside, err := a.list(ctx, t.c, t.full)
	if err != nil {
		return nil, err
	}
	out := []part{}
	for _, e := range inside {
		if strings.HasPrefix(e.Name, ".") || strings.HasPrefix(e.Name, seriesMark) {
			continue // seriesMark 开头的编号留给并进来的系列（见 series.go）
		}
		s, x := splitExt(e.Name)
		switch {
		case t.kind == "video" && !e.IsDir && videoExt[x]:
			out = append(out, part{ID: e.Name, Title: s})
		case t.kind == "novel" && !e.IsDir && (textExt[x] || docExt[x]) && !slices.Contains(descNames, strings.ToLower(e.Name)), // 简介.txt 是详情页的简介，不是一章
			t.kind == "comic" && (e.IsDir || pageArcExt[x] || docExt[x]):
			out = append(out, part{ID: e.Name, Title: bookTitle(t.e.Name, e.Name)})
		}
	}
	seasons := false
	if t.kind == "video" {
		list, err := a.seasonParts(ctx, t, inside)
		if err != nil {
			return nil, err
		}
		seasons = len(list) > 0
		out = append(out, list...)
	}
	// 和这个文件夹并排放着、名字以它开头的“第几话”也算它的部分
	if siblings, err := a.list(ctx, t.c, t.dir); err == nil {
		out = append(out, seriesParts(t, siblings)...)
	}
	// 按去掉系列名之后的标题排：“Pepper&Carrot 第06话”和并进来的“第07话”排在一起
	key := func(p part) string {
		return strings.TrimLeft(strings.TrimPrefix(p.Title, t.e.Name), " \t_-·:：.,，")
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ki, kj := key(out[i]), key(out[j]); ki != kj {
			return naturalLess(ki, kj)
		}
		return naturalLess(out[i].ID, out[j].ID)
	})
	if seasons {
		sortEpisodes(t.e.Name, out)
	}
	if t.kind != "video" {
		sortBook(t.kind, t.e.Name, out)
	}
	if t.kind == "video" {
		markVersions(out)
		a.rememberVideoSet(t, out)
	}
	if t.kind == "comic" {
		// 文件夹里直接放着图片：它本身就是一话。旁边有别的话、图又只有一两张的，多半是招募图、说明图：
		// 排到最后，不会一点开就是它，看完最后一话也算看完了。
		self := part{ID: "", Title: t.e.Name}
		switch n := len(loosePages(inside)); {
		case n == 0:
		case n <= fewPages && len(out) > 0:
			self.Same = true
			out = append(out, self)
		default:
			out = append([]part{self}, out...)
		}
	}
	return out, nil
}

// fewPages 是漫画文件夹里直接放着的图最多几张时，不当成正经的一话。
const fewPages = 3

// loosePages 挑出漫画作品的文件夹里直接放着的图片中哪些算页（没有排顺序）。
// poster 是写进来的封面，从来不算；旁边有别的卷或话时，cover、folder、front、封面 也只是封面。
// 全是散图时 cover.jpg 照旧是第一页。一话的文件夹和压缩包里面不看这些：那里叫 poster 的照样是一页。
func loosePages(inside []lumibox.Entry) []string {
	volumes := slices.ContainsFunc(inside, func(e lumibox.Entry) bool {
		_, ext := splitExt(e.Name)
		return !strings.HasPrefix(e.Name, ".") && (e.IsDir || comicExt[ext] || novelExt[ext])
	})
	var out []string
	for _, e := range inside {
		stem, ext := splitExt(e.Name)
		if e.IsDir || !imageExt[ext] || strings.HasPrefix(e.Name, ".") {
			continue
		}
		switch strings.ToLower(stem) {
		case "poster":
			continue
		case "cover", "folder", "front", "封面":
			if volumes {
				continue
			}
		}
		out = append(out, e.Name)
	}
	return out
}

// resolve 找出一部分在 Lumibox 里的路径，以及它是不是文件夹。part 必须是 parts 列得出来的其中一个。
func (a *lb) resolve(ctx context.Context, t target, id string) (full string, isDir bool, err error) {
	if t.kind == "video" && t.e.IsDir && !strings.HasPrefix(id, seriesMark) {
		full, err = a.resolveVideo(ctx, t, id)
		return full, false, err
	}
	list, err := a.parts(ctx, t)
	if err != nil {
		return "", false, err
	}
	for _, p := range list {
		if p.ID != id {
			continue
		}
		if id == "" {
			return t.full, t.e.IsDir, nil
		}
		_, ext := splitExt(id)
		full := path.Join(t.full, id)
		if sib, ok := strings.CutPrefix(id, seriesMark); ok {
			full = path.Join(t.dir, sib)
		}
		return full, t.kind == "comic" && !pageArcExt[ext] && !docExt[ext], nil
	}
	return "", false, errNotFound
}

// item 返回一项的标题、里面的各个部分、上次看到哪里，以及详情页用的封面地址和简介。
func (a *lb) item(w http.ResponseWriter, r *http.Request) {
	t, ok := a.locate(w, r, r.Context())
	if !ok {
		return
	}
	list, err := a.parts(r.Context(), t)
	if err != nil {
		fail(w, err)
		return
	}
	title := t.e.Name
	if !t.e.IsDir {
		title, _ = splitExt(t.e.Name)
	}
	if a.news != nil {
		if err := a.news.Opened(a.followed(t, list)); err != nil {
			log.Printf("记下看过的更新：%v", err)
		}
	}
	st := a.o.Store.Get()
	var prog *store.Progress
	done := false // 整部看完了
	for _, p := range st.Progress {
		if p.Kind == t.kind && p.Dir == t.dir && p.Name == t.e.Name && a.visibleMedia(r.Context(), st.Lumibox, store.MediaPart(p.Dir, p.Name, p.Part)) {
			// 看完了一集就从下一集接着
			if finished(p) {
				q, ok := after(list, p)
				p, done = q, !ok
			}
			prog = &p
			break
		}
	}
	it := Item{ID: t.e.Name, Dir: t.dir, Kind: t.kind, Title: title,
		Cover: "/api/v1/cover?" + url.Values{"kind": {t.kind}, "dir": {t.dir}, "name": {t.e.Name}, "v": {"0"}}.Encode()}
	a.decorate(&it)
	var revision string
	if t.kind == "comic" && t.c.Matches(st.Lumibox.URL, st.Lumibox.Token) {
		revision = comicTitleRevision(&st, t.dir, t.e.Name)
	}
	desc, from, info := a.infoView(t, list)
	if desc == "" {
		desc, from = a.description(r.Context(), t), ""
	}
	view := map[string]any{
		"kind": t.kind, "dir": t.dir, "name": t.e.Name, "title": it.Title, "file_title": title, "parts": list, "progress": prog, "finished": done, "tweak": tweakView(tweakOf(st, t.dir, t.e.Name)),
		"custom_title": it.CustomTitle, "title_revision": revision,
		"cover": it.Cover, "description": desc, "description_source": from, "info": info, "favorite": isFavorite(st, t.kind, t.dir, t.e.Name),
		"added": t.e.Mtime, "size": t.e.Size, "is_dir": t.e.IsDir, "alts": a.altFormats(r.Context(), t),
	}
	// 加密库不创建脱离设备验证和闲置锁的浏览器副本。
	if root, _ := a.folders.knownVault(st.Lumibox.Connection, t.full); root != "" {
		view["protected"] = true
	}
	// 保留用户导入时确认的卷次，即使封面资料里只有作品名或文件名已经改短。
	if !t.e.IsDir {
		if f := indexImportedBooks(&st, t.c, t.kind)[t.dir][t.e.Name]; f != nil && f.Size == t.e.Size && f.Mtime == t.e.Mtime {
			view["book_title"] = f.Title
			if f.Volume != "" {
				view["book_volumes"] = []string{f.Volume}
			}
		}
	}
	writeBig(w, r, view)
}

// 漫画的页由目录内的名字或 Kindle 索引确定。接口只接受页码，不接收路径或字节范围。
type comicPages struct {
	names []string
	book  *kindleIndex
}

func (p comicPages) count() int {
	if p.book != nil {
		return len(p.book.pages)
	}
	return len(p.names)
}

func (p comicPages) version() string {
	if p.book != nil {
		return p.book.pageVersion()
	}
	sum := sha256.Sum256([]byte(strings.Join(p.names, "\n")))
	return hex.EncodeToString(sum[:6])
}

// pageList 列出一话漫画的每一页，按顺序。
func (a *lb) pageList(ctx context.Context, t target, id string) (full string, isDir bool, list comicPages, err error) {
	full, isDir, err = a.resolve(ctx, t, id)
	if err != nil {
		return
	}
	if _, ext := splitExt(full); !isDir && kindleExt[ext] {
		list.book, err = a.indexKindle(ctx, t, full)
		return
	}
	key := "pages\x00" + full
	if v, ok := a.cache.get(key); ok {
		return full, isDir, comicPages{names: v.([]string)}, nil
	}
	pages := []string{}
	if isDir {
		inside, err := a.list(ctx, t.c, full)
		if err != nil {
			return "", false, comicPages{}, err
		}
		if id == "" {
			pages = append(pages, loosePages(inside)...)
		} else {
			for _, e := range inside {
				if _, ext := splitExt(e.Name); !e.IsDir && pageTypes[ext] != "" {
					pages = append(pages, e.Name)
				}
			}
		}
	} else {
		if err := a.acquire(ctx); err != nil {
			return "", false, comicPages{}, err
		}
		entries, err := t.c.Archive(ctx, full)
		a.release()
		if err != nil {
			return "", false, comicPages{}, err
		}
		for _, e := range entries {
			if _, ext := splitExt(e.Path); !e.IsDir && pageTypes[ext] != "" {
				pages = append(pages, e.Path)
			}
		}
	}
	sort.SliceStable(pages, func(i, j int) bool { return naturalLess(pages[i], pages[j]) })
	a.cache.put(key, pages, pagesTTL)
	return full, isDir, comicPages{names: pages}, nil
}

func (a *lb) pages(w http.ResponseWriter, r *http.Request) {
	t, ok := a.locate(w, r, r.Context())
	if !ok {
		return
	}
	if t.kind != "comic" {
		writeErr(w, http.StatusBadRequest, "bad_kind", "只有漫画能按页读。")
		return
	}
	_, _, pages, err := a.pageList(r.Context(), t, r.URL.Query().Get("part"))
	if err != nil {
		a.notFoundOrFail(w, err)
		return
	}
	// 目录按页名、Kindle 按文档版本生成页地址，避免文件变化后仍沿用原来的页码。
	result := map[string]any{"count": pages.count(), "version": pages.version()}
	if pages.book != nil {
		if len(pages.book.chapters) > 0 {
			result["chapters"] = pages.book.chapters
		}
	} else if chapters := namedChapters(pages.names); len(chapters) > 0 {
		result["chapters"] = chapters
	}
	writeJSON(w, http.StatusOK, result)
}

// page 转发一页漫画。n 是页码（从 0 开始），不是路径。
func (a *lb) page(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if !a.beginPreview(ctx) {
		w.WriteHeader(http.StatusGatewayTimeout)
		return
	}
	defer a.endPreview()
	t, ok := a.locate(w, r, ctx)
	if !ok {
		return
	}
	q := r.URL.Query()
	n, perr := strconv.Atoi(q.Get("n"))
	if perr != nil || t.kind != "comic" || n < 0 {
		http.NotFound(w, r)
		return
	}
	full, isDir, pages, err := a.pageList(ctx, t, q.Get("part"))
	if err != nil && writeKindleError(w, err) {
		return
	}
	if err != nil || n >= pages.count() {
		http.NotFound(w, r)
		return
	}
	if book := pages.book; book != nil {
		v := q.Get("v")
		if v != "" && v != book.pageVersion() {
			http.NotFound(w, r)
			return
		}
		data, mime, err := a.kindlePage(ctx, t, book, n)
		if err != nil {
			a.notFoundOrFail(w, err)
			return
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Write(data)
		return
	}
	if err := a.acquire(ctx); err != nil {
		return
	}
	defer a.release()
	res, err := openPage(ctx, t, full, isDir, pages.names[n])
	if err != nil {
		http.Error(w, "取不到这一页", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	if res.ContentLength > maxPage {
		http.Error(w, "这一页太大了", http.StatusRequestEntityTooLarge)
		return
	}
	_, ext := splitExt(pages.names[n])
	h := w.Header()
	h.Set("Content-Type", pageTypes[ext]) // 类型按扩展名定，不信上游说的
	if root, _ := a.folders.knownVault(a.o.Store.Lumibox().Connection, full); root != "" {
		h.Set("Cache-Control", "private, no-store")
	} else {
		h.Set("Cache-Control", "private, max-age=86400")
	}
	if res.ContentLength >= 0 {
		h.Set("Content-Length", strconv.FormatInt(res.ContentLength, 10))
	}
	io.Copy(w, io.LimitReader(res.Body, maxPage))
}

// openPage 从 Lumibox 取一页漫画：文件夹里的一张图，或者压缩包里的一张图。
func openPage(ctx context.Context, t target, full string, isDir bool, name string) (*http.Response, error) {
	if isDir {
		return t.c.Download(ctx, path.Join(full, name), "", "")
	}
	return t.c.ArchiveFile(ctx, full, name)
}

// pageBytes 取出漫画某一页（n 从 0 开始）的图片，给小葵看画面用。
func (a *lb) pageBytes(ctx context.Context, dir, name, part string, n int) (b []byte, mime string, err error) {
	t, err := a.lookup(ctx, "comic", dir, name)
	if err != nil {
		return nil, "", err
	}
	full, isDir, pages, err := a.pageList(ctx, t, part)
	if err != nil {
		return nil, "", err
	}
	if n < 0 || n >= pages.count() {
		return nil, "", errNotFound
	}
	if pages.book != nil {
		return a.kindlePage(ctx, t, pages.book, n)
	}
	if err := a.acquire(ctx); err != nil {
		return nil, "", err
	}
	defer a.release()
	res, err := openPage(ctx, t, full, isDir, pages.names[n])
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	b, err = io.ReadAll(io.LimitReader(res.Body, maxPage+1))
	if err != nil {
		return nil, "", err
	}
	if len(b) > maxPage {
		return nil, "", errors.New("这一页太大了")
	}
	_, ext := splitExt(pages.names[n])
	return b, pageTypes[ext], nil
}

// stream 转发一个视频文件，支持拖动（Range）。
func (a *lb) stream(w http.ResponseWriter, r *http.Request) {
	if ids, ok := r.URL.Query()["play"]; ok {
		key, valid := streamIdentity(w, r, ids)
		if !valid {
			return
		}
		ctx, done, status := a.streams.begin(r.Context(), key)
		switch status {
		case http.StatusGone:
			writeErr(w, status, "not_found", "这次播放已经停止。")
			return
		case http.StatusTooManyRequests:
			writeErr(w, status, "lumibox_busy", "正在读取的视频太多，请稍后再试。")
			return
		}
		defer done()
		// 从路由验证到登记之间也可能刚好退出。登记后的退出由 stopSession 接手。
		if _, valid := a.o.Store.CheckSession(key.session, time.Now().Unix()); !valid {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "请先登录。")
			return
		}
		r = r.WithContext(ctx)
	}
	q := r.URL.Query()
	src, err := a.videoSource(r.Context(), videoRequest{Kind: q.Get("kind"), Dir: q.Get("dir"), Name: q.Get("name"), Part: q.Get("part"), PlaybackKey: q.Get("playback_key")})
	if err != nil {
		http.NotFound(w, r)
		return
	}
	full := src.file
	res, err := src.c.Download(r.Context(), full, r.Header.Get("Range"), r.Header.Get("If-Range"))
	if err != nil {
		var le *lumibox.Error
		if errors.As(err, &le) && le.Status == http.StatusRequestedRangeNotSatisfiable {
			http.Error(w, "超出了文件的范围", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		http.Error(w, "取不到这个视频", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	_, ext := splitExt(full)
	ctype := videoTypes[ext]
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Cache-Control", "private, no-store")
	h.Set("Accept-Ranges", "bytes")
	for _, k := range []string{"Content-Length", "Content-Range", "Last-Modified", "Etag"} {
		if v := res.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	w.WriteHeader(res.StatusCode)
	io.Copy(w, res.Body)
}

// doc 转发一个 PDF，支持按范围取（pdf.js 先取文件尾的目录，翻到哪页取哪段，大文件不用整个下完）。
// 只给 fetch 用：作为附件、带 sandbox，直接在地址栏打开时浏览器不会把它当页面执行。
func (a *lb) doc(w http.ResponseWriter, r *http.Request) {
	t, ok := a.locate(w, r, r.Context())
	if !ok {
		return
	}
	full, _, err := a.resolve(r.Context(), t, r.URL.Query().Get("part"))
	if _, ext := splitExt(full); err != nil || !docExt[ext] || (t.kind != "comic" && t.kind != "novel") {
		http.NotFound(w, r)
		return
	}
	res, err := t.c.Download(r.Context(), full, r.Header.Get("Range"), r.Header.Get("If-Range"))
	if err != nil {
		var le *lumibox.Error
		if errors.As(err, &le) && le.Status == http.StatusRequestedRangeNotSatisfiable {
			http.Error(w, "超出了文件的范围", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		http.Error(w, "取不到这个文件", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	h := w.Header()
	h.Set("Content-Type", "application/pdf")
	h.Set("Content-Disposition", "attachment")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Accept-Ranges", "bytes")
	for _, k := range []string{"Content-Length", "Content-Range", "Last-Modified", "Etag"} {
		if v := res.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	w.WriteHeader(res.StatusCode)
	io.Copy(w, res.Body)
}

// text 转发一本小说的正文，原样的字节；编码由界面去认（UTF-8 或 GB18030）。
func (a *lb) text(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	t, ok := a.locate(w, r, ctx)
	if !ok {
		return
	}
	full, _, err := a.resolve(ctx, t, r.URL.Query().Get("part"))
	if err != nil || t.kind != "novel" {
		writeErr(w, http.StatusNotFound, "not_found", "没有这一项。")
		return
	}
	if _, ext := splitExt(full); ext == "epub" || kindleExt[ext] {
		var s string
		if kindleExt[ext] {
			s, err = a.kindleText(ctx, t, full)
			if err != nil {
				a.notFoundOrFail(w, err)
				return
			}
		} else {
			s, err = a.epubFromLumibox(ctx, t.c, full)
			if err != nil {
				writeErr(w, http.StatusUnprocessableEntity, "bad_epub", "这个 epub 读不出文字（可能加了 DRM，或者文件坏了）。")
				return
			}
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Cache-Control", "private, no-store")
		out, done := gzipBody(w, r)
		defer done()
		io.WriteString(out, s)
		return
	}
	res, err := t.c.Download(ctx, full, "", "")
	if err != nil {
		fail(w, err)
		return
	}
	defer res.Body.Close()
	if res.ContentLength > maxText {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "这本书太大了，暂时打不开。")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "private, no-store")
	out, done := gzipBody(w, r) // 文本压缩后只有原来的三四成
	defer done()
	io.Copy(out, io.LimitReader(res.Body, maxText))
}

// saveProgress 记下一项看到哪里了。
func (a *lb) saveProgress(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind  string  `json:"kind"`
		Dir   string  `json:"dir"`
		Name  string  `json:"name"`
		Part  string  `json:"part"`
		Pos   float64 `json:"pos"`
		Total float64 `json:"total"`
		// 小葵这时候在旁边陪着的话，下面几项告诉她在看什么（见 sunny.go）
		Sunny bool   `json:"sunny"`
		Title string `json:"title"`
		Whole bool   `json:"whole"` // 看完这一集就算看完整部
		Day   string `json:"day"`   // 看的人那边是哪一天，记足迹用
		At    int64  `json:"at"`    // 没网时看的，连上以后补报：当时的时间
	}
	if !readJSON(w, r, &in) {
		return
	}
	bad := func(f float64) bool { return math.IsNaN(f) || math.IsInf(f, 0) || f < 0 }
	dir := libDir(a.o.Store.Lumibox().Libraries, in.Kind, in.Dir)
	if dir == "" || !validName(in.Name) || !validPart(in.Kind, in.Part) ||
		len(in.Name) > 512 || len(in.Part) > 512 || bad(in.Pos) || bad(in.Total) {
		writeErr(w, http.StatusBadRequest, "bad_request", "进度的内容不对。")
		return
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if a.staleMedia(r.Context(), dir, in.Name, in.Part) {
		// 旧页面和离线设备的补报不能重新创建已删除的记录。
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	seen := time.Now()
	now := seen.Unix()
	p := store.Progress{Kind: in.Kind, Dir: dir, Name: in.Name, Part: in.Part, Pos: in.Pos, Total: in.Total, Updated: now}
	if in.At > 0 && in.At < now {
		p.Updated, seen = in.At, time.Unix(in.At, 0)
		// 之后在别的设备上又看过：以那边的为准
		for _, old := range a.o.Store.Get().Progress {
			if old.Kind == p.Kind && old.Dir == p.Dir && old.Name == p.Name && old.Updated > in.At {
				writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
				return
			}
		}
	}
	err := a.o.Store.Update(func(s *store.State) {
		next, put := []store.Progress{}, false
		for _, old := range s.Progress {
			if old.Kind == p.Kind && old.Dir == p.Dir && old.Name == p.Name {
				continue
			}
			if !put && old.Updated <= p.Updated { // 最近看的在前；补报的插到它该在的地方
				next, put = append(next, p), true
			}
			next = append(next, old)
		}
		if !put {
			next = append(next, p)
		}
		s.Progress = next[:min(len(next), maxProgress)]
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	a.foot.step(in.Kind, dir, in.Name, in.Part, in.Day, in.Pos, in.Whole && finished(p), seen)
	if in.Sunny && a.onWatch != nil {
		a.onWatch(in.Kind, workKey(in.Kind, dir, in.Name), clean(in.Title, 80), in.Part, in.Pos, in.Total, in.Whole)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// fraction 把进度折成 0 到 1，给封面上的进度条用；看完了（或还没开始）算 0。
func fraction(p store.Progress) float64 {
	if p.Kind == "comic" {
		// 长篇漫画也要区分第 1 页和第 2 页，不能把开头几十页都算成 2%。
		if p.Total <= 0 || p.Pos <= 0 || finished(p) {
			return 0
		}
		return p.Pos / p.Total
	}
	if p.Total <= 0 {
		return 0.02
	}
	if finished(p) {
		return 0
	}
	return math.Max(p.Pos/p.Total, 0.02)
}

// partTitle 把一集的文件名去掉扩展名，当作“看到哪里”显示；整部就是一个文件时为空。
// 并进系列的一集（name 是系列文件夹）去掉系列名，只留“第07话 The Wish”；季文件夹里的一集只留“S01E07”。
func partTitle(name, id string) string {
	stem, ext := splitExt(id)
	if !videoExt[ext] {
		return bookTitle(name, id)
	}
	if sib, ok := strings.CutPrefix(id, seriesMark); ok {
		return seriesTitle(name, sib, false)
	}
	if dir, _ := splitPart(id); dir != "" {
		return episodeTitle(name, id)
	}
	return stem
}

// recents 按最近看的顺序返回最多 n 项还没看完的内容。
// 同名的几种格式、并进系列的一话算同一项（见 series.go），只留最近看的那一条。
func (a *lb) recents(ctx context.Context, n int) []Item {
	st := a.o.Store.Get()
	out := []Item{}
	client := lumibox.New(st.Lumibox.URL, st.Lumibox.Token)
	visible := a.summaryVisible(ctx, st.Lumibox)
	upNext := a.upNext(ctx, client, st, "")
	groups, seen := map[[2]string]grouping{}, map[[3]string]bool{}
	for i, p := range st.Progress {
		if len(out) == n {
			break
		}
		q, next := upNext[i]
		if next {
			p = q
		}
		f := fraction(p)
		if next {
			f = 0
		}
		if !a.visibleMedia(ctx, st.Lumibox, path.Join(p.Dir, p.Name)) || !a.visibleMedia(ctx, st.Lumibox, store.MediaPart(p.Dir, p.Name, p.Part)) || p.Hidden || (f == 0 && !next) || !st.Lumibox.Libraries.Has(p.Kind, p.Dir) {
			continue
		}
		gk := [2]string{p.Kind, p.Dir}
		g, ok := groups[gk]
		if !ok {
			g = a.groupOf(ctx, client, p.Kind, p.Dir)
			groups[gk] = g
		}
		if !visible(p.Dir, p.Name) {
			continue
		}
		owner, _ := g.owner(p.Name, p.Part)
		if k := [3]string{p.Kind, p.Dir, owner}; seen[k] {
			continue
		} else {
			seen[k] = true
		}
		title := p.Name
		if stem, ext := splitExt(p.Name); videoExt[ext] || comicExt[ext] || novelExt[ext] {
			title = stem
		}
		it := Item{ID: p.Name, Dir: p.Dir, Kind: p.Kind, Title: title, Subtitle: partTitle(p.Name, p.Part), Progress: f, Next: next, Favorite: isFavorite(st, p.Kind, p.Dir, p.Name),
			Cover: "/api/v1/cover?" + url.Values{"kind": {p.Kind}, "dir": {p.Dir}, "name": {p.Name}, "v": {"0"}}.Encode()}
		a.decorate(&it)
		out = append(out, it)
	}
	return out
}
