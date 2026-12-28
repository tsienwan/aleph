package server

import (
	"compress/gzip"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
)

// 前端的文本文件在构建时就压缩好了（web/scripts/compress.mjs）：每个文件旁边有一份 .br 和一份 .gz。
// 这里按浏览器支持的方式直接发压缩好的那一份，运行时不用现压。

var preTypes = map[string]string{
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".html":        "text/html; charset=utf-8",
	".svg":         "image/svg+xml",
	".json":        "application/json",
	".webmanifest": "application/manifest+json",
	".glb":         "model/gltf-binary",        // 小葵的模型：网格数据压得动（2.7 MB → Brotli 约 0.8 MB）
	".bin":         "application/octet-stream", // 小葵的动作
}

// accepts 判断 Accept-Encoding 里有没有某种压缩方式（写了 q=0 的不算）。
func accepts(header, enc string) bool {
	for _, part := range strings.Split(header, ",") {
		name, q, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(name), enc) {
			q = strings.ReplaceAll(strings.TrimSpace(q), " ", "")
			return q != "q=0" && q != "q=0.0"
		}
	}
	return false
}

// servePre 发预先压缩好的文件；没有合适的那一份时返回 false，由调用方原样发送。
func servePre(w http.ResponseWriter, r *http.Request, root fs.FS, name string) bool {
	ctype := preTypes[path.Ext(name)]
	if ctype == "" {
		return false
	}
	w.Header().Add("Vary", "Accept-Encoding")
	ae := r.Header.Get("Accept-Encoding")
	for _, enc := range [][2]string{{"br", ".br"}, {"gzip", ".gz"}} {
		if !accepts(ae, enc[0]) {
			continue
		}
		b, err := fs.ReadFile(root, name+enc[1])
		if err != nil {
			continue
		}
		h := w.Header()
		h.Set("Content-Type", ctype)
		h.Set("Content-Encoding", enc[0])
		h.Set("Content-Length", strconv.Itoa(len(b)))
		if r.Method != http.MethodHead {
			w.Write(b)
		}
		return true
	}
	return false
}

// static 提供嵌入的前端：存在的文件原样返回（有压缩好的就发压缩好的），其余路径交给单页应用的 index.html。
// hosts 说来的这个人看不看得到主机：登录了、而且没有收起来。没登录时应用清单里不提主机。
func static(root fs.FS, hosts func(*http.Request) bool) http.Handler {
	if root == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "前端还没有构建：先在 web 目录里运行 npm run build", http.StatusServiceUnavailable)
		})
	}
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" {
			if info, err := fs.Stat(root, name); err == nil && !info.IsDir() {
				switch {
				case strings.HasPrefix(name, "assets/"):
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // 文件名带哈希
				case name == "sw.js", name == "index.html", name == "assets.json":
					// 这些入口决定了加载哪一版前端。离线副本只交给 service worker 管。
					w.Header().Set("Cache-Control", "no-store")
				default:
					w.Header().Set("Cache-Control", "no-cache")
				}
				if name == "manifest.webmanifest" && manifest(w, r, root, name, hosts(r)) {
					return
				}
				if !servePre(w, r, root, name) {
					files.ServeHTTP(w, r)
				}
				return
			}
		}
		// 带哈希的文件没有就是没有（多半是旧版本的）：回 404，不能拿 index.html 顶替，否则会被当成脚本存下来。
		if strings.HasPrefix(name, "assets/") || strings.HasPrefix(name, "pdfjs/") {
			http.NotFound(w, r)
			return
		}
		// 其余的地址都是页面里的路由，交给前端。
		w.Header().Set("Cache-Control", "no-store")
		if !servePre(w, r, root, "index.html") {
			http.ServeFileFS(w, r, root, "index.html")
		}
	})
}

// gzipBody 在浏览器支持时把响应体现压成 gzip，用在小说正文这类大段文本上。返回的函数要在写完之后调用。
func gzipBody(w http.ResponseWriter, r *http.Request) (out interface{ Write([]byte) (int, error) }, done func()) {
	w.Header().Add("Vary", "Accept-Encoding")
	if !accepts(r.Header.Get("Accept-Encoding"), "gzip") {
		return w, func() {}
	}
	w.Header().Set("Content-Encoding", "gzip")
	zw, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	return zw, func() { zw.Close() }
}
