package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 新连接只允许查询令牌，不能拿原来的任务编号或目录到这里核对。
func nextRenameBox(t *testing.T, h *harness) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/token" || r.Method != http.MethodGet {
			t.Errorf("访问了另一台 Lumibox：%s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`{"user":{"name":"tester"},"paths":["/"],"rename_inside":1}`))
	}))
	t.Cleanup(s.Close)
	body, _ := json.Marshal(map[string]string{"url": s.URL, "token": rand.Text()})
	rec := h.do("PUT", "/api/v1/settings/lumibox", string(body))
	if rec.Code != http.StatusOK || h.st.Lumibox().URL != s.URL {
		t.Fatalf("切换连接失败：%d", rec.Code)
	}
}

func TestTitleRenameSwitch(t *testing.T) {
	const dir, old, next = "/影视", "雾港来信", "归航"
	for _, tc := range []struct {
		name, endpoint, folder string
		sent, file             bool
	}{
		{"列目录时切换", "/fs/list", dir + "/" + old, false, false},
		{"交出前查能力时切换", "/token", "", false, false},
		{"已交出还没收回话时切换", "/fs/batch-rename", "", true, false},
		{"核对任务时切换", "/tasks/1", "", true, false},
		{"核对最后一个文件名时切换", "/fs/list", dir + "/" + next, true, false},
		{"文件页等改名结果时切换", "/fs/rename", "", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, h, _ := newRenames(t, map[string][]string{dir: {old + "/"}, dir + "/" + old: {old + " 第1集.mkv"}})
			paused, resume := make(chan struct{}), make(chan struct{})
			var once sync.Once
			first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1"+tc.endpoint && r.URL.Query().Get("path") == tc.folder {
					once.Do(func() {
						close(paused)
						select {
						case <-resume:
						case <-time.After(5 * time.Second):
							t.Error("切换连接被网络请求阻塞")
						}
					})
				}
				f.l.mux.ServeHTTP(w, r)
			}))
			t.Cleanup(first.Close)
			progress := store.Progress{Kind: "video", Dir: dir, Name: old, Part: old + " 第1集.mkv"}
			if err := h.st.Update(func(st *store.State) {
				st.Lumibox.URL = first.URL
				st.Progress = []store.Progress{progress}
			}); err != nil {
				t.Fatal(err)
			}

			reply := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				if tc.file {
					reply <- h.do("POST", "/api/v1/files/rename", `{"path":"/影视/雾港来信","name":"归航"}`)
				} else {
					reply <- h.do("POST", "/api/v1/title/rename", `{"kind":"video","dir":"/影视","name":"雾港来信","title":"归航"}`)
				}
			}()
			select {
			case <-paused:
			case rec := <-reply:
				t.Fatalf("未到预期位置已返回：%d %s", rec.Code, rec.Body)
			case <-time.After(5 * time.Second):
				t.Fatal("没有等到改名请求")
			}
			nextRenameBox(t, h)
			close(resume)
			rec := <-reply
			var out renameOut
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Error.Code != "rename_changed" {
				t.Fatalf("没有明确提示连接变化：%d %s", rec.Code, rec.Body)
			}
			news, err := store.OpenNews(h.dir)
			if err != nil {
				t.Fatal(err)
			}
			jobs := news.Renames()
			if tc.sent && !tc.file {
				if rec.Code != http.StatusOK || out.State != "failed" || len(jobs) != 1 || jobs[0].URL != first.URL || jobs[0].State != "failed" || jobs[0].Task != 1 {
					t.Fatalf("任务应归原连接，结果不能算成功：%+v %+v", out, jobs)
				}
			} else if rec.Code != http.StatusConflict || len(jobs) != 0 {
				t.Fatalf("不应该登记任务：%d %+v", rec.Code, jobs)
			}
			want := old
			if tc.sent {
				want = next
			}
			eq(t, "原连接上的文件", f.names(dir), want+"/")
			if p := h.st.Get().Progress; len(p) != 1 || p[0].Name != old || p[0].Part != progress.Part {
				t.Fatalf("进度跟到了另一台 Lumibox：%+v", p)
			}
		})
	}
}

func TestTitleRenameResumeOtherBox(t *testing.T) {
	_, h, a := newRenames(t, nil)
	job := store.Rename{ID: store.NewID(), URL: h.st.Lumibox().URL, Connection: h.st.Lumibox().Connection, Dir: "/影视", Old: "雾港来信", New: "归航", Task: 1, State: "running", Started: time.Now().Unix()}
	if err := a.news.PutRename(job); err != nil {
		t.Fatal(err)
	}
	nextRenameBox(t, h)
	b := newLB(Options{Store: h.st})
	if b.renaming("/影视/雾港来信") {
		t.Fatal("不能让原连接上的任务锁住新连接的同名文件")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	got := b.watchRename(ctx, b.news.Renames()[0])
	if got.State != "failed" || got.Error != "rename_changed" || got.URL != job.URL || got.Ended == 0 {
		t.Fatalf("重启后不应在另一台 Lumibox 上跟踪：%+v", got)
	}
}

func TestTitleRenameSwitchAfterDone(t *testing.T) {
	_, h, a := newRenames(t, map[string][]string{"/影视": {"雾港来信.mkv"}})
	code, out := retitle(t, a, "video", "/影视", "雾港来信.mkv", "归航", "")
	if code != http.StatusOK || out.State != "done" {
		t.Fatalf("切换前应该已经改完：%d %+v", code, out)
	}
	nextRenameBox(t, h)
	req := httptest.NewRequest("GET", "/api/v1/title/rename/"+out.ID, nil)
	req.SetPathValue("id", out.ID)
	rec := httptest.NewRecorder()
	a.titleRenameState(rec, req)
	var got renameOut
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.State != "failed" || got.Error.Code != "rename_changed" || got.Name != "雾港来信.mkv" {
		t.Fatalf("旧结果不能让页面跳到新连接上的文件：%s", rec.Body)
	}
	if a.news.Renames()[0].State != "done" {
		t.Fatal("查询时不能改写原连接已完成的记录")
	}
}
