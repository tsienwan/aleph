package server

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 备份和恢复。三种：
//   - 下载一份：用你当场填的口令加密，存到哪由你；
//   - 每天自动存一份到 Lumibox 的一个目录：服务器没了也找得回来，口令加密后存在设置里；
//   - 本机快照：每天一份、恢复之前也留一份，放在数据目录里，用这台机器的钥匙加密，不用口令。
//
// 恢复分两步：先解开、读懂、告诉你里面有什么（inspect），你点了确定才换（restore）。

const (
	snapEvery   = 23 * time.Hour
	snapKeep    = 7 // 每天的快照留几份
	snapUndo    = 3 // 恢复之前自动留的那种留几份
	cloudKeep   = 7
	cloudTime   = 10 * time.Minute
	inspectKeep = 15 * time.Minute
	minBackupPw = 10
)

var (
	snapRe  = regexp.MustCompile(`^(auto|undo)-(\d{10})\.snap$`)
	cloudRe = regexp.MustCompile(`^aleph-backup-\d{8}-\d{4}\.aleph$`)
)

type backups struct {
	o     Options
	data  store.Data
	dir   string
	after func() // 恢复之后清掉各处缓存

	mu   sync.Mutex // 同一时间只做一件：备份、恢复都要把数据整个过一遍
	held *store.Packed
	id   string
	at   time.Time
}

func newBackups(o Options, d store.Data, after func()) *backups {
	return &backups{o: o, data: d, dir: filepath.Join(o.Store.Dir(), "backups"), after: after}
}

type snapshot struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // auto：每天的；undo：恢复之前留的
	At   int64  `json:"at"`
	Size int64  `json:"size"`
}

// snapshots 列出本机快照，新的在前。
func (b *backups) snapshots() []snapshot {
	out := []snapshot{}
	list, _ := os.ReadDir(b.dir)
	for _, e := range list {
		m := snapRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		at, _ := strconv.ParseInt(m[2], 10, 64)
		size := int64(0)
		if in, err := e.Info(); err == nil {
			size = in.Size()
		}
		out = append(out, snapshot{ID: e.Name(), Kind: m[1], At: at, Size: size})
	}
	slices.SortFunc(out, func(x, y snapshot) int { return cmp.Compare(y.At, x.At) })
	return out
}

// undoFiles 把“恢复之前留的”那几份快照里还用着的附件编号记进 out：换回去的时候附件要还在。
func undoFiles(st *store.Store, out map[string]bool) {
	dir := filepath.Join(st.Dir(), "backups")
	list, _ := filepath.Glob(filepath.Join(dir, "undo-*.snap"))
	for _, name := range list {
		raw, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		plain, err := st.OpenSnapshot(raw)
		if err != nil {
			continue
		}
		if p, err := store.Unpack(plain); err == nil {
			p.MarkFiles(out)
		}
	}
}

// snap 存一份本机快照，再把多出来的旧的删掉。调用方拿着 b.mu。
func (b *backups) snap(kind string, keep int) error {
	now := time.Now()
	plain, err := b.data.Pack(b.o.Version, false, now)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(b.dir, 0o700); err != nil {
		return err
	}
	if err := store.WriteFile(filepath.Join(b.dir, fmt.Sprintf("%s-%d.snap", kind, now.Unix())), b.o.Store.SealSnapshot(plain)); err != nil {
		return err
	}
	n := 0
	for _, s := range b.snapshots() {
		if s.Kind == kind {
			if n++; n > keep {
				os.Remove(filepath.Join(b.dir, s.ID))
			}
		}
	}
	return nil
}

// loop 每小时看一次：离上一份快照满一天了就再存一份；开了自动备份的，也存一份到 Lumibox（没成功的下个小时再试）。
func (b *backups) loop(ctx context.Context) {
	t := time.NewTimer(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		b.daily(ctx)
		t.Reset(time.Hour)
	}
}

func (b *backups) daily(ctx context.Context) {
	if b.o.Store.Get().Auth.Password == "" {
		return // 还没设置过，没有东西可备份
	}
	last := int64(0)
	for _, s := range b.snapshots() {
		if s.Kind == "auto" {
			last = max(last, s.At)
		}
	}
	if time.Since(time.Unix(last, 0)) > snapEvery {
		b.mu.Lock()
		err := b.snap("auto", snapKeep)
		b.mu.Unlock()
		if err != nil {
			log.Printf("存本机快照：%v", err)
		}
	}
	if c := b.o.Store.Get().Backup; c.Dir != "" && time.Since(time.Unix(c.Last, 0)) > snapEvery {
		b.cloud(ctx)
	}
}

// cloud 存一份加密备份到 Lumibox，再把自己以前存的多出来的旧备份删掉（只认自己起的那种文件名）。
func (b *backups) cloud(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.o.Store.Get()
	err := func() error {
		if st.Lumibox.URL == "" {
			return errors.New("没有连接 Lumibox")
		}
		ctx, cancel := context.WithTimeout(ctx, cloudTime)
		defer cancel()
		c := lumibox.New(st.Lumibox.URL, st.Lumibox.Token)
		// 后台备份没有设备解锁授权。上传前先核对目录，不能等到清旧备份时才发现它已上锁。
		if hiddenPath(st.Lumibox, st.Backup.Dir) {
			return errHiddenFolder
		}
		if _, err := c.List(ctx, st.Backup.Dir); err != nil {
			return err
		}
		now := time.Now()
		plain, err := b.data.Pack(b.o.Version, true, now)
		if err != nil {
			return err
		}
		sealed, err := store.SealBundle(plain, st.Backup.Password)
		if err != nil {
			return err
		}
		current := b.o.Store.Lumibox()
		if !c.Matches(current.URL, current.Token) || current.ReadOnly || current.Connection != st.Lumibox.Connection {
			return errDownloadStale
		}
		if hiddenPath(current, st.Backup.Dir) {
			return errHiddenFolder
		}
		if err := c.Upload(ctx, st.Backup.Dir, "aleph-backup-"+now.Format("20060102-1504")+".aleph", bytes.NewReader(sealed), int64(len(sealed))); err != nil {
			return err
		}
		list, err := c.List(ctx, st.Backup.Dir)
		if err != nil {
			return nil // 备份已经存好了，旧的下次再清
		}
		old := []string{}
		for _, e := range list {
			if !e.IsDir && cloudRe.MatchString(e.Name) {
				old = append(old, e.Name)
			}
		}
		slices.Sort(old)
		for len(old) > cloudKeep {
			if hiddenPath(b.o.Store.Lumibox(), st.Backup.Dir) {
				return nil
			}
			if err := c.Remove(ctx, path.Join(st.Backup.Dir, old[0])); err != nil {
				log.Printf("删旧备份 %s：%v", old[0], err)
			}
			old = old[1:]
		}
		return nil
	}()
	if err != nil {
		log.Printf("自动备份到 Lumibox：%v", err)
	}
	b.o.Store.Update(func(s *store.State) {
		if s.Backup.Dir != st.Backup.Dir {
			return // 备份的时候设置改过了
		}
		if err != nil {
			s.Backup.Error = clip(err.Error(), 300)
		} else {
			s.Backup.Last, s.Backup.Error = time.Now().Unix(), ""
		}
	})
	return err
}

func (b *backups) view() map[string]any {
	st := b.o.Store.Get()
	hidden := hiddenPath(st.Lumibox, st.Backup.Dir)
	if hidden {
		st.Backup.Dir, st.Backup.Error = "", ""
	}
	return map[string]any{
		"snapshots": b.snapshots(),
		"cloud":     map[string]any{"dir": st.Backup.Dir, "hidden": hidden, "password": st.Backup.Password != "", "last": st.Backup.Last, "error": st.Backup.Error},
		"lumibox":   st.Lumibox.URL != "" && !st.Lumibox.ReadOnly,
	}
}

func (b *backups) get(w http.ResponseWriter, r *http.Request) { writeJSON(w, http.StatusOK, b.view()) }

func weakBackupPw(w http.ResponseWriter, pw string) bool {
	if len([]rune(pw)) < minBackupPw || len(pw) > 256 {
		writeErr(w, http.StatusBadRequest, "weak_backup_password", "备份密码至少要 10 个字符。")
		return true
	}
	return false
}

// export 当场打一份加密备份，作为附件下载。里面有各个服务的令牌，所以要先输动态码。
func (b *backups) export(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) || weakBackupPw(w, in.Password) {
		return
	}
	now := time.Now()
	b.mu.Lock()
	plain, err := b.data.Pack(b.o.Version, true, now)
	b.mu.Unlock() // 后面是加密和下载，网慢时要很久，别挡着别的备份
	var sealed []byte
	if err == nil {
		sealed, err = store.SealBundle(plain, in.Password)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "backup_failed", "备份失败："+err.Error())
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", `attachment; filename="aleph-backup-`+now.Format("20060102-1504")+`.aleph"`)
	h.Set("Content-Length", strconv.Itoa(len(sealed)))
	h.Set("Cache-Control", "no-store")
	w.Write(sealed)
}

// snapNow 现在就存一份本机快照。
func (b *backups) snapNow(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	err := b.snap("auto", snapKeep)
	b.mu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "backup_failed", "备份失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b.view())
}

// setCloud 设自动备份：dir 为空就是关掉；口令留空表示沿用已经存着的。打开时当场存一份，确认写得进去。
func (b *backups) setCloud(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dir      string `json:"dir"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	st := b.o.Store.Get()
	next := store.CloudBackup{}
	if in.Dir != "" {
		if next.Dir = cleanDir(in.Dir); next.Dir == "" {
			writeErr(w, http.StatusBadRequest, "bad_path", "目录要写成以 / 开头的路径。")
			return
		}
		if next.Password = in.Password; next.Password == "" {
			next.Password = st.Backup.Password
		}
		if weakBackupPw(w, next.Password) {
			return
		}
	}
	if err := b.o.Store.Update(func(s *store.State) { s.Backup = next }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	if next.Dir != "" {
		if err := b.cloud(context.WithoutCancel(r.Context())); err != nil {
			b.o.Store.Update(func(s *store.State) { s.Backup = st.Backup })
			fail(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, b.view())
}

// cloudNow 现在就存一份到 Lumibox。
func (b *backups) cloudNow(w http.ResponseWriter, r *http.Request) {
	if b.o.Store.Get().Backup.Dir == "" {
		writeErr(w, http.StatusConflict, "no_cloud_backup", "还没有打开自动备份。")
		return
	}
	if err := b.cloud(context.WithoutCancel(r.Context())); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b.view())
}

// inspect 解开一份备份（上传的文件加口令，或者本机的一份快照），告诉你里面有什么。这时候什么都还没换。
func (b *backups) inspect(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, store.MaxBundle+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_backup", "没有收到完整的文件，或者它太大了。")
		return
	}
	defer r.MultipartForm.RemoveAll()
	b.mu.Lock()
	defer b.mu.Unlock()
	var plain []byte
	if id := r.FormValue("snapshot"); id != "" {
		if !snapRe.MatchString(id) {
			writeErr(w, http.StatusNotFound, "no_snapshot", "没有这份快照。")
			return
		}
		raw, err := os.ReadFile(filepath.Join(b.dir, id))
		if err != nil {
			writeErr(w, http.StatusNotFound, "no_snapshot", "没有这份快照。")
			return
		}
		if plain, err = b.o.Store.OpenSnapshot(raw); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_backup", err.Error())
			return
		}
	} else {
		f, _, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_backup", "没有收到完整的文件，或者它太大了。")
			return
		}
		raw, err := io.ReadAll(f)
		f.Close()
		if err == nil {
			plain, err = store.OpenBundle(raw, r.FormValue("password"))
		}
		switch {
		case errors.Is(err, store.ErrPassword):
			writeErr(w, http.StatusForbidden, "bad_backup_password", "密码不对，或者这个文件坏了。")
			return
		case err != nil:
			writeErr(w, http.StatusBadRequest, "bad_backup", err.Error())
			return
		}
	}
	p, err := store.Unpack(plain)
	if err == nil {
		err = b.data.Check(p)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_backup", err.Error())
		return
	}
	b.held, b.id, b.at = p, store.NewID(), time.Now()
	writeJSON(w, http.StatusOK, map[string]any{"id": b.id, "contents": p.Contents})
}

// restore 换成刚才看过的那一份。换之前先把现在的存成一份快照，后悔了还能换回来。
func (b *backups) restore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.held == nil || b.id != in.ID || time.Since(b.at) > inspectKeep {
		b.held = nil
		writeErr(w, http.StatusConflict, "backup_expired", "这一步等得太久了，请重新选一次备份。")
		return
	}
	if err := b.snap("undo", snapUndo); err != nil {
		writeErr(w, http.StatusInternalServerError, "backup_failed", "恢复之前留快照失败，什么都没有换："+err.Error())
		return
	}
	err := b.data.Restore(b.held)
	b.held = nil
	b.after()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "restore_failed", "恢复到一半出错了："+err.Error()+"。可以用刚才自动留的快照换回去。")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// deleteSnap 删掉一份本机快照。
func (b *backups) deleteSnap(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !snapRe.MatchString(id) || strings.ContainsAny(id, `/\`) || os.Remove(filepath.Join(b.dir, id)) != nil {
		writeErr(w, http.StatusNotFound, "no_snapshot", "没有这份快照。")
		return
	}
	writeJSON(w, http.StatusOK, b.view())
}

// late 报告自动备份是不是开着、但好几天没成功了。
func (b *backups) late(now time.Time) (store.CloudBackup, bool) {
	c := b.o.Store.Get().Backup
	return c, c.Dir != "" && c.Error != "" && now.Sub(time.Unix(c.Last, 0)) > 3*24*time.Hour
}
