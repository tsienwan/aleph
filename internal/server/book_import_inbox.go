package server

import (
	"context"
	"errors"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/bookfile"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 收件箱只观察当前目录的第一层。前后两次读取的名称、大小和修改时间都相同，才交给用户选择。
const inboxStable = 3 * time.Second
const inboxScanPeriod = 5 * time.Minute

type inboxObservation struct {
	entry lumibox.Entry
	since time.Time
	ready bool
}
type inboxScan struct {
	inbox   store.BookInbox
	started time.Time
	files   map[string]inboxObservation
}

type inboxFile struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (c importConnection) inbox(st store.State) store.BookInbox {
	box := st.BookImports.Inboxes[c.source]
	if box.Dir != "" && box.Dir != "/" && c.matches(st) && box.Drive == c.drive && box.Revision == c.revision && importPath(st.Lumibox, box.Dir) {
		return box
	}
	return store.BookInbox{}
}

func (b *bookImports) configureInbox(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var c importConnection
	var dir string
	fields := map[string]any{"drive": &c.drive, "source": &c.source, "revision": &c.revision, "dir": &dir}
	if readSettingFields(w, r, fields) != nil || fields["dir"] != nil || dir == "/" {
		writeErr(w, 400, "bad_path", "请为收件箱选择一个单独的文件夹。")
		return
	}
	st := b.a.o.Store.Get()
	if !c.matches(st) {
		importExpired(w)
		return
	}
	cfg := st.Lumibox
	if dir != "" {
		if !importPath(cfg, dir) {
			importForbidden(w)
			return
		}
		client := lumibox.New(cfg.URL, cfg.Token)
		if _, err := client.FreshDir(r.Context(), dir); err != nil {
			bookDriveError(w, err)
			return
		}
	}
	before := st.BookImports.Inboxes[c.source]
	changed := errors.New("收件箱已更改")
	err := b.a.o.Store.UpdateChecked(func(state *store.State) error {
		if !c.matches(*state) || state.BookImports.Inboxes[c.source] != before ||
			dir != "" && !importPath(state.Lumibox, dir) {
			return changed
		}
		if dir == "" {
			delete(state.BookImports.Inboxes, c.source)
		} else {
			if state.BookImports.Inboxes == nil {
				state.BookImports.Inboxes = map[string]store.BookInbox{}
			}
			state.BookImports.Inboxes[c.source] = store.BookInbox{Drive: c.drive, Revision: c.revision, Dir: dir}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, changed) {
			importExpired(w)
		} else {
			writeErr(w, 500, "save_failed", "保存收件箱失败。")
		}
		return
	}
	b.mu.Lock()
	delete(b.scans, c.source)
	for id, d := range b.drafts {
		if d.inbox.Dir != "" && d.connection == c {
			b.discardLocked(id, d)
		}
	}
	b.mu.Unlock()
	writeJSON(w, 200, map[string]string{"inbox": dir})
}

func (b *bookImports) stable(c importConnection, inbox store.BookInbox, e lumibox.Entry) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	scan := b.scans[c.source]
	old := scan.files[e.Name]
	return scan.inbox == inbox && old.entry == e && old.ready
}

func observeInbox(prev inboxScan, box store.BookInbox, list []lumibox.Entry, now time.Time) inboxScan {
	scan := inboxScan{inbox: box, started: now, files: map[string]inboxObservation{}}
	for _, e := range list {
		_, format := splitExt(e.Name)
		if e.IsDir || e.Size < 1 || e.Size > maxBookSize || strings.HasPrefix(e.Name, ".") || !validName(e.Name) || !validSkillText(e.Name, 255, false) || !bookfile.Supported(format) {
			continue
		}
		item := inboxObservation{entry: e, since: now}
		if old := prev.files[e.Name]; prev.inbox == box && old.entry == e {
			item.since = old.since
			item.ready = now.Sub(old.since) >= inboxStable
		}
		scan.files[e.Name] = item
		if len(scan.files) >= 4096 {
			break
		}
	}
	return scan
}

func (b *bookImports) observe(ctx context.Context, st store.State, c importConnection) (inboxScan, error) {
	box := c.inbox(st)
	if box.Dir == "" {
		return inboxScan{}, nil
	}
	now := time.Now()
	client := lumibox.New(st.Lumibox.URL, st.Lumibox.Token)
	list, err := client.FreshDir(ctx, box.Dir)
	if err != nil {
		return inboxScan{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	state := b.a.o.Store.Get()
	if c.inbox(state) != box || !client.Matches(state.Lumibox.URL, state.Lumibox.Token) {
		return inboxScan{}, nil
	}
	prev := b.scans[c.source]
	if prev.started.After(now) {
		return prev, nil
	}
	scan := observeInbox(prev, box, list.Items, now)
	b.scans[c.source] = scan
	return scan, nil
}

func (b *bookImports) scanInbox(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	c := importConnection{q.Get("drive"), q.Get("source"), q.Get("revision")}
	st := b.a.o.Store.Get()
	if !c.matches(st) {
		importExpired(w)
		return
	}
	scan, err := b.observe(r.Context(), st, c)
	if err != nil {
		bookDriveError(w, err)
		return
	}
	state := b.a.o.Store.Get()
	if !c.matches(state) || c.inbox(state) != scan.inbox {
		importExpired(w)
		return
	}
	// 只去除明确处理过的版本，不修改后台保留的观察记录。
	type version struct {
		file        string
		size, mtime int64
	}
	seen := map[version]bool{}
	for _, f := range state.BookImports.Files {
		if f.Drive != c.drive || f.Source != c.source || f.Revision != c.revision {
			continue
		}
		seen[version{f.Original, f.Size, f.Modified}] = true
		seen[version{f.Path, f.Size, f.Mtime}] = true
	}
	items := []inboxFile{}
	pending := 0
	for name, item := range scan.files {
		e := item.entry
		p := path.Join(scan.inbox.Dir, name)
		if seen[version{p, e.Size, e.Mtime}] {
			continue
		}
		if !item.ready {
			pending++
			continue
		}
		items = append(items, inboxFile{p, name, e.Size})
	}
	slices.SortFunc(items, func(x, y inboxFile) int { return strings.Compare(x.Name, y.Name) })
	writeJSON(w, 200, map[string]any{"items": items, "pending": pending})
}

// 默认没有收件箱，也不会向网盘发出任何查询。后台串行检查，不占用阅读器的下载名额。
func (b *bookImports) pollInboxes(ctx context.Context) {
	t := time.NewTicker(inboxScanPeriod)
	defer t.Stop()
	for {
		st := b.a.o.Store.Get()
		b.mu.Lock()
		for source, scan := range b.scans {
			if st.BookImports.Inboxes[source] != scan.inbox {
				delete(b.scans, source)
			}
		}
		b.mu.Unlock()
		for source, box := range st.BookImports.Inboxes {
			if ctx.Err() != nil {
				return
			}
			c := importConnection{box.Drive, source, box.Revision}
			_, _ = b.observe(ctx, b.a.o.Store.Get(), c)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
