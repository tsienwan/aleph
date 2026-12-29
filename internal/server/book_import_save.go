package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

type checkedBook struct {
	file                           *os.File
	size                           int64
	digest                         string
	drive, source, revision        string
	dir, name, kind, title, volume string
	original                       string
	entry                          lumibox.Entry
	current                        func() bool
}

type savedBook struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Dir    string `json:"dir"`
	Size   int64  `json:"size"`
	Reused bool   `json:"reused"`
}

func bookEntry(ctx context.Context, w http.ResponseWriter, c *lumibox.Client, file string) (lumibox.Entry, bool) {
	listing, err := c.FreshDir(ctx, path.Dir(file))
	if err != nil {
		bookDriveError(w, err)
		return lumibox.Entry{}, false
	}
	for _, e := range listing.Items {
		if !e.IsDir && e.Name == path.Base(file) {
			return e, true
		}
	}
	importChanged(w)
	return lumibox.Entry{}, false
}

func previouslyImported(st store.State, dir, name string) bool {
	return slices.ContainsFunc(st.BookImports.Files, func(f store.ImportedBook) bool {
		return f.Drive == st.Lumibox.Connection && path.Dir(f.Path) == dir && strings.EqualFold(path.Base(f.Path), name)
	})
}

// 预览不暴露其他账号的记录。摘要相同只是线索，先核实当前令牌仍能读到原目录。
func findImported(ctx context.Context, c *lumibox.Client, st store.State, d *bookDraft) string {
	for _, f := range slices.Backward(st.BookImports.Files) {
		if f.Source != d.connection.source || f.Revision != d.connection.revision || f.Drive != d.connection.drive || f.Digest != d.digest ||
			f.Size != d.size || !importPath(st.Lumibox, path.Dir(f.Path)) {
			continue
		}
		listing, err := c.FreshDir(ctx, path.Dir(f.Path))
		if err == nil && slices.ContainsFunc(listing.Items, func(e lumibox.Entry) bool {
			return !e.IsDir && e.Name == path.Base(f.Path) && e.Size == f.Size && e.Mtime == f.Mtime
		}) {
			return f.Path
		}
		break
	}
	return ""
}

func digestBook(r io.Reader, size int64) (string, error) {
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(r, size+1))
	if err != nil {
		return "", err
	}
	if n != size {
		return "", io.ErrUnexpectedEOF
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (book checkedBook) matches(st store.State, c *lumibox.Client, write bool) bool {
	cfg := st.Lumibox
	return (importConnection{book.drive, book.source, book.revision}).matches(st) &&
		c.Matches(cfg.URL, cfg.Token) && importPath(cfg, book.dir) && (!write || !cfg.ReadOnly) &&
		(book.original == "" || importPath(cfg, path.Dir(book.original)))
}

func (book checkedBook) sameFile(ctx context.Context, c *lumibox.Client, e lumibox.Entry) (bool, error) {
	if e.IsDir || e.Size != book.size {
		return false, nil
	}
	res, err := c.Download(ctx, path.Join(book.dir, e.Name), "", "")
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	digest, err := digestBook(res.Body, book.size)
	return digest == book.digest, err
}

// 只在用户选定的目录查重。不借用其他目录的权限，也不为了比较而遍历整座网盘。
func (book checkedBook) existing(st store.State, listing lumibox.Listing) (lumibox.Entry, bool) {
	var duplicate string
	for _, f := range slices.Backward(st.BookImports.Files) {
		if f.Drive == book.drive && f.Size == book.size && f.Digest == book.digest && path.Dir(f.Path) == book.dir &&
			strings.EqualFold(path.Ext(f.Path), path.Ext(book.name)) {
			duplicate = path.Base(f.Path)
			break
		}
	}
	var known lumibox.Entry
	for _, e := range listing.Items {
		if strings.EqualFold(e.Name, book.name) {
			return e, true
		}
		if e.Name == duplicate && validName(e.Name) && !e.IsDir && e.Size == book.size {
			known = e
		}
	}
	return known, false
}

// 来源下载与手动导入共用卷次识别。保存名仍用确认过的值，已有的手动标签不重算。
func (book *checkedBook) recognizeDownload(libs store.Libraries) {
	if book.kind != "" {
		return
	}
	_, ext := splitExt(book.name)
	book.kind = "novel"
	if libs.Has("comic", book.dir) || comicExt[ext] && !novelExt[ext] {
		book.kind = "comic"
	}
	var detected string
	if ext == "azw3" || ext == "mobi" {
		p := describeImport(book.name, &bookDraft{file: book.file, size: book.size, format: ext})
		if !libs.Has("novel", book.dir) && p.Kind == "comic" {
			book.kind = "comic"
		}
		if p.Kind == "comic" && book.kind == "comic" {
			detected = p.Volume
		}
	}
	title, volume := importLabels(book.name, book.kind)
	if book.volume == "" {
		if detected != "" {
			volume = detected
		}
		if volume == "" && book.title != "" {
			_, volume = importLabels(book.title+"."+ext, book.kind)
		}
		book.volume = volume
	}
	if book.title == "" || book.kind == "comic" && title != "" {
		book.title = title
	}
}

// 同一网盘的同名文件或同一目录的相同内容一次只允许一个提交。其他文件和阅读请求不受影响。
var bookCommits sync.Map

// 保存前重查权限和同名文件，写入后重读目录。文件名冲突时拒绝覆盖，保留草稿供用户改名重试。
func (a *lb) saveCheckedBook(ctx context.Context, w http.ResponseWriter, c *lumibox.Client, book checkedBook) (savedBook, bool) {
	var zero savedBook
	st := a.o.Store.Get()
	if !book.current() || !book.matches(st, c, false) {
		importExpired(w)
		return zero, false
	}
	book.recognizeDownload(st.Lumibox.Libraries)
	if book.digest == "" {
		var err error
		book.digest, err = digestBook(io.NewSectionReader(book.file, 0, book.size), book.size)
		if err != nil {
			writeErr(w, 500, "save_failed", "文件校验失败。")
			return zero, false
		}
	}
	key := struct {
		owner              *lb
		drive, dir, digest string
	}{a, book.drive, book.dir, book.digest}
	if _, busy := bookCommits.LoadOrStore(key, true); busy {
		bookBusy(w)
		return zero, false
	}
	defer bookCommits.Delete(key)
	nameKey := struct {
		owner       *lb
		drive, file string
	}{a, book.drive, strings.ToLower(path.Join(book.dir, book.name))}
	if _, busy := bookCommits.LoadOrStore(nameKey, true); busy {
		bookBusy(w)
		return zero, false
	}
	defer bookCommits.Delete(nameKey)

	if book.original != "" {
		entry, ok := bookEntry(ctx, w, c, book.original)
		if !ok {
			return zero, false
		}
		if entry != book.entry {
			importChanged(w)
			return zero, false
		}
	}
	listing, err := c.FreshDir(ctx, book.dir)
	if err != nil {
		bookDriveError(w, err)
		return zero, false
	}
	st = a.o.Store.Get()
	if !book.current() || !book.matches(st, c, false) {
		importExpired(w)
		return zero, false
	}
	existing, taken := book.existing(st, listing)
	reused := false
	if existing.Name != "" {
		reused, err = book.sameFile(ctx, c, existing)
		if err != nil {
			bookDriveError(w, err)
			return zero, false
		}
		if reused {
			book.name = existing.Name
		} else if taken {
			writeErr(w, 409, "lumibox_conflict", "这里已经有同名的文件或文件夹了。")
			return zero, false
		}
	}
	file := path.Join(book.dir, book.name)
	if !reused {
		if !listing.Write || listing.Perms != nil && !slices.Contains(listing.Perms, "write") ||
			!book.matches(a.o.Store.Get(), c, true) {
			importForbidden(w)
			return zero, false
		}
		if !book.current() {
			importExpired(w)
			return zero, false
		}
		if err := c.Upload(ctx, book.dir, book.name, io.NewSectionReader(book.file, 0, book.size), book.size); err != nil {
			if code, msg := lumiErr(err); code == "lumibox_conflict" {
				writeErr(w, http.StatusConflict, code, msg)
			} else {
				bookDriveError(w, err)
			}
			return zero, false
		}
		a.cache.reset()
	}
	if !book.current() {
		importExpired(w)
		return zero, false
	}
	entry, ok := bookEntry(ctx, w, c, file)
	if !ok {
		return zero, false
	}
	if entry.Size != book.size || reused && entry != existing {
		importChanged(w)
		return zero, false
	}
	if !book.current() {
		importExpired(w)
		return zero, false
	}

	f := store.ImportedBook{
		Drive: book.drive, Source: book.source, Revision: book.revision, Path: file,
		Title: book.title, Volume: book.volume, Kind: book.kind,
		Digest: book.digest, Size: book.size, Mtime: entry.Mtime,
		Original: book.original, Modified: book.entry.Mtime,
	}
	changed := errors.New("图书连接已更改")
	if err := a.o.Store.UpdateChecked(func(state *store.State) error {
		if !book.matches(*state, c, !reused) {
			return changed
		}
		state.RememberBook(f)
		return nil
	}); err != nil {
		if errors.Is(err, changed) {
			importExpired(w)
		} else {
			writeErr(w, 500, "save_failed", "保存导入记录失败。")
		}
		return zero, false
	}
	return savedBook{file, book.name, book.kind, book.dir, book.size, reused}, true
}
