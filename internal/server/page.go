package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// 直接看 Agent 做的网页是什么效果。
//
// 网页是 Agent 写的，也可能照着别处的内容写，里面的脚本不能信。所以它永远不和 Aleph 的页面混在一起：
//   - 发出去时带 sandbox（没有 allow-same-origin）：浏览器把它当成一个没有来源的陌生网站，
//     读不到 Aleph 的登录、存储和页面，向 Aleph 发的请求也读不到结果（写请求还过不了 guard 的同源检查）；
//   - 只能放在框里看：要么在 Aleph 的预览里，要么在 page=tab 的空壳页里。外面那一页的策略不让框跳到别的网站；
//   - 默认不连外面：自带的脚本和样式照常运行，别的网站上的东西一律不加载；看的人点了“加载”（net=1）才放开脚本、样式、图片、字体和音视频，
//     脚本自己发请求始终不行。
//
// 能这样看的只有认出来是网页的文件，和回答里的网页代码（putPage，只在内存里放一会儿）。

const (
	maxPageHTML = 4 << 20
	pageSandbox = "allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox"
)

// pageShim 补上隔离以后缺的几样：没有来源的页面一碰 localStorage、cookie 就报错，整页脚本跟着停，所以换成只在内存里的；
// 普通链接在框里跳不走，改成在新标签页打开。
const pageShim = `<script>(()=>{const mem=()=>{const m=new Map();return{getItem:k=>m.get(String(k))??null,setItem(k,v){m.set(String(k),String(v))},removeItem(k){m.delete(String(k))},clear(){m.clear()},key:i=>[...m.keys()][i]??null,get length(){return m.size}}};` +
	`for(const k of["localStorage","sessionStorage"])try{window[k]}catch{Object.defineProperty(window,k,{value:mem(),configurable:true})}` +
	`try{document.cookie}catch{Object.defineProperty(document,"cookie",{get:()=>"",set(){},configurable:true})}` +
	`addEventListener("click",e=>{const a=e.target instanceof Element&&e.target.closest("a[href]");if(a&&!a.target&&/^https?:/i.test(a.getAttribute("href"))){a.target="_blank";a.rel="noopener noreferrer"}},true)})()</script>`

// pageHeads 是脚本能插进去的位置，前面的优先：要赶在网页自己的脚本之前，又不能插到 doctype 前面（排版会变）。
var pageHeads = []*regexp.Regexp{
	regexp.MustCompile(`(?i)<head(?:\s[^>]*)?>`),
	regexp.MustCompile(`(?i)<html(?:\s[^>]*)?>`),
	regexp.MustCompile(`(?i)<!doctype[^>]*>`),
}

func withShim(data []byte) []byte {
	at := 0
	for _, re := range pageHeads {
		if m := re.FindIndex(data); m != nil {
			at = m[1]
			break
		}
	}
	return bytes.Join([][]byte{data[:at], []byte(pageShim), data[at:]}, nil)
}

func pageCSP(net bool) string {
	src := ""
	if net {
		src = " https:"
	}
	return "sandbox " + pageSandbox + "; default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' data: blob:" + src +
		"; style-src 'unsafe-inline' data:" + src + "; img-src data: blob:" + src + "; font-src data:" + src + "; media-src data: blob:" + src +
		"; worker-src blob:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"
}

// servePage 按 page 参数发出一个网页：1 是网页本身，只给框用；tab 是在新标签页里看时套在外面的空壳。
func servePage(w http.ResponseWriter, r *http.Request, name string, data []byte) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	q := r.URL.Query()
	if q.Get("page") == "tab" {
		q.Set("page", "1")
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		w.Write([]byte(`<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + html.EscapeString(name) +
			`</title><style>html,body{height:100%;margin:0;background:#fff}iframe{display:block;width:100%;height:100%;border:0}</style><iframe sandbox="` + pageSandbox +
			`" title="` + html.EscapeString(name) + `" src="` + html.EscapeString(r.URL.EscapedPath()+"?"+q.Encode()) + `"></iframe>`))
		return
	}
	h.Set("Content-Security-Policy", pageCSP(q.Get("net") == "1"))
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Content-Type", "text/html") // 不是 UTF-8 的让浏览器照网页里写的编码认
	if utf8.Valid(data) {
		h.Set("Content-Type", "text/html; charset=utf-8")
		data = withShim(data)
	}
	w.Write(data)
}

// putPage 收下回答里的一段网页代码，给一个编号；同一段代码编号相同。只放在内存里，过一会儿丢掉。
func (c *chat) putPage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		HTML string `json:"html"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*maxPageHTML))
	if err := dec.Decode(&in); err != nil || strings.TrimSpace(in.HTML) == "" || len(in.HTML) > maxPageHTML {
		writeErr(w, http.StatusBadRequest, "bad_page", "这段网页是空的，或者太长了。")
		return
	}
	sum := sha256.Sum256([]byte(in.HTML))
	id := hex.EncodeToString(sum[:16])
	c.pages.put(&linkFile{key: id, name: "page.html", typ: "text/html", data: []byte(in.HTML), at: time.Now()})
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (c *chat) page(w http.ResponseWriter, r *http.Request) {
	f := c.pages.get(r.PathValue("id"))
	if f == nil {
		writeErr(w, http.StatusNotFound, "page_gone", "这个预览过期了，回到对话里再点一次。")
		return
	}
	if r.URL.Query().Has("page") {
		servePage(w, r, f.name, f.data)
		return
	}
	fileHeaders(w.Header(), f.name, f.typ)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.data))
}
