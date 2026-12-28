package lumibox

import (
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDownloadRedirectUsesLumiboxProxy(t *testing.T) {
	const file = "/影视/海港 ?#%+&.mkv"
	token := rand.Text()
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked.Store(true)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer other.Close()
	location := other.URL + "/private?ticket=" + rand.Text()
	for _, status := range []int{301, 302, 303, 307, 308} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer "+token ||
					r.Header.Get("Range") != "bytes=2-4" || r.Header.Get("If-Range") != `"revision"` {
					t.Error("下载的鉴权、路径或范围有误")
				}
				switch calls.Add(1) {
				case 1:
					if r.URL.Path != "/base/d"+file {
						t.Error("首次请求应使用下载入口")
					}
					http.Redirect(w, r, location, status)
				case 2:
					if r.URL.Path != "/base/p"+file {
						t.Error("需改用同一 Lumibox 的代理入口，保留原始文件路径")
					}
					w.Header().Set("ETag", `"revision"`)
					http.ServeContent(w, r, "", time.Time{}, strings.NewReader("abcdef"))
				default:
					t.Error("不应重复请求")
					http.Error(w, "", http.StatusBadRequest)
				}
			}))
			defer srv.Close()
			res, err := New(srv.URL+"/base", token).Download(t.Context(), file, "bytes=2-4", `"revision"`)
			if err != nil {
				t.Fatalf("同源代理应该可以下载，实际错误类型为 %T", err)
			}
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			if err != nil || res.StatusCode != 206 || res.Header.Get("Content-Range") != "bytes 2-4/6" || string(data) != "cde" || calls.Load() != 2 {
				t.Fatal("未取到请求的片段")
			}
		})
	}
	if leaked.Load() {
		t.Fatal("访问了重定向中的外部地址")
	}
}

func TestDownloadRetryBoundary(t *testing.T) {
	token, ticket := rand.Text(), rand.Text()
	for _, tc := range []struct{ first, second int }{
		{200, 0}, {304, 0}, {401, 0}, {403, 0}, {404, 0}, {416, 0}, {500, 0},
		{302, 302}, {302, 403}, {302, 404}, {302, 416},
	} {
		t.Run(strconv.Itoa(tc.first)+"-"+strconv.Itoa(tc.second), func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				status := tc.first
				switch calls.Add(1) {
				case 1:
					if r.URL.Path != "/d/片子.mp4" {
						t.Error("错误的首次下载地址")
					}
				case 2:
					if tc.second == 0 || r.URL.Path != "/p/片子.mp4" {
						t.Error("不应访问的地址")
						http.NotFound(w, r)
						return
					}
					status = tc.second
				default:
					t.Error("代理失败后不应再请求")
					http.NotFound(w, r)
					return
				}
				if status == 302 {
					w.Header().Set("Location", "/secret?ticket="+ticket)
					w.WriteHeader(status)
					io.WriteString(w, `{"error":{"message":"`+ticket+token+`"}}`)
					return
				}
				w.WriteHeader(status)
			}))
			defer srv.Close()
			res, err := New(srv.URL, token).Download(t.Context(), "/片子.mp4", "", "")
			if res != nil {
				defer res.Body.Close()
			}
			want, n := tc.first, int32(1)
			if tc.second != 0 {
				want, n = tc.second, 2
			}
			if calls.Load() != n {
				t.Fatalf("请求次数应为 %d，实际 %d", n, calls.Load())
			}
			if want == 200 {
				if err != nil || res == nil || res.StatusCode != 200 {
					t.Fatal("原本可直接下载的驱动不应受影响")
				}
				return
			}
			var e *Error
			if !errors.As(err, &e) || e.Status != want || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), ticket) {
				t.Fatal("应保留实际失败状态且不暴露重定向详情")
			}
		})
	}
}
