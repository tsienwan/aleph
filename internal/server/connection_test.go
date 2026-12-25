package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 相同网址，不同令牌看到不同的目录。模拟任务交出后停机，不能用新账号的同名文件判定成功。
func TestTitleRenameSwitchToken(t *testing.T) {
	for _, mode := range []string{"切换后重启", "切回后重启", "运行中切回"} {
		t.Run(mode, func(t *testing.T) {
			const dir, old, next = "/影视", "雾港来信.mkv", "归航.mkv"
			first, h, a := newRenames(t, map[string][]string{dir: {old}})
			second, _, _ := newRenames(t, map[string][]string{dir: {next}})
			first.hold = true
			oldToken, newToken := rand.Text(), rand.Text()
			var reads atomic.Int64
			box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/token" {
					reads.Add(1)
				}
				switch r.Header.Get("Authorization") {
				case "Bearer " + oldToken:
					first.l.mux.ServeHTTP(w, r)
				case "Bearer " + newToken:
					second.l.mux.ServeHTTP(w, r)
				default:
					w.WriteHeader(http.StatusForbidden)
				}
			}))
			t.Cleanup(box.Close)
			connect := func(token string) {
				b, _ := json.Marshal(map[string]string{"url": box.URL, "token": token})
				if rec := h.do("PUT", "/api/v1/settings/lumibox", string(b)); rec.Code != 200 || h.st.Lumibox().Token != token {
					t.Fatalf("切换未成功 HTTP %d", rec.Code)
				}
			}
			connect(oldToken)
			if rec := h.do("PUT", "/api/v1/settings/libraries", `{"video":["/影视"]}`); rec.Code != 200 {
				t.Fatal("配置媒体库未成功")
			}
			if err := h.st.Update(func(s *store.State) {
				s.Progress = []store.Progress{{Dir: dir, Kind: "video", Name: old, Pos: 2, Total: 8}}
			}); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("POST", "/api/v1/title/rename", strings.NewReader(`{"dir":"/影视","kind":"video","name":"雾港来信.mkv","title":"归航"}`))
			rec := httptest.NewRecorder()
			target, job, busy, ok := a.renameJob(t.Context(), rec, req)
			if !ok || busy || job.Connection == "" {
				t.Fatalf("准备失败 %d", rec.Code)
			}
			job.ID, job.URL, job.State, job.Started = store.NewID(), target.c.URL(), "running", time.Now().Unix()
			if !a.bookRename(t.Context(), rec, target, job) {
				t.Fatalf("未能登记改名 %d", rec.Code)
			}
			var err error
			if job.Task, err = sendRename(t.Context(), target.c, job); err != nil || job.Task != 1 {
				t.Fatalf("提交未成功 %v", err)
			}
			if err = a.news.PutRename(job); err != nil {
				t.Fatal(err)
			}
			reads.Store(0)
			connect(newToken)
			if mode != "切换后重启" {
				connect(oldToken)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			var got store.Rename
			current := h.st
			if mode == "运行中切回" {
				got = a.trackRename(ctx, target.c, job)
			} else {
				current, err = store.Open(h.dir, "")
				if err != nil {
					t.Fatal(err)
				}
				b := newLB(Options{Store: current})
				got = b.watchRename(ctx, b.news.Renames()[0])
			}
			if reads.Load() != 0 || got.State != "failed" || got.Error != "rename_changed" || current.Get().Progress[0].Name != old {
				t.Fatalf("旧任务不能使用新连接或移动进度：请求 %d 次，状态 %s/%s", reads.Load(), got.State, got.Error)
			}
		})
	}
}

// 旧请求在三个不同位置被延迟；新连接先返回了相同编号的任务。旧响应不能覆盖新连接的名称、计划和整理状态。
func TestResourceSwitch(t *testing.T) {
	for _, stage := range []string{"索引取种子", "下载已提交", "核对创建时间"} {
		t.Run(stage, func(t *testing.T) {
			v, _ := newSaving(t, &shelfOfWorks{})
			d := tidyDrive(t)
			second := newLoads(d)
			entered, release := make(chan struct{}), make(chan struct{})
			pause := func() {
				close(entered)
				select {
				case <-release:
				case <-time.After(5 * time.Second):
					t.Error("切换连接被网络请求阻塞")
				}
			}
			connect := func(url string) {
				if rec := call(v.a.connect, "PUT", "/api/v1/settings/lumibox", map[string]string{"url": url, "token": rand.Text()}); rec.Code != 200 || v.a.o.Store.Lumibox().URL != url {
					t.Fatalf("切换错误 HTTP %d", rec.Code)
				}
			}
			if stage == "索引取种子" {
				v.mux.HandleFunc("GET /t/r1", func(w http.ResponseWriter, r *http.Request) { pause(); w.Write([]byte("d4:infod4:name1:xee")) })
			} else {
				first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					rec := httptest.NewRecorder()
					v.d.Config.Handler.ServeHTTP(rec, r)
					if stage == "下载已提交" && r.URL.Path == "/api/v1/fs/offline/torrent" || stage == "核对创建时间" && r.URL.Path == "/api/v1/tasks/1" {
						pause()
					}
					w.WriteHeader(rec.Code)
					w.Write(rec.Body.Bytes())
				}))
				t.Cleanup(first.Close)
				connect(first.URL)
			}
			order := func(title, link string) *httptest.ResponseRecorder {
				return v.get(v.found(title, link), map[string]any{"dst": "/影视", "save": map[string]any{"kind": "movie", "title": title, "folder": title}})
			}
			ch := make(chan *httptest.ResponseRecorder, 1)
			go func() { ch <- order("旧实例资源", "") }()
			select {
			case <-entered:
			case r := <-ch:
				t.Fatalf("提交提前返回 HTTP %d", r.Code)
			case <-time.After(5 * time.Second):
				t.Fatal("没有等到资源请求")
			}
			connect(d.URL)
			newer := order("新实例资源", testMagnet)
			before := v.a.plansFor(d.URL)["1"]
			close(release)
			older := <-ch
			if newer.Code != 200 || len(second.sent()) != 1 || before.Folder != "新实例资源" {
				t.Fatalf("新网盘没收到应有的任务：%d", newer.Code)
			}
			wantCode, wantSent := "download_changed", 1
			if stage == "索引取种子" {
				wantCode, wantSent = "download_stale", 0
			}
			if older.Code != http.StatusConflict || !strings.Contains(older.Body.String(), wantCode) || len(v.l.sent()) != wantSent {
				t.Fatalf("旧任务提交或提示不对：%d，%s，实际提交 %d 次", older.Code, older.Body, len(v.l.sent()))
			}
			if v.a.plansFor(d.URL)["1"] != before || v.a.news.TaskName(before.Connection, 1) != "新实例资源" {
				t.Fatal("旧请求覆盖了新网盘同编号的计划或任务名")
			}
		})
	}
}
