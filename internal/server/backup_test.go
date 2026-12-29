package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// postForm 发一个带文件和字段的表单。
func (h *harness) postForm(target string, fields map[string]string, file []byte) *httptest.ResponseRecorder {
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	for k, v := range fields {
		m.WriteField(k, v)
	}
	if file != nil {
		w, _ := m.CreateFormFile("file", "a.aleph")
		w.Write(file)
	}
	m.Close()
	req := httptest.NewRequest("POST", "http://127.0.0.1:8660"+target, &b)
	req.Header.Set("Origin", "http://127.0.0.1:8660")
	req.Header.Set("Content-Type", m.FormDataContentType())
	req.AddCookie(h.cookie)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

const backupPw = "correct horse battery"

func TestBackupRestore(t *testing.T) {
	a := newHarness(t)
	connectFake(t, a)
	token := a.st.Get().Lumibox.Token
	a.do("PUT", "/api/v1/favorites", `{"kind":"video","dir":"/视频","name":"电影.mkv","on":true}`)
	a.do("PUT", "/api/v1/progress", `{"kind":"video","dir":"/视频","name":"电影.mkv","part":"","pos":30,"total":100}`)
	verifyOld(a)
	if rec := a.do("POST", "/api/v1/backup/export", `{"password":"`+backupPw+`"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("导出备份要先当场验证，得到 %d", rec.Code)
	}
	verifyNow(a)
	if rec := a.do("POST", "/api/v1/backup/export", `{"password":"short"}`); !strings.Contains(rec.Body.String(), "weak_backup_password") {
		t.Fatalf("太短的口令应该被拒绝：%s", rec.Body)
	}
	rec := a.do("POST", "/api/v1/backup/export", `{"password":"`+backupPw+`"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Disposition"), ".aleph") {
		t.Fatalf("导出失败：%d %s", rec.Code, rec.Body)
	}
	file := rec.Body.Bytes()
	if bytes.Contains(file, []byte(token)) || bytes.Contains(file, []byte("Lumibox")) {
		t.Fatal("备份里不能有明文")
	}

	// 恢复目标使用不同的密码，才能发现备份误覆盖了新机器登录信息的情况。
	b := newBare(t)
	setupWithPassword(b, testPassword+"-target")
	verifyNow(b)
	auth := b.st.Get().Auth
	if auth.Password == a.st.Get().Auth.Password {
		t.Fatal("两台测试服务器需要不同的密码哈希")
	}
	if rec := b.postForm("/api/v1/backup/inspect", map[string]string{"password": "wrong password!"}, file); rec.Code != http.StatusForbidden {
		t.Fatalf("口令不对应该说清楚：%d %s", rec.Code, rec.Body)
	}
	if rec := b.postForm("/api/v1/backup/inspect", map[string]string{"password": backupPw}, []byte("not a backup at all, just some text")); rec.Code != http.StatusBadRequest {
		t.Fatalf("不是备份的文件应该被拒绝：%d", rec.Code)
	}
	var in struct {
		ID       string
		Contents store.Contents
	}
	rec = b.postForm("/api/v1/backup/inspect", map[string]string{"password": backupPw}, file)
	json.Unmarshal(rec.Body.Bytes(), &in)
	if in.Contents.Favorites != 1 || in.Contents.Progress != 1 || in.Contents.Services != 1 || in.Contents.App != "test" {
		t.Fatalf("说的内容不对：%s", rec.Body)
	}
	if b.st.Get().Lumibox.URL != "" {
		t.Fatal("看一眼的时候还不能动现在的数据")
	}
	if rec := b.do("POST", "/api/v1/backup/restore", `{"id":"nope"}`); rec.Code != http.StatusConflict {
		t.Fatalf("编号不对不能恢复，得到 %d", rec.Code)
	}
	rec = b.postForm("/api/v1/backup/inspect", map[string]string{"password": backupPw}, file)
	json.Unmarshal(rec.Body.Bytes(), &in)
	if rec := b.do("POST", "/api/v1/backup/restore", `{"id":"`+in.ID+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("恢复失败：%d %s", rec.Code, rec.Body)
	}
	st := b.st.Get()
	if st.Lumibox.Token != token || len(st.Favorites) != 1 || len(st.Progress) != 1 {
		t.Fatalf("恢复得不全：%+v", st.Progress)
	}
	if st.Auth.TOTPSecret != auth.TOTPSecret || st.Auth.Password != auth.Password || len(st.Auth.Sessions) != 1 {
		t.Fatal("恢复不能动登录方式")
	}
	if got := b.do("GET", "/api/v1/home", "").Body.String(); !strings.Contains(got, "电影") {
		t.Fatalf("恢复之后首页应该有内容：%s", got)
	}

	// 恢复之前自动留了一份，可以换回去
	var v struct{ Snapshots []snapshot }
	json.Unmarshal(b.do("GET", "/api/v1/backup", "").Body.Bytes(), &v)
	if len(v.Snapshots) != 1 || v.Snapshots[0].Kind != "undo" {
		t.Fatalf("恢复之前要留一份快照：%+v", v)
	}
	raw, _ := os.ReadFile(filepath.Join(b.dir, "backups", v.Snapshots[0].ID))
	if len(raw) == 0 || bytes.Contains(raw, []byte("config.json")) {
		t.Fatal("快照也要加密")
	}
	rec = b.postForm("/api/v1/backup/inspect", map[string]string{"snapshot": v.Snapshots[0].ID}, nil)
	json.Unmarshal(rec.Body.Bytes(), &in)
	if rec := b.do("POST", "/api/v1/backup/restore", `{"id":"`+in.ID+`"}`); rec.Code != http.StatusOK || b.st.Get().Lumibox.URL != "" {
		t.Fatalf("从快照换回去失败：%d %s", rec.Code, rec.Body)
	}
	for _, id := range []string{"../config.json", "auto-1.snap", "auto-1234567890.snap"} {
		if rec := b.postForm("/api/v1/backup/inspect", map[string]string{"snapshot": id}, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s：应该找不到，得到 %d", id, rec.Code)
		}
	}
}

func TestSnapshotsKept(t *testing.T) {
	h := newHarness(t)
	b := newBackups(Options{Version: "test", Store: h.st}, store.Data{Store: h.st, Chats: mustChats(t, h.dir), Drafts: mustDrafts(t, h.dir)}, func() {})
	os.MkdirAll(b.dir, 0o700)
	for i := range 12 {
		os.WriteFile(filepath.Join(b.dir, "auto-"+itoa(1700000000+i)+".snap"), []byte("x"), 0o600)
	}
	os.WriteFile(filepath.Join(b.dir, "别的文件.txt"), []byte("x"), 0o600)
	b.daily(t.Context())
	list := b.snapshots()
	if len(list) != snapKeep || time.Since(time.Unix(list[0].At, 0)) > time.Minute {
		t.Fatalf("应该只留 %d 份，最新的是刚存的：%+v", snapKeep, list)
	}
	if _, err := os.Stat(filepath.Join(b.dir, "别的文件.txt")); err != nil {
		t.Fatal("不认识的文件不能删")
	}
	b.daily(t.Context())
	if n := b.snapshots(); n[0].ID != list[0].ID {
		t.Fatal("一天只存一份")
	}
}

// cloudLumibox 是一个收得下备份的 Lumibox：记着目录里有哪些文件。
type cloudLumibox struct {
	files   map[string][]byte
	refuse  bool
	removed []string
}

func TestCloudBackup(t *testing.T) {
	c := &cloudLumibox{files: map[string][]byte{"照片.jpg": nil, "aleph-backup-说明.aleph": nil}}
	for i := range 9 {
		c.files["aleph-backup-2020010"+itoa(i+1)+"-0100.aleph"] = nil
	}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/fs/upload", func(w http.ResponseWriter, r *http.Request) {
		if c.refuse {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"error":{"code":"forbidden","message":"只读"}}`))
			return
		}
		var b bytes.Buffer
		b.ReadFrom(r.Body)
		c.files[r.URL.Query().Get("name")] = b.Bytes()
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("GET /api/v1/fs/list", func(w http.ResponseWriter, r *http.Request) {
		items := []map[string]any{}
		for n, b := range c.files {
			items = append(items, map[string]any{"name": n, "size": len(b)})
		}
		json.NewEncoder(w).Encode(map[string]any{"items": items})
	})
	mux.HandleFunc("POST /api/v1/fs/remove", func(w http.ResponseWriter, r *http.Request) {
		var b bytes.Buffer
		b.ReadFrom(r.Body)
		c.removed = append(c.removed, b.String())
		w.Write([]byte(`{}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	h := newHarness(t)
	h.st.Update(func(st *store.State) { st.Lumibox.URL, st.Lumibox.Token = srv.URL, "t" })
	verifyNow(h)
	if rec := h.do("PUT", "/api/v1/backup/cloud", `{"dir":"/备份"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("没有口令不能打开，得到 %d", rec.Code)
	}
	c.refuse = true
	if rec := h.do("PUT", "/api/v1/backup/cloud", `{"dir":"/备份","password":"`+backupPw+`"}`); rec.Code == http.StatusOK || h.st.Get().Backup.Dir != "" {
		t.Fatalf("写不进去时不能算打开了：%d", rec.Code)
	}
	c.refuse = false
	rec := h.do("PUT", "/api/v1/backup/cloud", `{"dir":"/备份","password":"`+backupPw+`"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), backupPw) || h.st.Get().Backup.Last == 0 {
		t.Fatalf("打开自动备份：%d %s", rec.Code, rec.Body)
	}
	saved, _ := os.ReadFile(filepath.Join(h.dir, "config.json"))
	if strings.Contains(string(saved), backupPw) {
		t.Fatal("口令不能明文写盘")
	}
	n := 0
	for name, b := range c.files {
		if len(b) > 0 {
			n++
			if _, err := store.OpenBundle(b, backupPw); err != nil || !cloudRe.MatchString(name) {
				t.Fatalf("%s 解不开：%v", name, err)
			}
		}
	}
	if n != 1 {
		t.Fatalf("应该传了一份，得到 %d", n)
	}
	// 一共 10 份，留 7 份：最旧的三份删掉，别的文件不动
	if len(c.removed) != 3 || !strings.Contains(c.removed[0], "20200101") || strings.Contains(strings.Join(c.removed, ""), "照片") || strings.Contains(strings.Join(c.removed, ""), "说明") {
		t.Fatalf("清旧备份不对：%v", c.removed)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func mustChats(t *testing.T, dir string) *store.Chats {
	t.Helper()
	c, err := store.OpenChats(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func mustDrafts(t *testing.T, dir string) *store.Drafts {
	t.Helper()
	d, err := store.OpenDrafts(dir)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// 恢复之前留的那一份里还用着的附件，重启时不能当成没人要的删掉；关掉了的查记忆密钥、退出了的设备收的通知，恢复旧备份也不能又生效。
func TestRestoreKeeps(t *testing.T) {
	h := newHarness(t)
	verifyNow(h)
	h.st.SetRecall(store.Recall{Hash: "old", Created: 1})
	h.st.Update(func(st *store.State) {
		st.Push = store.Push{Key: "key-1", Events: []string{"agent"}, Subs: []store.PushSub{{ID: "lost", Endpoint: "https://fcm.googleapis.com/fcm/send/lost"}}}
	})
	var in struct{ ID string }
	inspect := func(id string) {
		t.Helper()
		rec := h.postForm("/api/v1/backup/inspect", map[string]string{"snapshot": id}, nil)
		if json.Unmarshal(rec.Body.Bytes(), &in); in.ID == "" {
			t.Fatalf("打不开快照：%s", rec.Body)
		}
	}
	var v struct{ Snapshots []snapshot }
	json.Unmarshal(h.do("POST", "/api/v1/backup/snapshots", "").Body.Bytes(), &v) // 这时候还没有会话
	h.st.SetRecall(store.Recall{})
	h.st.Update(func(st *store.State) { st.Push = store.Push{Key: "key-2", Events: []string{"login"}} })
	if err := h.chats.Put(store.Chat{ID: "c1", Title: "有附件的", Messages: []store.Message{{Role: "user", Files: []store.Attachment{{ID: "f1", Name: "a.txt"}}}}}); err != nil {
		t.Fatal(err)
	}
	inspect(v.Snapshots[0].ID)
	if rec := h.do("POST", "/api/v1/backup/restore", `{"id":"`+in.ID+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("恢复失败：%s", rec.Body)
	}
	if h.st.Recall().Hash != "" {
		t.Fatal("关掉了的密钥不能因为恢复又生效")
	}
	if p := h.st.Get().Push; len(p.Subs) != 0 || p.Key != "key-2" || len(p.Events) != 1 || p.Events[0] != "agent" {
		t.Fatalf("去掉了的设备不能因为恢复又收到通知，推哪几类才用备份里的：%+v", p)
	}
	used := h.chats.Files()
	if used["f1"] {
		t.Fatal("恢复以后这个会话应该不在了")
	}
	if undoFiles(h.st, used); !used["f1"] {
		t.Fatal("还能换回去的会话，附件要留着")
	}
}
