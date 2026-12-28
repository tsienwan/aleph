package bookcatalog

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// 第一次响应声明完整长度，模拟在读到一半时断流。
func TestBookInterruptedTransfer(t *testing.T) {
	for _, tc := range []struct {
		name, etag string
		status     int
		span       string
		ok         bool
	}{
		{"同一文件", `"v1"`, 206, "bytes 3-5/6", true},
		{"已更换", `"v2"`, 206, "bytes 3-5/6", false},
		{"字节错位", `"v1"`, 206, "bytes 2-4/6", false},
		{"忽略范围", `"v1"`, 200, "", false},
		{"弱标记", `W/"v1"`, 206, "bytes 3-5/6", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				w.Header().Set("Content-Type", "text/plain")
				if r.Header.Get("Accept-Encoding") != "identity" {
					t.Error("续传必须使用原始字节")
				}
				if n == 1 {
					w.Header().Set("Content-Length", "6")
					w.Header().Set("ETag", `"v1"`)
					if tc.name == "弱标记" {
						w.Header().Set("ETag", tc.etag)
					}
					w.Header().Set("Accept-Ranges", "bytes")
					fmt.Fprint(w, "abc")
					return
				}
				if n > 2 || r.Header.Get("Range") != "bytes=3-" || r.Header.Get("If-Range") != `"v1"` {
					t.Error("重复重试或没有绑定原标记")
				}
				w.Header().Set("ETag", tc.etag)
				w.Header().Set("Content-Range", tc.span)
				w.Header().Set("Content-Length", "3")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, "def")
			}))
			defer srv.Close()
			c, err := newCatalog(srv.Client(), srv.URL, "", "")
			if err != nil {
				t.Fatal(err)
			}
			b := Book{Format: "txt", Href: srv.URL + "/book.txt", acquisition: srv.URL + "/book.txt"}
			reader, n, err := c.Download(t.Context(), b)
			if err != nil || n != 6 {
				t.Fatal("初始请求错误")
			}
			defer reader.Close()
			data, err := io.ReadAll(reader)
			if tc.ok && (err != nil || string(data) != "abcdef") || !tc.ok && (err == nil || string(data) != "abc") {
				t.Fatalf("错误拼接文件 %q %v", data, err)
			}
			if tc.name == "弱标记" && calls.Load() != 1 {
				t.Fatal("弱标记不能续传")
			}
		})
	}
}
