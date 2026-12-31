package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/publisher"
	"github.com/tsienwan/aleph/internal/store"
)

type publicationTest struct {
	*harness
	base  string
	draft store.Draft
	job   string
}

func newPublicationTest(t *testing.T) *publicationTest {
	h := newHarness(t)
	if err := h.chats.Put(store.Chat{ID: "c_local", Title: "郊游"}); err != nil {
		t.Fatal(err)
	}
	rec := h.do("POST", "/api/v1/drafts", `{"chat":"c_local","platform":"xiaohongshu","title":"散步","body":"河边的春天"}`)
	var out struct{ Draft store.Draft }
	if json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Draft.ID == "" {
		t.Fatal("没有稿件")
	}
	return &publicationTest{harness: h, base: "/api/v1/drafts/" + out.Draft.ID, draft: out.Draft}
}

func (h *publicationTest) req(action, result string, code int) {
	h.t.Helper()
	p := h.base + "/publication"
	body := map[string]any{"ver": h.draft.Ver, "job": h.job, "action": action, "result": result}
	if action == "begin" {
		body = map[string]any{"ver": h.draft.Ver, "provider": "chrome", "confirm": true, "post": testPost(), "sources": []string{""}}
	} else {
		p += "/control"
	}
	b, _ := json.Marshal(body)
	rec := h.do("POST", p, string(b))
	if rec.Code != code {
		h.t.Fatalf("%s 期望 %d，得到 %d %s", action, code, rec.Code, rec.Body.String())
	}
	if code == 200 && action == "begin" {
		var out struct {
			Draft store.Draft
			Job   string
		}
		if json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Job == "" || out.Draft.Status != "submitting" {
			h.t.Fatal("未锁定")
		}
		h.job = out.Job
		h.draft = out.Draft
	}
}

func testPost() publisher.Post {
	return publisher.Post{Platform: "xiaohongshu", Title: "散步", Account: "青山", Caption: "河边的春天", Media: []publisher.Media{{Type: "image/png", Size: 12}}}
}

func TestBrowserLoginInputGuard(t *testing.T) {
	h := newHarness(t)
	const path = "/api/v1/publisher/browser"
	cmd := publisher.Command{Platform: "xiaohongshu", Action: "fill",
		Fill: &publisher.LoginFill{Kind: "phone", ID: strings.Repeat("a", 32), Digits: "01234567890"}}
	body, _ := json.Marshal(cmd)
	check := func(rec *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		if rec.Code != status || !strings.Contains(rec.Body.String(), code) || strings.Contains(rec.Body.String(), cmd.Fill.Digits) {
			t.Fatalf("应拒绝登录输入且不返回原文，收到状态码 %d", rec.Code)
		}
	}
	// 当前测试服务没有浏览器，只有通过权限和输入检查才能到达连接阶段。
	check(h.do("POST", path, string(body)), 503, "browser_offline")
	check(h.do("POST", path, strings.Replace(string(body), "phone", "password", 1)), 400, "bad_publication")
	switchPhone := strings.Replace(string(body), `"phone"`, `"sms_phone"`, 1)
	check(h.do("POST", path, switchPhone), 400, "bad_publication")
	switchPhone = strings.Replace(switchPhone, "xiaohongshu", "douyin", 1)
	check(h.do("POST", path, switchPhone), 503, "browser_offline")
	buf := make([]byte, 256)
	rand.Read(buf)
	sealed := base64.StdEncoding.EncodeToString(buf)
	password, _ := json.Marshal(publisher.Command{Platform: "douyin", Action: "fill",
		Fill: &publisher.LoginFill{Kind: "password", ID: cmd.Fill.ID, Sealed: sealed}})
	out := h.do("POST", path, string(password))
	check(out, 503, "browser_offline")
	if strings.Contains(out.Body.String(), sealed) {
		t.Fatal("不能回显密码密文")
	}
	check(h.do("POST", path, strings.Replace(string(password), "douyin", "xiaohongshu", 1)), 400, "bad_publication")
	h.au.mu.Lock()
	clear(h.au.stepUp)
	h.au.mu.Unlock()
	check(h.do("POST", path, string(body)), 403, "need_verify")
	check(h.do("POST", path, switchPhone), 403, "need_verify")
	check(h.do("POST", path, string(password)), 403, "need_verify")

	// 即使是本人操作的投稿正在等待平台额外验证，也不能中途填入另一套登录资料。
	c := &chat{o: Options{Store: h.st, BrowserSocket: filepath.Join(h.dir, "unused")},
		publications: map[string]*publication{"work": {mode: "vps", phase: "verify", post: testPost()}}}
	rec := httptest.NewRecorder()
	c.browserControl(rec, httptest.NewRequest("POST", path, bytes.NewReader(body)))
	check(rec, 409, "publish_busy")
	c.publications["work"].post.Platform = "douyin"
	rec = httptest.NewRecorder()
	c.browserControl(rec, httptest.NewRequest("POST", path, strings.NewReader(switchPhone)))
	check(rec, 409, "publish_busy")
	rec = httptest.NewRecorder()
	c.browserControl(rec, httptest.NewRequest("POST", path, bytes.NewReader(password)))
	check(rec, 409, "publish_busy")
	for _, platform := range []string{"xiaohongshu", "douyin"} {
		c.publications["work"].post.Platform = platform
		for _, action := range []publisher.Command{
			{Platform: platform, Action: "fill", Fill: &publisher.LoginFill{Kind: "dial", ID: cmd.Fill.ID, Digits: "1684"}},
			{Platform: platform, Action: "touch", Touch: &publisher.Touch{X: 0.5, Y: 0.6, ToX: 0.5, ToY: 0.4, Dial: cmd.Fill.ID}},
		} {
			data, _ := json.Marshal(action)
			check(h.do("POST", path, string(data)), 403, "need_verify")
			rec := httptest.NewRecorder()
			c.browserControl(rec, httptest.NewRequest("POST", path, bytes.NewReader(data)))
			check(rec, 409, "publish_busy")
		}
	}
}

func TestPublicationApprovalAndLock(t *testing.T) {
	h := newPublicationTest(t)
	for _, bad := range []map[string]any{
		{"confirm": false}, {"post": map[string]string{"url": "https://example.com"}}, {"sources": []string{"foreign"}}, {"provider": "agent"},
	} {
		in := map[string]any{"ver": h.draft.Ver, "provider": "chrome", "confirm": true, "post": testPost(), "sources": []string{""}}
		for k, v := range bad {
			in[k] = v
		}
		data, _ := json.Marshal(in)
		if r := h.do("POST", h.base+"/publication", string(data)); r.Code != 400 {
			t.Fatal("接受了未核对的任务", r.Code)
		}
	}
	original := h.draft.Ver
	h.req("begin", "", 200)
	h.req("begin", "", 409)
	ver := h.draft.Ver
	if original == ver || h.do("DELETE", h.base+"?ver="+ver, "").Code != 409 || h.do("POST", h.base+"/published", `{"manual":true,"ver":"`+ver+`"}`).Code != 409 {
		t.Fatal("发布期间允许修改")
	}
	if r := h.do("POST", h.base+"/confirm", `{"ver":"`+ver+`","again":true}`); r.Code != 409 {
		t.Fatal("浏览器投稿期间不得转交 Agent", r.Code)
	}
	h.req("unlock", "", 409)
	h.req("authorize", "", 409)
	h.req("claim", "", 200)
	h.req("claim", "", 409)
	h.req("finish", "success", 400)
	h.req("authorize", "", 204)
	h.req("progress", "verify", 204)
	if body := h.do("GET", h.base+"/publication", "").Body.String(); !strings.Contains(body, `"submitted":true`) {
		t.Fatal("提交后核验缺少不可取消的标记", body)
	}
	h.req("progress", "upload", 400)
	h.req("progress", "receipt", 204)
	h.req("authorize", "", 409)
	h.req("cancel", "", 409)
	h.req("finish", "unknown", 204)
	h.req("finish", "success", 409)
	h.req("begin", "", 409)
	var latest struct{ Draft store.Draft }
	if json.Unmarshal(h.do("GET", h.base, "").Body.Bytes(), &latest) != nil || latest.Draft.Delivery.Result != "uncertain" || latest.Draft.Status != "submitting" {
		t.Fatal("回执丢失后应保持锁定")
	}
	h.draft = latest.Draft
	h.req("unlock", "", 200)
	if json.Unmarshal(h.do("GET", h.base, "").Body.Bytes(), &latest) != nil || latest.Draft.Status != "draft" {
		t.Fatal("没有恢复可编辑状态")
	}
	h.draft = latest.Draft
	h.req("begin", "", 200)
	h.req("claim", "", 200)
	h.req("authorize", "", 204)
	h.req("finish", "success", 204)
	if json.Unmarshal(h.do("GET", h.base, "").Body.Bytes(), &latest) != nil || latest.Draft.Status != "published" || latest.Draft.Delivery.Account != "青山" {
		t.Fatal("未记录回执")
	}
}

func TestCreatorExtensionSameOrigin(t *testing.T) {
	h := newHarness(t)
	addr := "/api/v1/publisher/extension.zip"
	res := h.do("GET", addr, "")
	a, err := zip.NewReader(bytes.NewReader(res.Body.Bytes()), int64(res.Body.Len()))
	if err != nil || len(a.File) != 5 {
		t.Fatal("安装包无效", err)
	}
	for _, f := range a.File {
		r, e := f.Open()
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(r)
		r.Close()
		if e != nil {
			t.Fatal(e)
		}
		s := string(b)
		if f.Name == "manifest.json" && (strings.Contains(s, "<all_urls>") || strings.Contains(s, "cookies") || !json.Valid(b)) {
			t.Fatal("扩展申请了多余的权限")
		}
		if f.Name == "config.js" && !strings.Contains(s, "127.0.0.1:8660") {
			t.Fatal("未绑定安装来源")
		}
	}
	h.cookie = nil
	if h.do("GET", addr, "").Code != 401 {
		t.Fatal("允许匿名下载安装包")
	}
}

type scriptedBrowser struct {
	messages []string
	actions  []string
}

func (s *scriptedBrowser) Call(_ context.Context, cmd publisher.Command) (publisher.Reply, error) {
	s.actions = append(s.actions, cmd.Action)
	if len(s.messages) == 0 {
		return publisher.Reply{}, io.EOF
	}
	step := s.messages[0]
	s.messages = s.messages[1:]
	return publisher.Reply{State: step}, nil
}

func TestPublicationTransitions(t *testing.T) {
	for _, tc := range []struct {
		messages, actions []string
		result            string
	}{
		{[]string{"uploaded", "verify", "editing", "ready", "clicked", "waiting", "success"}, []string{"upload", "write", "write", "write", "submit", "receipt", "receipt"}, "success"},
		{[]string{"closed", "loading", "uploaded", "ready", "clicked", "success"}, []string{"upload", "open", "upload", "write", "submit", "receipt"}, "success"},
		{[]string{"closed", "loading", "closed"}, []string{"upload", "open", "upload"}, "offline"},
		{[]string{"uploaded", "closed"}, []string{"upload", "write"}, "offline"},
		{[]string{"media"}, []string{"upload"}, "media"},
		{[]string{"uploaded", "changed"}, []string{"upload", "write"}, "changed"},
		{[]string{"uploaded", "ready", "clicked", "verify", "success"}, []string{"upload", "write", "submit", "receipt", "receipt"}, "success"},
		{[]string{"uploaded", "ready"}, []string{"upload", "write", "submit"}, "offline"},
		{[]string{"uploaded", "ready", "loading"}, []string{"upload", "write", "submit"}, "unknown"},
	} {
		b := &scriptedBrowser{messages: tc.messages}
		j := &publication{post: testPost()}
		c := &chat{publications: map[string]*publication{"": j}}
		got := c.executePost(context.Background(), j, b, time.Microsecond)
		if got != tc.result || !slices.Equal(b.actions, tc.actions) {
			t.Fatal(got, b.actions)
		}
	}
}

func TestPublicationMediaRange(t *testing.T) {
	dir := t.TempDir()
	j := &publication{post: testPost(), dir: dir, owner: "one", id: randomID("send_"), draft: "a", mode: "vps", sources: []string{""}, ready: []bool{false}, writing: []bool{false}}
	c := chat{publications: map[string]*publication{"a": j}}
	check := func(owner, offset, data string, code int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPut, "/?job="+j.id+"&offset="+offset, strings.NewReader(data))
		r = r.WithContext(context.WithValue(r.Context(), folderSessionKey{}, owner))
		r.SetPathValue("id", "a")
		r.SetPathValue("n", "0")
		w := httptest.NewRecorder()
		c.publishFile(w, r)
		if w.Code != code {
			t.Fatal("上传状态不对", w.Code)
		}
	}
	check("other", "0", "test", 409)
	j.cloud = []*driveMaterial{{Path: "/图/素材.png"}}
	check("one", "0", "test", 409)
	j.cloud = nil
	check("one", "0", "\x89PNG\r\n\x1a\n", 204)
	if j.ready[0] {
		t.Fatal("部分上传不能投稿")
	}
	check("one", "8", "test", 204)
	if !j.ready[0] {
		t.Fatal("文件未就绪")
	}
	check("one", "8", "test", 409)
	j.clean()
	if _, err := os.Stat(filepath.Join(dir, "01.png")); !os.IsNotExist(err) {
		t.Fatal("残留了本地素材")
	}
}
