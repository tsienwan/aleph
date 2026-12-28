package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/booksite"
	"github.com/tsienwan/aleph/internal/store"
)

const bookSample = "第九卷\n海港的日出。"

type shelfTest struct {
	*harness
	s         *bookShelf
	account   store.BookSite
	downloads atomic.Int32
}

func mockShelf(t *testing.T) *shelfTest {
	t.Helper()
	h := newHarness(t)
	account := store.BookSite{Origin: "https://books.example.com", Revision: store.NewID(), Cookie: siteAccountSession()}
	if err := h.st.Update(func(st *store.State) { st.BookSite = account }); err != nil {
		t.Fatal(err)
	}
	s := newBookShelf(&lb{o: Options{Store: h.st}})
	m := http.NewServeMux()
	s.register(m, h.au)
	h.h = m
	test := &shelfTest{harness: h, s: s, account: account}
	s.search = func(ctx context.Context, origin, cookie, query string, page int) ([]booksite.Book, bool, error) {
		if origin != account.Origin || cookie != account.Cookie || query != "星港" || page != 2 {
			t.Error("搜索条件、会话或页码不符")
		}
		return []booksite.Book{
			{Title: "星港 第1卷", Format: "AZW3"},
			{Title: "星港/第9～16卷", Format: "TXT"},
			{Title: "其他", Format: "exe"},
		}, true, nil
	}
	s.download = func(ctx context.Context, origin, cookie string, b booksite.Book) (io.ReadCloser, int64, error) {
		test.downloads.Add(1)
		if origin != account.Origin || cookie != account.Cookie || b.Title != "星港/第9～16卷" {
			t.Error("提交了错误的版本或会话")
		}
		return io.NopCloser(strings.NewReader(bookSample)), int64(len(bookSample)), nil
	}
	return test
}

func (h *shelfTest) call(path, body string, want int) *httptest.ResponseRecorder {
	h.t.Helper()
	method := "POST"
	if body == "" {
		method = "GET"
	}
	w := h.do(method, "/api/v1/books/"+path, body)
	if w.Code != want || strings.Contains(w.Body.String(), h.account.Cookie) {
		h.t.Fatalf("图书请求状态码 %d，预期 %d，或响应包含会话", w.Code, want)
	}
	return w
}

func (h *shelfTest) selectBook() string {
	h.t.Helper()
	w := h.call("search", fmt.Sprintf(`{"query":"星港","page":2,"revision":%q}`, h.account.Revision), 200)
	var res struct {
		Items []bookResult
		More  bool
		Page  int
	}
	if json.Unmarshal(w.Body.Bytes(), &res) != nil || !res.More || res.Page != 2 || len(res.Items) != 3 ||
		res.Items[0].ID == "" || res.Items[0].Name != "星港 第1卷.azw3" || res.Items[1].Name != "星港 第9～16卷.txt" ||
		res.Items[1].ID == "" || res.Items[0].ID == res.Items[1].ID || res.Items[2].ID != "" {
		h.t.Fatal("分页、命名或选择标识不符")
	}
	return res.Items[1].ID
}

func (h *shelfTest) body(dir string) string {
	return fmt.Sprintf(`{"dir":%q,"revision":%q}`, dir, h.account.Revision)
}

func TestBookSearchAndLocalDownload(t *testing.T) {
	h := mockShelf(t)
	h.call("search", fmt.Sprintf(`{"query":"星港","page":0,"revision":%q}`, h.account.Revision), 400)
	id := h.selectBook()
	path := id + "/download"
	h.au.mu.Lock()
	delete(h.au.stepUp, hashToken(h.cookie.Value))
	h.au.mu.Unlock()
	h.call(path, h.body(""), 403)
	verifyNow(h.harness)
	h.call(path, strings.TrimSuffix(h.body(""), "}")+`,"url":"https://example.com"}`, 400)
	h.call(path, h.body("/漫画"), 403)
	w := h.call(path, h.body(""), 200)
	var out struct {
		File, Name string
		Size       int
	}
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.File == "" || out.Name != "星港 第9～16卷.txt" || out.Size != len(bookSample) {
		t.Fatal("附件信息不符")
	}
	h.call(path, h.body(""), 409)
	cookie := h.cookie
	h.cookie = nil
	h.call(out.File+"/file", "", 409)
	h.cookie = cookie
	h.call(out.File+"/file?other=1", "", 409)
	w = h.call(out.File+"/file", "", 200)
	if w.Body.String() != bookSample || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("文件内容、缓存或附件头错误")
	}
	h.call(out.File+"/file", "", 409)
	if len(h.s.slots) != 0 || len(h.s.ready) != 0 || h.downloads.Load() != 1 {
		t.Fatal("重复消耗下载额度或没有释放文件")
	}
}

func TestBookDownloadToDrive(t *testing.T) {
	h := mockShelf(t)
	var uploaded, conflict atomic.Bool
	conflict.Store(true)
	drive := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/fs/list":
			if q.Get("path") != "/漫画" || q.Get("refresh") != "1" {
				t.Error("没有检查实际的目标目录")
			}
			if conflict.Load() {
				io.WriteString(w, `{"write":true,"items":[{"name":"星港 第9～16卷.TXT"}]}`)
				return
			}
			io.WriteString(w, `{"write":true,"perms":["write"],"items":[]}`)
		case "PUT /api/v1/fs/upload":
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != bookSample || q.Get("dir") != "/漫画" || q.Get("name") != "星港 第9～16卷.txt" || q.Has("overwrite") || uploaded.Swap(true) {
				t.Error("上传内容、目录或同名保护错误")
			}
		default:
			t.Error("出现非预期网盘请求")
			w.WriteHeader(404)
		}
	}))
	defer drive.Close()
	if err := h.st.Update(func(st *store.State) {
		st.Lumibox = store.Lumibox{URL: drive.URL, Connection: store.NewID(), Token: store.NewID(), Scopes: []string{"/漫画"}, Libraries: store.Libraries{Comic: []string{"/漫画"}}}
	}); err != nil {
		t.Fatal(err)
	}
	verifyNow(h.harness)
	path := h.selectBook() + "/download"
	h.call(path, h.body("/其他"), 403)
	h.call(path, h.body("/漫画/../其他"), 403)
	h.call(path, h.body("/漫画"), 409)
	if h.downloads.Load() != 0 {
		t.Fatal("目录检查前就消耗了下载额度")
	}
	conflict.Store(false)
	h.call(path, h.body("/漫画"), 200)
	if !uploaded.Load() || h.downloads.Load() != 1 || len(h.s.slots) != 0 {
		t.Fatal("下载后未正确保存或释放")
	}
	path = h.selectBook() + "/download"
	if err := h.st.Update(func(st *store.State) { st.Lumibox.Connection = store.NewID() }); err != nil {
		t.Fatal(err)
	}
	h.call(path, h.body("/漫画"), 403)
}

func TestBookCandidateExpiryAndContent(t *testing.T) {
	h := mockShelf(t)
	verifyNow(h.harness)
	id := h.selectBook()
	c := h.s.candidates[id]
	c.expires = time.Now().Add(-time.Second)
	h.s.candidates[id] = c
	h.call(id+"/download", h.body(""), 409)
	h.s.download = func(context.Context, string, string, booksite.Book) (io.ReadCloser, int64, error) {
		return io.NopCloser(strings.NewReader("<html>请登录</html>")), -1, nil
	}
	h.call(h.selectBook()+"/download", h.body(""), 422)
	if len(h.s.slots) != 0 || len(h.s.ready) != 0 {
		t.Fatal("错误页被当作附件保留")
	}
	path := h.selectBook() + "/download"
	if err := h.st.Update(func(st *store.State) { st.BookSite.Revision = store.NewID() }); err != nil {
		t.Fatal(err)
	}
	h.call(path, h.body(""), 409)
}

// 经过完整下载流程后，原样保留可读的 AZW3，给受保护的版本单独提示。
func TestBookAZW3Download(t *testing.T) {
	h := mockShelf(t)
	verifyNow(h.harness)
	data, _, _ := kindleFixture(t, 8)
	h.s.search = func(context.Context, string, string, string, int) ([]booksite.Book, bool, error) {
		return []booksite.Book{{Title: "星港 第9～16卷", Format: "AZW3"}}, false, nil
	}
	h.s.download = func(_ context.Context, _, _ string, book booksite.Book) (io.ReadCloser, int64, error) {
		if book.Format != "AZW3" {
			t.Fatal("选错了格式")
		}
		return io.NopCloser(bytes.NewReader(data)), int64(len(data)), nil
	}
	choose := func() string {
		w := h.call("search", fmt.Sprintf(`{"query":"星港","page":1,"revision":%q}`, h.account.Revision), 200)
		var res struct{ Items []bookResult }
		if json.Unmarshal(w.Body.Bytes(), &res) != nil || len(res.Items) != 1 || res.Items[0].ID == "" {
			t.Fatal("没有可用的图书版本")
		}
		return res.Items[0].ID + "/download"
	}
	w := h.call(choose(), h.body(""), 200)
	var out struct{ File, Name string }
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.File == "" || out.Name != "星港 第9～16卷.azw3" {
		t.Fatal("AZW3 附件信息不符")
	}
	if got := h.call(out.File+"/file", "", 200); !bytes.Equal(got.Body.Bytes(), data) {
		t.Fatal("AZW3 原文件被修改")
	}
	start := binary.BigEndian.Uint32(data[78:])
	binary.BigEndian.PutUint16(data[start+12:], 1)
	w = h.call(choose(), h.body(""), 422)
	if !strings.Contains(w.Body.String(), "kindle_encrypted") || len(h.s.ready) != 0 || len(h.s.slots) != 0 {
		t.Fatal("加密文件没有被正确拦下")
	}
}
