package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/kindle"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

const importBase = "/api/v1/books/import"

type fakeBookDrive struct {
	*harness
	mu            sync.Mutex
	data          map[string][]byte
	token         string
	writes, reads int
	denied        bool
	drive         string
	beforeUpload  []byte
}

func setupBookDrive(t *testing.T) *fakeBookDrive {
	t.Helper()
	m := &fakeBookDrive{harness: newHarness(t), data: map[string][]byte{}, token: store.NewID()}
	srv := httptest.NewServer(http.HandlerFunc(m.serve))
	t.Cleanup(srv.Close)
	if err := m.st.SetLumibox(store.Lumibox{
		URL: srv.URL, Token: m.token, Scopes: []string{"/漫画", "/小说", "/收件箱"},
		Libraries: store.Libraries{Comic: []string{"/漫画"}, Novel: []string{"/小说"}},
	}); err != nil {
		t.Fatal(err)
	}
	m.drive = m.st.Lumibox().Connection
	return m
}

func (m *fakeBookDrive) put(p string, data []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[p] = data
}

func (m *fakeBookDrive) serve(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+m.token {
		m.t.Error("网盘收到错误的令牌")
		w.WriteHeader(401)
		return
	}
	q := r.URL.Query()
	switch {
	case r.Method == "GET" && r.URL.Path == "/api/v1/fs/list":
		if !inDriveScope(m.st.Lumibox(), q.Get("path")) {
			m.t.Error("读取未授权的目录")
			w.WriteHeader(403)
			return
		}
		list := []lumibox.Entry{}
		for p, data := range m.data {
			if path.Dir(p) == q.Get("path") {
				list = append(list, lumibox.Entry{Name: path.Base(p), Size: int64(len(data)), Mtime: 77})
			}
		}
		perms := []string{"read", "write"}
		if m.denied {
			perms = perms[:1]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": list, "write": true, "perms": perms})
	case r.Method == "PUT" && r.URL.Path == "/api/v1/fs/upload":
		p := path.Join(q.Get("dir"), q.Get("name"))
		if m.beforeUpload != nil && !q.Has("overwrite") {
			m.data[p], m.beforeUpload = m.beforeUpload, nil
			w.WriteHeader(http.StatusConflict)
			return
		}
		if _, ok := m.data[p]; ok || q.Has("overwrite") || m.denied {
			m.t.Error("试图覆盖或越权")
			w.WriteHeader(409)
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || int64(len(data)) != r.ContentLength {
			m.t.Error("没有完整上传")
			w.WriteHeader(400)
			return
		}
		m.writes++
		m.data[p] = data
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/d/"):
		data, ok := m.data[r.URL.Path[2:]]
		if !ok {
			w.WriteHeader(404)
			return
		}
		m.reads++
		w.Header().Set("ETag", `"book"`)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	default:
		m.t.Errorf("非预期的网盘操作 %s %s", r.Method, r.URL.Path)
		w.WriteHeader(404)
	}
}

func (m *fakeBookDrive) api(method, endpoint, body string, status int, out any) {
	m.t.Helper()
	w := m.do(method, importBase+endpoint, body)
	if w.Code != status || strings.Contains(w.Body.String(), m.token) || strings.Contains(w.Body.String(), m.st.Lumibox().URL) {
		m.t.Fatalf("接口 %s 实际状态 %d，预期 %d，或泄漏连接信息 %s", endpoint, w.Code, status, w.Body)
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			m.t.Fatal(err)
		}
	}
}

func (m *fakeBookDrive) preview(name, content string) importPreview {
	m.t.Helper()
	var d importPreview
	m.api("POST", "/file?drive="+m.drive+"&name="+url.QueryEscape(name), content, 200, &d)
	if d.ID == "" || d.Size != int64(len(content)) {
		m.t.Fatal("暂存后没有得到有效文件")
	}
	return d
}

func importSaveBody(p importPreview, dir, name string) string {
	b, _ := json.Marshal(map[string]string{"id": p.ID, "dir": dir, "name": name, "kind": p.Kind, "title": p.Title, "volume": p.Volume})
	return string(b)
}

func TestBookImportAndRead(t *testing.T) {
	m := setupBookDrive(t)
	data, jpg, png := kindleFixture(t, 8)
	p := m.preview("星海（第6部：卷41~卷48）.azw3", string(data))
	if !p.Readable || p.Unpack || p.Kind != "comic" || p.Pages != 2 || p.Format != "azw3" || p.Volume != "Vol.41-48" || !strings.HasPrefix(p.Title, "星海") {
		t.Fatalf("卷次、书名、页数或分类识别失败 %+v", p)
	}
	p.Title = "星海"
	name := "星海 Vol.41-48.azw3"
	var done savedBook
	body := importSaveBody(p, "/漫画", name)
	m.api("POST", "/save", body, 200, &done)
	if done.Path != "/漫画/"+name || done.Reused || done.Name != name {
		t.Fatalf("用户修改未生效 %+v", done)
	}
	m.api("POST", "/save", body, 409, nil)
	if files := m.st.Get().BookImports.Files; len(files) != 1 || files[0].Title != "星海" || files[0].Volume != "Vol.41-48" || len(files[0].Digest) != 64 {
		t.Fatal("导入记录不正确")
	}
	query := "?kind=comic&dir=/漫画&name=" + url.QueryEscape(name)
	rec := m.do("GET", "/api/v1/pages"+query, "")
	var index struct {
		Count   int
		Version string
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &index) != nil || index.Count != 2 || index.Version == "" {
		t.Fatalf("索引 %d %s", rec.Code, rec.Body)
	}
	for i, page := range [][]byte{png, jpg} {
		rec = m.do("GET", fmt.Sprintf("/api/v1/page%s&n=%d&v=%s", query, i, index.Version), "")
		if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), page) {
			t.Fatalf("第 %d 页读取失败：%d", i+1, rec.Code)
		}
	}
	rec = m.do("PUT", "/api/v1/progress", fmt.Sprintf(`{"kind":"comic","dir":"/漫画","name":%q,"part":"","pos":1,"total":2}`, name))
	if rec.Code != 200 {
		t.Fatalf("保存进度 %d %s", rec.Code, rec.Body)
	}
	repeat := m.preview("星海（修订版）.azw3", string(data))
	if repeat.Duplicate != done.Path {
		t.Fatal("未发现重复文件")
	}
	m.api("POST", "/save", importSaveBody(repeat, "/漫画", "其他名称.azw3"), 200, &done)
	if !done.Reused || done.Name != name || m.writes != 1 || len(m.st.Get().Progress) != 1 {
		t.Fatal("相同内容未复用，或丢失进度")
	}
}

func TestBookImportConflictRetryAndSession(t *testing.T) {
	m := setupBookDrive(t)
	m.put("/小说/星海.txt", []byte("原版本"))
	p := m.preview("星海.txt", "新版本")
	m.api("POST", "/save", importSaveBody(p, "/未授权", "星海.txt"), 403, nil)
	m.api("POST", "/save", importSaveBody(p, "/小说", "../星海.txt"), 400, nil)
	m.api("POST", "/save", importSaveBody(p, "/小说", "星海.exe"), 400, nil)
	m.api("POST", "/save", importSaveBody(p, "/小说", "星海.txt"), 409, nil)
	old := m.cookie
	m.cookie = &http.Cookie{Name: old.Name, Value: store.NewID()}
	if err := m.st.Update(func(st *store.State) {
		st.Auth.Sessions = append(st.Auth.Sessions, store.Session{ID: store.NewID(), Hash: hashToken(m.cookie.Value), Expires: time.Now().Add(time.Hour).Unix()})
	}); err != nil {
		t.Fatal(err)
	}
	body := importSaveBody(p, "/小说", "第二版.txt")
	m.api("POST", "/save", body, 409, nil)
	m.api("DELETE", "/"+p.ID, "", 200, nil)
	m.cookie = old
	m.mu.Lock()
	m.denied = true
	m.mu.Unlock()
	m.api("POST", "/save", body, 403, nil)
	m.mu.Lock()
	m.denied = false
	m.mu.Unlock()
	m.api("POST", "/save", body, 200, nil)
	if m.writes != 1 || string(m.data["/小说/星海.txt"]) != "原版本" || string(m.data["/小说/第二版.txt"]) != "新版本" {
		t.Fatal("没有保留原件或未按修改后的名称重试")
	}
	p = m.preview("待撤销.txt", "旧连接")
	m.api("DELETE", "/"+p.ID, "", 200, nil)
	m.api("POST", "/save", importSaveBody(p, "/小说", "已撤销.txt"), 409, nil)
	p = m.preview("切换网盘.txt", "旧连接")
	cfg := m.st.Lumibox()
	cfg.Token = store.NewID()
	if err := m.st.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	m.api("POST", "/save", importSaveBody(p, "/小说", "失效.txt"), 409, nil)
}

// 目录查询和写入间可能有其他设备抢先保存同名文件。网盘的只新建语义必须生效，草稿可以改名重试。
func TestBookImportConcurrentFileConflict(t *testing.T) {
	m := setupBookDrive(t)
	p := m.preview("星海.txt", "新版本")
	m.mu.Lock()
	m.beforeUpload = []byte("旧版本")
	m.mu.Unlock()
	var conflict struct {
		Error struct{ Code string }
	}
	m.api("POST", "/save", importSaveBody(p, "/小说", "星海.txt"), 409, &conflict)
	if conflict.Error.Code != "lumibox_conflict" || len(m.st.Get().BookImports.Files) != 0 {
		t.Fatal("未返回冲突或错误登记了文件")
	}
	m.api("POST", "/save", importSaveBody(p, "/小说", "第二版.txt"), 200, nil)
	if m.writes != 1 || string(m.data["/小说/星海.txt"]) != "旧版本" || string(m.data["/小说/第二版.txt"]) != "新版本" {
		t.Fatal("同名写入覆盖了原文件，或改名重试失败")
	}
}

func TestBookImportDriveAndValidation(t *testing.T) {
	m := setupBookDrive(t)
	m.api("POST", "/file?drive="+m.drive+"&name=wrong.pdf", "<html>授权失效</html>", 422, nil)
	m.api("POST", "/file?drive="+m.drive+"&name=wrong.azw3", "普通文本", 422, nil)
	m.api("POST", "/file?drive="+m.drive+"&name=wrong.exe", "普通文本", 422, nil)
	m.api("POST", "/drive", fmt.Sprintf(`{"drive":%q,"path":"/小说/../私有/隐私.txt"}`, m.drive), 400, nil)
	m.api("POST", "/drive", fmt.Sprintf(`{"drive":%q,"path":"/私有/隐私.txt"}`, m.drive), 403, nil)
	m.put("/小说/同名.txt", []byte("原样保留"))
	cfg := m.st.Lumibox()
	cfg.ReadOnly = true
	if err := m.st.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	m.api("POST", "/file?drive="+m.drive+"&name=wrong.txt", "只读", 403, nil)
	req := fmt.Sprintf(`{"drive":%q,"path":"/小说/同名.txt"}`, m.drive)
	var p importPreview
	m.api("POST", "/drive", req, 200, &p)
	if p.Path != "/小说/同名.txt" || p.Name != "同名.txt" || p.Kind != "novel" || p.ID == "" {
		t.Fatal("网盘预览不正确")
	}
	m.api("POST", "/save", importSaveBody(p, "/小说", "另一名称.txt"), 403, nil)
	var result savedBook
	m.api("POST", "/save", importSaveBody(p, "/小说", p.Name), 200, &result)
	if m.writes != 0 || !result.Reused {
		t.Fatal("只读文件未就地复用")
	}
	m.api("POST", "/drive", req, 200, &p)
	m.put("/小说/同名.txt", []byte("文件内容改了"))
	m.api("POST", "/save", importSaveBody(p, "/小说", p.Name), 409, nil)
	m.api("DELETE", "/"+p.ID, "", 200, nil)
}

func TestBookImportLimitsAndCleanup(t *testing.T) {
	m := setupBookDrive(t)
	endpoint := "/file?drive=" + m.drive + "&name=test.txt"
	for _, tc := range []struct {
		size   int64
		status int
	}{{maxBookSize + 1, 413}, {maxBookSize, 400}} {
		// 声明长度与正文分别校验。不需要实际分配 512 MiB 内存。
		const origin = "http://127.0.0.1:8660"
		req := httptest.NewRequest("POST", origin+importBase+endpoint, strings.NewReader("未完成"))
		req.AddCookie(m.cookie)
		req.Header.Set("Origin", origin)
		req.ContentLength = tc.size
		rec := httptest.NewRecorder()
		m.h.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("声明长度 %d，状态 %d，预期 %d", tc.size, rec.Code, tc.status)
		}
	}
	p := m.preview("星海.txt", "草稿一")
	m.preview("星海.txt", "草稿二")
	m.preview("星海.txt", "草稿三")
	m.api("POST", endpoint, "无暂存名额", 429, nil)
	m.au.onForget(hashToken(m.cookie.Value))
	m.api("POST", "/save", importSaveBody(p, "/小说", p.Name), 409, nil)
	for range 3 {
		m.preview("星海.txt", "释放名额")
	}
	m.au.onForget(hashToken(m.cookie.Value))
	if m.writes != 0 {
		t.Fatal("清理草稿写入了网盘")
	}
}

func TestBookImportInbox(t *testing.T) {
	m := setupBookDrive(t)
	source, revision := store.NewID(), store.NewID()
	if err := m.st.Update(func(s *store.State) {
		s.BookSources = []store.BookSource{{ID: source, Kind: "website", BookAccount: store.BookAccount{Revision: revision}}}
	}); err != nil {
		t.Fatal(err)
	}
	m.put("/收件箱/星海.txt", []byte("新书"))
	m.put("/收件箱/.暂存.txt", []byte("隐藏"))
	m.put("/收件箱/其他/星海.txt", []byte("不递归"))
	m.put("/收件箱/星海.txt.part", []byte("未完成"))
	params := "?drive=" + m.drive + "&source=" + source + "&revision=" + revision
	scope := fmt.Sprintf(`"drive":%q,"source":%q,"revision":%q`, m.drive, source, revision)
	save := fmt.Sprintf(`{%s,"dir":"/收件箱"}`, scope)
	verifyOld(m.harness)
	m.api("POST", "/inbox", save, 403, nil)
	verifyNow(m.harness)
	m.api("POST", "/inbox", fmt.Sprintf(`{%s,"dir":"/"}`, scope), 400, nil)
	m.api("POST", "/inbox", save, 200, nil)
	var scan struct {
		Items   []inboxFile
		Pending int
	}
	m.api("GET", "/inbox?drive="+m.drive, "", 200, &scan)
	if scan.Pending != 0 || len(scan.Items) != 0 {
		t.Fatal("其他来源能查看收件箱")
	}
	m.api("GET", "/inbox"+params, "", 200, &scan)
	if scan.Pending != 1 || len(scan.Items) != 0 || m.reads != 0 {
		t.Fatal("文件稳定前就进入待确认列表，或自动获取了文件内容")
	}
	req := fmt.Sprintf(`{%s,"inbox":true,"path":"/收件箱/星海.txt"}`, scope)
	m.api("POST", "/drive", req, 409, nil)
	time.Sleep(inboxStable)
	m.api("GET", "/inbox"+params, "", 200, &scan)
	if scan.Pending != 0 || len(scan.Items) != 1 || scan.Items[0].Name != "星海.txt" || m.reads != 0 {
		t.Fatalf("收件箱未正确筛选 %+v", scan)
	}
	var p importPreview
	m.api("POST", "/drive", req, 200, &p)
	m.api("POST", "/save", importSaveBody(p, "/小说", p.Name), 200, nil)
	m.api("GET", "/inbox"+params, "", 200, &scan)
	if len(scan.Items) != 0 || scan.Pending != 0 || string(m.data["/收件箱/星海.txt"]) != "新书" {
		t.Fatal("重复提醒或删除原文件")
	}
	m.api("POST", "/file"+params+"&name=test.txt", "来源验证", 200, &p)
	if err := m.st.Update(func(st *store.State) { st.BookSources[0].Revision = store.NewID() }); err != nil {
		t.Fatal(err)
	}
	m.api("POST", "/save", importSaveBody(p, "/小说", "过期.txt"), 409, nil)
	m.api("GET", "/inbox"+params, "", 409, nil)
}

func TestBookImportVolumeHints(t *testing.T) {
	if got := chapterVolumes([]kindle.Chapter{{Title: "第41卷"}, {Title: "第42卷"}, {Title: "第43卷"}}); got != "Vol.41-43" {
		t.Fatalf("目录未识别 %s", got)
	}
	if got := chapterVolumes([]kindle.Chapter{{Title: "第41卷"}, {Title: "第43卷"}}); got != "" {
		t.Fatal("非连续目录被认作一套")
	}
	for name, want := range map[string]string{"星海（第6部：卷41~卷48）.azw3": "Vol.41-48", "星海 第9～16卷.cbz": "Vol.09-16", "星海 Vol.19.pdf": "Vol.19", "星海.txt": ""} {
		title, volume := importLabels(name, "comic")
		if !strings.HasPrefix(title, "星海") || volume != want {
			t.Errorf("%s 识别为 %s %s", name, title, volume)
		}
	}
}

func TestDownloadedBookLabels(t *testing.T) {
	libs := store.Libraries{Comic: []string{"/漫画"}}
	f, err := os.CreateTemp(t.TempDir(), "volume")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, _, _ := kindleFixture(t, 8)
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
	book := checkedBook{file: f, size: int64(len(data)), name: "星海.azw3", dir: "/漫画", title: "星海（第6部：卷41~卷48）"}
	book.recognizeDownload(libs)
	if book.name != "星海.azw3" || book.kind != "comic" || book.title != "星海" || book.volume != "Vol.41-48" {
		t.Fatalf("下载后书名或卷次识别错误 %q %q %q", book.title, book.volume, book.kind)
	}
	book.title, book.volume = "我的书", "上下册"
	book.recognizeDownload(libs)
	if book.title != "我的书" || book.volume != "上下册" {
		t.Fatal("不应更改手动标签")
	}
}
