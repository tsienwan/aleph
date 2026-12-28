package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"time"
)

// 只把已确认的网盘保存放入队列。授权和下载引用随实例进程失效，不把签名链接、账号或临时编号写入磁盘。
type bookJobs struct {
	mu      sync.Mutex
	entries []*bookJob
	running bool
	closed  bool
	done    chan struct{}
	cancel  context.CancelFunc
}

type bookJob struct {
	SourceID                  string `json:"source_id"`
	Revision                  string `json:"revision"`
	ID                        string `json:"id"`
	Name                      string `json:"name"`
	State                     string `json:"state"`
	Bytes                     int64  `json:"bytes"`
	Total                     int64  `json:"total"`
	Code                      string `json:"code,omitempty"`
	Reused                    bool   `json:"reused,omitempty"`
	session, candidate, drive string
	req                       bookSave
	finished                  time.Time
}

type bookProgressKey struct{}

func reportBookProgress(ctx context.Context, n, total int64) {
	if update, ok := ctx.Value(bookProgressKey{}).(func(int64, int64)); ok {
		update(n, total)
	}
}

func (s *bookShelf) registerJobs(api *http.ServeMux, au *authn) {
	if register := s.a.o.RegisterShutdown; register != nil {
		register(s.jobs.shutdown)
	}
	api.HandleFunc("POST /api/v1/books/{id}/enqueue", au.fresh(s.queueBook))
	api.HandleFunc("GET /api/v1/books/jobs", s.listBookJobs)
}

func (q *bookJobs) shutdown(ctx context.Context) {
	q.mu.Lock()
	q.closed = true
	if q.cancel != nil {
		q.cancel()
	}
	done := q.done
	q.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
}

// 由调用者持锁。即使不再查询也最多保留最近 32 项。
func (q *bookJobs) trim() {
	keep := q.entries[:0]
	for _, j := range q.entries {
		if j.finished.IsZero() || time.Since(j.finished) < time.Hour {
			keep = append(keep, j)
		}
	}
	clear(q.entries[len(keep):])
	q.entries = keep
}

func (s *bookShelf) queueBook(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	req, ok := readBookSave(w, r)
	if !ok {
		return
	}
	id, session := r.PathValue("id"), sessionHash(r)
	c, ok := s.downloadCandidate(id, session, req)
	if !ok {
		bookExpired(w)
		return
	}
	st := s.a.o.Store.Get()
	if !bookMayWrite(st.Lumibox, c.drive, req.Dir) {
		writeErr(w, 403, "lumibox_forbidden", "请选择当前连接允许写入的目录。")
		return
	}
	j := &bookJob{SourceID: c.source, Revision: c.revision, ID: rand.Text(), Name: c.name, State: "waiting", session: session, candidate: id, drive: c.drive, req: req}
	q := &s.jobs
	q.mu.Lock()
	q.trim()
	active, own := 0, 0
	for _, old := range q.entries {
		if old.candidate == id {
			q.mu.Unlock()
			bookExpired(w)
			return
		}
		if old.finished.IsZero() {
			active++
			if old.session == session {
				own++
			}
		}
	}
	if q.closed || active >= 12 || own >= 8 {
		q.mu.Unlock()
		bookBusy(w)
		return
	}
	if len(q.entries) >= 32 {
		// 优先替换本会话最早完成的记录，绝不移除仍在排队或传输的任务。
		evict := -1
		for i, old := range q.entries {
			if !old.finished.IsZero() {
				if evict < 0 {
					evict = i
				}
				if old.session == session {
					evict = i
					break
				}
			}
		}
		q.entries = slices.Delete(q.entries, evict, evict+1)
	}
	q.entries = append(q.entries, j)
	start := !q.running
	if start {
		q.done = make(chan struct{})
	}
	q.running = true
	q.mu.Unlock()
	if start {
		go s.runBookJobs()
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"id": j.ID})
}

func (s *bookShelf) listBookJobs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	session := sessionHash(r)
	st := s.a.o.Store.Get()
	q := &s.jobs
	q.mu.Lock()
	q.trim()
	result := []bookJob{}
	for i := len(q.entries) - 1; i >= 0; i-- {
		j := q.entries[i]
		if j.session != session || !bookMayWrite(st.Lumibox, j.drive, j.req.Dir) {
			continue
		}
		if source, ok := st.BookSource(j.SourceID); ok && !source.Disabled && source.Revision == j.Revision {
			result = append(result, *j)
		}
	}
	q.mu.Unlock()
	writeJSON(w, 200, result)
}

// 与同步下载共用最后一次鉴权、校验、去重与写入，只从其小型 JSON 回执中取状态。此处永远不接收文件流。
type bookReceipt struct {
	bytes.Buffer
	header http.Header
	status int
}

func (w *bookReceipt) Header() http.Header { return w.header }
func (w *bookReceipt) WriteHeader(n int) {
	if w.status == 0 {
		w.status = n
	}
}
func (w *bookReceipt) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.Buffer.Write(b)
}

func (s *bookShelf) runBookJobs() {
	q := &s.jobs
	for {
		q.mu.Lock()
		var j *bookJob
		for _, e := range q.entries {
			if e.State == "waiting" {
				j = e
				break
			}
		}
		if j == nil || q.closed {
			q.running = false
			close(q.done)
			q.cancel = nil
			q.mu.Unlock()
			return
		}
		j.State = "running"
		ctx, cancel := context.WithCancel(context.Background())
		q.cancel = cancel
		q.mu.Unlock()
		go s.watchBookJob(ctx, j, cancel)
		s.runBookJob(ctx, j)
		cancel()
	}
}

// 下载大文件期间即使没有新的浏览器请求，退出、撤权或更换来源也应让出队列。
func (s *bookShelf) watchBookJob(ctx context.Context, j *bookJob, cancel context.CancelFunc) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			st := s.a.o.Store.Get()
			_, active := s.a.o.Store.CheckSession(j.session, now.Unix())
			source, ok := st.BookSource(j.SourceID)
			if !active || !ok || source.Disabled || source.Revision != j.Revision || !bookMayWrite(st.Lumibox, j.drive, j.req.Dir) {
				cancel()
				return
			}
		}
	}
}

func (s *bookShelf) runBookJob(parent context.Context, j *bookJob) {
	q := &s.jobs
	// 后台没有 HTTP 服务的异常处理。单个来源失败也要放行下一项，不记录远端内容。
	defer func() {
		if recover() != nil {
			q.mu.Lock()
			j.State, j.Code, j.finished = "failed", "book_feed_unavailable", time.Now()
			q.mu.Unlock()
		}
	}()
	// saveBook 统一限制 15 分钟，开始、下载和写入前都会复核授权。
	ctx := context.WithValue(parent, bookProgressKey{}, func(n, total int64) {
		q.mu.Lock()
		j.Bytes, j.Total = n, total
		q.mu.Unlock()
	})
	w := &bookReceipt{header: make(http.Header)}
	s.saveBook(w, ctx, j.candidate, j.session, j.req)
	var v struct {
		Error  struct{ Code string }
		Reused bool
		Size   int64
	}
	err := json.Unmarshal(w.Bytes(), &v)
	q.mu.Lock()
	if w.status == http.StatusOK && err == nil && v.Size > 0 {
		j.State, j.Bytes, j.Total, j.Reused = "done", v.Size, v.Size, v.Reused
	} else {
		j.State, j.Code = "failed", v.Error.Code
		if j.Code == "" {
			j.Code = "book_feed_unavailable"
		}
	}
	j.finished = time.Now()
	q.mu.Unlock()
}
