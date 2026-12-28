package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/bookcatalog"
	"github.com/tsienwan/aleph/internal/store"
)

func jobHarness(t *testing.T) (*shelfTest, *fakeBookDrive) {
	t.Helper()
	h := mockShelf(t)
	m := &fakeBookDrive{harness: h.harness, data: map[string][]byte{}, token: store.NewID()}
	drive := httptest.NewServer(http.HandlerFunc(m.serve))
	t.Cleanup(drive.Close)
	if err := h.st.SetLumibox(store.Lumibox{URL: drive.URL, Token: m.token, Scopes: []string{"/漫画"}, Libraries: store.Libraries{Comic: []string{"/漫画"}}}); err != nil {
		t.Fatal(err)
	}
	verifyNow(h.harness)
	return h, m
}
func (h *shelfTest) waitJobs() {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h.s.jobs.mu.Lock()
		active := h.s.jobs.running
		h.s.jobs.mu.Unlock()
		if !active {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.t.Fatal("任务队列未能结束")
}
func (h *shelfTest) jobs() []bookJob {
	h.t.Helper()
	raw := h.call("jobs", "", 200).Body.Bytes()
	var items []bookJob
	if json.Unmarshal(raw, &items) != nil || strings.Contains(string(raw), hashToken(h.cookie.Value)) {
		h.t.Fatal("任务列表损坏或泄露内部标识")
	}
	for _, item := range items {
		s, ok := h.st.Get().BookSource(item.SourceID)
		if !ok || item.SourceID == "" || s.Revision != item.Revision {
			h.t.Fatal("任务未绑定当前来源版本")
		}
	}
	return items
}

func TestBookQueuedSaveAndIsolation(t *testing.T) {
	h, m := jobHarness(t)
	source := h.st.Get().BookSources[0]
	request := fmt.Sprintf(`{"source_id":%q,"revision":%q,"dir":"/漫画","filename":"第一册.txt"}`, source.ID, source.Revision)
	id := h.selectBook()
	h.call(id+"/enqueue", strings.Replace(request, "第一册.txt", "../目录.txt", 1), 409)
	h.call(id+"/enqueue", strings.Replace(request, "第一册.txt", "第一册.pdf", 1), 409)
	h.call(id+"/enqueue", strings.Replace(request, source.ID, store.NewID(), 1), 409)
	h.call(id+"/enqueue", h.body(""), 403)
	h.call(id+"/enqueue", request, 202)
	h.call(id+"/enqueue", request, 409)
	h.waitJobs()
	jobs := h.jobs()
	if len(jobs) != 1 || jobs[0].State != "done" || jobs[0].Name != "第一册.txt" || jobs[0].Bytes != int64(len(bookSample)) || jobs[0].Reused {
		t.Fatalf("入库失败 %+v", jobs)
	}
	h.call(h.selectBook()+"/enqueue", request, 202)
	h.waitJobs()
	jobs = h.jobs()
	m.mu.Lock()
	writes := m.writes
	m.mu.Unlock()
	if len(jobs) != 2 || !jobs[0].Reused || jobs[0].State != "done" || writes != 1 {
		t.Fatalf("未复用内容相同的文件 %+v", jobs)
	}
	cookie := h.cookie.Value
	h.cookie.Value = store.NewID()
	if len(h.jobs()) != 0 {
		t.Fatal("另一会话读到了下载任务")
	}
	h.cookie.Value = cookie
	if err := h.st.Update(func(st *store.State) { st.BookSources[0].Revision = store.NewID() }); err != nil {
		t.Fatal(err)
	}
	if len(h.jobs()) != 0 {
		t.Fatal("更换阅读器凭据后看到了旧任务")
	}
}

func TestBookQueuedRevocation(t *testing.T) {
	for _, mode := range []string{"session", "drive", "source"} {
		t.Run(mode, func(t *testing.T) {
			h, m := jobHarness(t)
			start, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			h.download = func(ctx context.Context, _ bookcatalog.Book) (io.ReadCloser, int64, error) {
				if h.downloads.Add(1) == 1 {
					close(start)
				}
				reportBookProgress(ctx, 3, int64(len(bookSample)))
				<-release
				return io.NopCloser(strings.NewReader(bookSample)), int64(len(bookSample)), nil
			}
			h.call(h.selectBook()+"/enqueue", h.body("/漫画"), 202)
			select {
			case <-start:
			case <-time.After(3 * time.Second):
				t.Fatal("任务未启动")
			}
			h.call(h.selectBook()+"/enqueue", h.body("/漫画"), 202)
			items := h.jobs()
			if len(items) != 2 || items[0].State != "waiting" || items[1].State != "running" || items[1].Bytes != 3 {
				t.Fatalf("排队状态错误 %+v", items)
			}
			if err := h.st.Update(func(st *store.State) {
				switch mode {
				case "session":
					st.Auth.Sessions = nil
				case "drive":
					st.Lumibox.Connection = store.NewID()
				case "source":
					st.BookSources[0].Revision = store.NewID()
				}
			}); err != nil {
				t.Fatal(err)
			}
			unblock()
			h.waitJobs()
			m.mu.Lock()
			writes := m.writes
			m.mu.Unlock()
			if h.downloads.Load() != 1 || writes != 0 || len(h.s.slots) != 0 {
				t.Fatal("撤权后仍访问了图书或写入网盘")
			}
		})
	}
}

func TestBookJobsShutdown(t *testing.T) {
	h, _ := jobHarness(t)
	started := make(chan struct{})
	h.download = func(ctx context.Context, _ bookcatalog.Book) (io.ReadCloser, int64, error) {
		close(started)
		<-ctx.Done()
		return nil, 0, ctx.Err()
	}
	h.call(h.selectBook()+"/enqueue", h.body("/漫画"), 202)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("排队任务未启动")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	h.s.jobs.shutdown(ctx)
	h.waitJobs()
	if ctx.Err() != nil || len(h.s.slots) != 0 || h.jobs()[0].State != "failed" {
		t.Fatal("服务退出未及时中断后台下载")
	}
	h.call(h.selectBook()+"/enqueue", h.body("/漫画"), 429)
}

func TestBookJobsIsolateUnexpectedFailure(t *testing.T) {
	h, _ := jobHarness(t)
	h.download = func(context.Context, bookcatalog.Book) (io.ReadCloser, int64, error) {
		if h.downloads.Add(1) == 1 {
			panic("模拟单个来源异常")
		}
		return io.NopCloser(strings.NewReader(bookSample)), int64(len(bookSample)), nil
	}
	for range 2 {
		h.call(h.selectBook()+"/enqueue", h.body("/漫画"), 202)
	}
	h.waitJobs()
	jobs := h.jobs()
	if len(jobs) != 2 || jobs[0].State != "done" || jobs[1].State != "failed" || len(h.s.slots) != 0 {
		t.Fatalf("来源异常影响了后续任务 %+v", jobs)
	}
}
