package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 记录里先放 JPEG、再放 PNG，正文反过来引用。长注释让正文跨越第一个窗口。
func kindleFixture(t *testing.T, version uint32) (data, jpg, pic []byte) {
	t.Helper()
	var j, p bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 8, 8))
	if err := jpeg.Encode(&j, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&p, img); err != nil {
		t.Fatal(err)
	}
	text := []byte("<p>星海与灯塔</p><!--" + strings.Repeat("x", 128<<10) + "--><img recindex=2><img recindex=1>")
	const first = 112
	data = make([]byte, first+280)
	copy(data[60:], "BOOKMOBI")
	be := binary.BigEndian
	be.PutUint16(data[76:], 4)
	be.PutUint32(data[78:], first)
	h := data[first:]
	be.PutUint16(h, 1)
	be.PutUint32(h[4:], uint32(len(text)))
	be.PutUint16(h[8:], 1)
	be.PutUint16(h[10:], 4096)
	copy(h[16:], "MOBI")
	be.PutUint32(h[20:], 264)
	be.PutUint32(h[28:], 65001)
	be.PutUint32(h[36:], version)
	be.PutUint32(h[108:], 2)
	be.PutUint32(h[168:], 0xffffffff)
	for i, rec := range [][]byte{text, j.Bytes(), p.Bytes()} {
		be.PutUint32(data[86+i*8:], uint32(len(data)))
		data = append(data, rec...)
	}
	return data, j.Bytes(), p.Bytes()
}

func kindleLB(t *testing.T, srv *httptest.Server) *lb {
	t.Helper()
	t.Cleanup(srv.Close)
	st, err := store.Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	cfg := store.Lumibox{URL: srv.URL, Token: store.NewID(), ReadOnly: true,
		Libraries: store.Libraries{Comic: []string{"/漫画"}, Novel: []string{"/小说"}}}
	if err := st.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	return newLB(Options{Store: st})
}

func TestKindleReadPages(t *testing.T) {
	data, jpg, pic := kindleFixture(t, 8)
	text, _, _ := kindleFixture(t, 6)
	const comic = "?kind=comic&dir=/漫画&name=星海&part=第一卷.AZW3"
	var requests atomic.Int32
	var mtime atomic.Int64
	var replaced atomic.Bool
	mtime.Store(17)
	a := kindleLB(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/fs/list" {
			var entries []lumibox.Entry
			switch r.URL.Query().Get("path") {
			case "/漫画":
				entries = []lumibox.Entry{{Name: "星海", IsDir: true}}
			case "/漫画/星海":
				entries = []lumibox.Entry{{Name: "第一卷.AZW3", Size: int64(len(data)), Mtime: mtime.Load()}}
			case "/小说":
				entries = []lumibox.Entry{{Name: "星海.mobi", Size: int64(len(text))}}
			default:
				t.Errorf("意外目录 %s", r.URL.Path)
			}
			json.NewEncoder(w).Encode(map[string]any{"items": entries})
			return
		}
		body := data
		switch r.URL.Path {
		case "/d/漫画/星海/第一卷.AZW3":
		case "/d/小说/星海.mobi":
			body = text
		default:
			t.Errorf("意外路径 %s", r.URL.Path)
		}
		if r.Header.Get("Range") == "" {
			t.Error("不应请求整本书")
		}
		if n := requests.Add(1); n == 3 || n == 4 {
			start, end := len(data)-len(pic), len(data)
			if n == 4 {
				start, end = start-len(jpg), start
			}
			if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-%d", start, end-1) || r.Header.Get("If-Range") != `"v1"` {
				t.Errorf("翻页未使用图片对应的范围和版本 %s", r.Header.Get("Range"))
			}
		}
		w.Header().Set("ETag", `"v1"`)
		if replaced.Load() {
			w.Header().Set("ETag", `"v2"`)
		}
		w.Header().Set("Content-Type", "text/html")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	})))
	index := func() string {
		rec := call(a.pages, "GET", "/api/v1/pages"+comic, nil)
		var result struct {
			Count   int
			Version string
		}
		if json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Count != 2 || result.Version == "" {
			t.Fatalf("读取索引失败 %d %s", rec.Code, rec.Body)
		}
		return result.Version
	}
	v := index()
	if index() != v || requests.Load() != 2 {
		t.Fatalf("索引没有按窗口读取并缓存，请求 %d 次", requests.Load())
	}
	rec := call(a.page, "GET", "/api/v1/page"+comic+"&n=0&v="+v, nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), pic) {
		t.Fatalf("第一页 %d %d 字节", rec.Code, rec.Body.Len())
	}
	got, mime, err := a.pageBytes(t.Context(), "/漫画", "星海", "第一卷.AZW3", 1)
	if err != nil || mime != "image/jpeg" || !bytes.Equal(got, jpg) {
		t.Fatalf("第二页 %s %v", mime, err)
	}
	for _, q := range []string{"&n=2", "&n=-1", "&n=0&v=wrong"} {
		if rec := call(a.page, "GET", "/api/v1/page"+comic+q, nil); rec.Code != 404 {
			t.Errorf("错误页码或版本应被拒绝 %s", q)
		}
	}
	if requests.Load() != 4 {
		t.Fatalf("翻页多读了数据 %d", requests.Load())
	}
	progress := map[string]any{"kind": "comic", "dir": "/漫画", "name": "星海", "part": "第一卷.AZW3", "pos": 1, "total": 2}
	if rec := call(a.saveProgress, "PUT", "/api/v1/progress", progress); rec.Code != 200 {
		t.Fatalf("保存进度 %d %s", rec.Code, rec.Body)
	}
	if saved := a.o.Store.Get().Progress; len(saved) != 1 || saved[0].Part != "第一卷.AZW3" || saved[0].Pos != 1 {
		t.Fatal("阅读进度未绑定到当前卷和页")
	}
	if rec := call(a.text, "GET", "/api/v1/text?kind=novel&dir=/小说&name=星海.mobi", nil); rec.Code != 200 || rec.Body.String() != "星海与灯塔" {
		t.Fatalf("小说正文 %d %d 字节", rec.Code, rec.Body.Len())
	}
	replaced.Store(true)
	if rec := call(a.page, "GET", "/api/v1/page"+comic+"&n=1&v="+v, nil); rec.Code != 422 {
		t.Fatal("文件替换后仍按旧偏移读页")
	}
	if refreshed := index(); refreshed == v {
		t.Fatal("强标签变化后重新打开仍在沿用旧索引")
	} else {
		v = refreshed
	}
	a.cache.drop("list\x00" + a.o.Store.Lumibox().URL + "\x00/漫画/星海")
	mtime.Add(1)
	next := index()
	if next == v {
		t.Fatal("文件版本变化仍在沿用旧索引")
	}
	cfg := a.o.Store.Lumibox()
	cfg.Token = store.NewID()
	if err := a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	if index() == next {
		t.Fatal("连接切换仍在沿用旧索引")
	}
	cfg.Scopes = []string{"/小说"}
	if err := a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	if rec := call(a.pages, "GET", "/api/v1/pages"+comic, nil); rec.Code != 404 {
		t.Fatal("缩小权限后仍能取到索引")
	}
}

func TestKindleRejectsInvalid(t *testing.T) {
	for mode, code := range map[string]string{
		"加密": "kindle_encrypted", "压缩": "kindle_compression", "双格式": "kindle_hybrid", "忽略范围": "kindle_range",
		"错位": "kindle_range", "版本变化": "kindle_range", "错误图片": "bad_kindle", "范围无效": "kindle_range",
	} {
		t.Run(mode, func(t *testing.T) {
			data, _, pic := kindleFixture(t, 8)
			h := data[112:]
			be := binary.BigEndian
			switch mode {
			case "加密":
				data[112+13] = 1
			case "压缩":
				be.PutUint16(h, 17480)
			case "双格式":
				be.PutUint32(h[36:], 6) // 旧卷头声明了随后的 KF8，不能当成拆分后的独立书。
				be.PutUint32(h[20:], 240)
				be.PutUint32(h[128:], 0x40)
				copy(h[256:], "EXTH")
				be.PutUint32(h[260:], 24)
				be.PutUint32(h[264:], 1)
				be.PutUint32(h[268:], 121)
				be.PutUint32(h[272:], 12)
				be.PutUint32(h[276:], 2)
			case "错误图片":
				copy(data[len(data)-len(pic):], "<script>bad()</script>")
			}
			a := kindleLB(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/fs/list" {
					json.NewEncoder(w).Encode(map[string]any{"items": []lumibox.Entry{{Name: "书.azw3", Size: int64(len(data))}}})
					return
				}
				switch mode {
				case "范围无效":
					w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
					return
				case "忽略范围":
					w.Write(data)
					return
				case "错位":
					w.Header().Set("Content-Range", "bytes 1-65536/999999")
					w.WriteHeader(206)
					w.Write(data[:65536])
					return
				case "版本变化":
					w.Header().Set("ETag", `"v1"`)
					if r.Header.Get("If-Range") != "" {
						w.Header().Set("ETag", `"v2"`)
					}
				}
				http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
			})))
			rec := call(a.page, "GET", "/api/v1/page?kind=comic&name=书.azw3&n=0", nil)
			if rec.Code != 422 || !strings.Contains(rec.Body.String(), code) || strings.Contains(rec.Body.String(), "script") {
				t.Fatalf("错误诊断不匹配 %d %.200s", rec.Code, rec.Body.String())
			}
			if mode == "加密" || mode == "双格式" || mode == "压缩" {
				if rec := call(a.text, "GET", "/api/v1/text?kind=novel&name=书.azw3", nil); rec.Code != 422 || !strings.Contains(rec.Body.String(), code) {
					t.Fatal("小说错误诊断不匹配")
				}
			}
		})
	}
}

func TestKindleCancellation(t *testing.T) {
	data, _, _ := kindleFixture(t, 8)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var interrupt atomic.Bool
	interrupt.Store(true)
	a := kindleLB(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/fs/list" {
			json.NewEncoder(w).Encode(map[string]any{"items": []lumibox.Entry{{Name: "书.azw3", Size: int64(len(data))}}})
			return
		}
		if interrupt.Swap(false) {
			cancel()
			return
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	})))
	tg, err := a.lookup(ctx, "comic", "/漫画", "书.azw3")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.indexKindle(ctx, tg, tg.full); err != context.Canceled || len(a.bookReads) > 0 || len(a.slots) > 0 || len(a.bookIndexes.m) != 0 {
		t.Fatalf("取消读取后仍占用名额或残留索引 %v", err)
	}
	now := time.Now()
	b, err := a.indexKindle(t.Context(), tg, tg.full)
	if err != nil {
		t.Fatal(err)
	}
	if exp := a.bookIndexes.m[b.version].exp; exp.Before(now) || exp.After(time.Now().Add(listTTL)) {
		t.Fatal("没有修改时间和强标签时应缩短缓存时间")
	}
}

func TestKindleConcurrentIndex(t *testing.T) {
	data, _, _ := kindleFixture(t, 8)
	started := make(chan struct{})
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	block, release := context.WithCancel(ctx)
	defer release()
	var reads atomic.Int32
	a := kindleLB(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reads.Add(1) == 1 {
			close(started)
			select {
			case <-block.Done():
			case <-r.Context().Done():
				return
			}
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	})))
	cfg := a.o.Store.Lumibox()
	tg := target{c: lumibox.New(cfg.URL, cfg.Token), kind: "comic", dir: "/漫画", full: "/漫画/书.azw3",
		e: lumibox.Entry{Name: "书.azw3", Size: int64(len(data)), Mtime: 1}}
	f, err := a.kindleFile(ctx, tg, tg.full)
	if err != nil {
		t.Fatal(err)
	}
	open := func(c context.Context) <-chan error {
		done := make(chan error, 1)
		go func() {
			_, err := a.indexKindleFile(c, tg, f)
			done <- err
		}()
		return done
	}
	cover, cancel := context.WithCancel(ctx)
	defer cancel()
	first := open(cover)
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("未开始读取索引")
	}
	second := open(ctx)
	for {
		a.bookBuilds.mu.Lock()
		b := a.bookBuilds.m[f.version]
		joined := b != nil && b.waiters == 2
		a.bookBuilds.mu.Unlock()
		if joined {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("相同版本未共用任务")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-first; err != context.Canceled || reads.Load() != 1 {
		t.Fatalf("首个请求取消时重复读取 %d 次，错误 %v", reads.Load(), err)
	}

	// 原任务等待时，另一版本和另一文件都能用剩下的名额独立建索引。
	newer, other := tg, tg
	newer.e.Mtime++
	other.full, other.e.Name = "/漫画/另一本.azw3", "另一本.azw3"
	for _, target := range []target{newer, other} {
		if idx, err := a.indexKindle(ctx, target, target.full); err != nil || idx.version == f.version {
			t.Fatalf("不同版本或路径的任务未隔离 %v", err)
		}
	}
	release()
	if err := <-second; err != nil {
		t.Fatalf("首个请求取消影响了阅读器 %v", err)
	}
	if _, err := a.indexKindleFile(ctx, tg, f); err != nil || reads.Load() != 6 {
		t.Fatalf("三份索引应各读取两个窗口，共读取 %d 次，错误 %v", reads.Load(), err)
	}
	cfg.Token = store.NewID()
	if err := a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := a.indexKindleFile(ctx, tg, f); err != errNotFound {
		t.Fatalf("切换连接后仍可取旧索引 %v", err)
	}
}

func TestKindleIndexEviction(t *testing.T) {
	var c ttlCache
	for i := range 16 {
		c.putLimit(fmt.Sprint(i), i, time.Duration(i+1)*time.Minute, 16)
	}
	c.putLimit("0", 42, time.Hour, 16)
	if len(c.m) != 16 {
		t.Fatal("刷新已有条目时不应淘汰其他书")
	}
	c.putLimit("16", 16, time.Hour, 16)
	if _, ok := c.get("1"); ok || len(c.m) != 16 {
		t.Fatal("新增索引应只淘汰一条最早到期的记录")
	}
	if value, ok := c.get("0"); !ok || value != 42 {
		t.Fatal("误删了刚刷新的索引")
	}
}

// 模拟两本大漫画。只构造记录表、正文、首图和跳转页，其他区域连读都不允许。
func TestKindleSparseLargeComic(t *testing.T) {
	checkSparseLargeComic(t, 224<<20, 1200, 14, 1137)
	checkSparseLargeComic(t, 268<<20+512<<10, 1639, 13, 227)
}

func checkSparseLargeComic(t *testing.T, size int64, count, textRecords, page int) {
	t.Helper()
	const window = 64 << 10
	const query = "?kind=comic&dir=/漫画&name=星海.azw3"
	records := 1 + textRecords + count
	first := 80 + 8*records
	data, jpg, _ := kindleFixture(t, 8)
	head := make([]byte, window)
	copy(head, data[:78])
	h := head[first : first+280]
	copy(h, data[112:112+len(h)])
	be := binary.BigEndian
	be.PutUint16(head[76:], uint16(records))
	putOffset := func(i int, off int64) { be.PutUint32(head[78+i*8:], uint32(off)) }
	putOffset(0, int64(first))
	be.PutUint32(h[4:], uint32(window-first-len(h)))
	be.PutUint16(h[8:], uint16(textRecords))
	be.PutUint32(h[108:], uint32(1+textRecords))
	for i := range textRecords {
		putOffset(1+i, int64(first+len(h)+i*4096))
	}
	offset := func(i int) int64 { return window + int64(i)*(size-window)/int64(count) }
	var text strings.Builder
	for i := range count {
		putOffset(1+textRecords+i, offset(i))
		fmt.Fprintf(&text, "<img recindex=%d>", i+1)
	}
	copy(head[first+len(h):], text.String()+strings.Repeat(" ", window-first-len(h)-text.Len()))
	start, end := offset(page-1), offset(page)
	pic := make([]byte, end-start)
	copy(pic, jpg)
	var requests, transferred atomic.Int64
	a := kindleLB(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/fs/list" {
			json.NewEncoder(w).Encode(map[string]any{"items": []lumibox.Entry{{Name: "星海.azw3", Size: size, Mtime: 1}}})
			return
		}
		var body []byte
		var pos int64
		switch r.Header.Get("Range") {
		case fmt.Sprintf("bytes=0-%d", window-1):
			body = head
		case fmt.Sprintf("bytes=%d-%d", start, end-1):
			body, pos = pic, start
		case fmt.Sprintf("bytes=%d-%d", window, offset(1)-1):
			body, pos = pic[:offset(1)-window], window
		default:
			t.Errorf("不应读取其他范围 %s", r.Header.Get("Range"))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		requests.Add(1)
		transferred.Add(int64(len(body)))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", pos, pos+int64(len(body))-1, size))
		w.WriteHeader(http.StatusPartialContent)
		if n, err := w.Write(body); err != nil || n != len(body) {
			t.Errorf("范围响应不完整 %d %v", n, err)
		}
	})))
	rec := call(a.pages, "GET", "/api/v1/pages"+query, nil)
	var result struct {
		Count   int
		Version string
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Count != count || result.Version == "" || requests.Load() != 1 || transferred.Load() != window {
		t.Fatalf("索引异常 %s，%d 次请求，%d 字节", rec.Body, requests.Load(), transferred.Load())
	}
	rec = call(a.page, "GET", fmt.Sprintf("/api/v1/page%s&n=%d&v=%s", query, page-1, result.Version), nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" || !bytes.Equal(rec.Body.Bytes(), pic) ||
		requests.Load() != 2 || transferred.Load() != window+end-start {
		t.Fatalf("跳页异常，状态 %d，%d 次请求，%d 字节", rec.Code, requests.Load(), transferred.Load())
	}
	t.Logf("%d 页，索引 1 次 %d 字节，第 %d 页 1 次 %d 字节，累计 %d 次范围请求 %d 字节", count, window, page, end-start, requests.Load(), transferred.Load())
	for range 2 {
		rec = call(a.cover, "GET", "/api/v1/cover"+query, nil)
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" || requests.Load() != 3 || transferred.Load() != offset(1)+end-start {
			t.Fatalf("首图应只读一次且复用索引。状态 %d，共 %d 次请求 %d 字节", rec.Code, requests.Load(), transferred.Load())
		}
	}
	t.Logf("首次取封面增加 1 次范围请求 %d 字节，再次打开不发范围请求", offset(1)-window)
}

func TestKindleCoverPriorityAndScope(t *testing.T) {
	azw, jpg, pic := kindleFixture(t, 8)
	mobi, _, _ := kindleFixture(t, 6)
	bad := bytes.Clone(azw)
	copy(bad[len(bad)-len(pic):], "<html>bad</html>")
	book := func(name string) lumibox.Entry { return lumibox.Entry{Name: name, Size: int64(len(azw)), Mtime: 1} }
	var ranges atomic.Int32
	a := kindleLB(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/fs/list":
			var entries []lumibox.Entry
			switch r.URL.Query().Get("path") {
			case "/漫画":
				entries = []lumibox.Entry{book("星海.azw3"), book("星际.mobi"), book("同名.azw3"), {Name: "同名.jpg"}, {Name: "已设置", IsDir: true}, {Name: "分卷", IsDir: true}, book("损坏.azw3")}
			case "/漫画/已设置":
				entries = []lumibox.Entry{book("卷1.mobi"), {Name: "poster.jpg"}}
			case "/漫画/分卷":
				entries = []lumibox.Entry{book("卷10.azw3"), book("卷2.mobi")}
			case "/小说":
				entries = []lumibox.Entry{book("星海.azw3")}
			default:
				t.Errorf("意外目录 %q", r.URL.Query().Get("path"))
			}
			json.NewEncoder(w).Encode(map[string]any{"items": entries})
			return
		case "/t/漫画/同名.jpg", "/t/漫画/已设置/poster.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(jpg)
			return
		}
		var data []byte
		switch r.URL.Path {
		case "/d/漫画/星海.azw3":
			data = azw
		case "/d/漫画/星际.mobi", "/d/漫画/分卷/卷2.mobi":
			data = mobi
		case "/d/漫画/损坏.azw3":
			data = bad
		default:
			t.Errorf("不应请求 %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Range") == "" {
			t.Error("生成封面不应下载整本书")
		}
		ranges.Add(1)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	})))
	cfg := a.o.Store.Lumibox()
	items, _, err := a.collect(t.Context(), lumibox.New(cfg.URL, cfg.Token), "comic", []string{"/漫画"})
	if err != nil || len(items) != 6 || ranges.Load() != 0 {
		t.Fatal("列书架时不应直接读取漫画")
	}
	covers := map[string]string{}
	for _, it := range items {
		covers[it.ID] = it.Cover
	}
	check := func(name string, want []byte) {
		t.Helper()
		if covers[name] == "" {
			t.Fatalf("%q 没有书架封面入口", name)
		}
		rec := call(a.cover, "GET", covers[name], nil)
		if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), want) {
			t.Fatalf("%q 封面错误 %d", name, rec.Code)
		}
		if bytes.Equal(want, pic) && (rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Content-Type-Options") != "nosniff") {
			t.Error("生成的封面不能让浏览器在切换连接后继续使用")
		}
	}
	check("同名.azw3", jpg)
	check("已设置", jpg)
	if rec := call(a.cover, "GET", "/api/v1/cover?kind=novel&name=星海.azw3", nil); rec.Code != 404 || ranges.Load() != 0 {
		t.Fatal("已有封面或小说不应读取漫画首图")
	}
	check("星海.azw3", pic)
	check("星际.mobi", pic)
	check("分卷", pic)
	seen := ranges.Load()
	a.bookIndexes.reset()
	check("星海.azw3", pic)
	if ranges.Load() != seen {
		t.Fatal("同一连接和文件版本应复用已存封面")
	}
	cfg.Token = store.NewID()
	if err := a.o.Store.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	check("星海.azw3", pic)
	if ranges.Load() <= seen {
		t.Fatal("换令牌后不应复用旧连接的封面")
	}
	if rec := call(a.cover, "GET", covers["损坏.azw3"], nil); rec.Code != 404 || strings.Contains(rec.Body.String(), "html") {
		t.Fatal("非图片不能用作封面")
	}
}
