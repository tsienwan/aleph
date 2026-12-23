package server

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

func TestTakeMade(t *testing.T) {
	for _, x := range []struct {
		name, text string
		worked     bool
		clean      string
		paths      string
		auto       string
	}{
		{"记号单独一行", "做好了。\n\nMEDIA:/opt/data/out/汇报.pptx\n- MEDIA:/opt/data/out/图.png\n\n看看行不行", true, "做好了。\n\n看看行不行", "/opt/data/out/汇报.pptx /opt/data/out/图.png", "/opt/data/out/汇报.pptx /opt/data/out/图.png"},
		{"只有记号", "MEDIA:/tmp/a.png", false, "", "/tmp/a.png", "/tmp/a.png"},
		{"记号在句子里", "文件：`MEDIA:/tmp/a.pdf`，请看", true, "文件：a.pdf，请看", "/tmp/a.pdf", "/tmp/a.pdf"},
		{"带空格的路径", "MEDIA:\"/tmp/my report.pdf\"\nMEDIA:/tmp/an other.docx", true, "", "/tmp/my report.pdf|/tmp/an other.docx", "/tmp/my report.pdf|/tmp/an other.docx"},
		{"只写了路径", "截图存在 `/opt/data/cache/scratch/google.png`。", true, "截图存在 `/opt/data/cache/scratch/google.png`。", "/opt/data/cache/scratch/google.png", "/opt/data/cache/scratch/google.png"},
		{"没用工具就不自动取", "你说的是 /data/a.pdf 吗？", false, "你说的是 /data/a.pdf 吗？", "/data/a.pdf", ""},
		{"有记号时只取带记号的", "读了 /data/in.pdf，写成\nMEDIA:/data/out.pdf", true, "读了 /data/in.pdf，写成", "/data/in.pdf /data/out.pdf", "/data/out.pdf"},
		{"先提到再给记号", "写到 /data/out.pdf 了\nMEDIA:/data/out.pdf", true, "写到 /data/out.pdf 了", "/data/out.pdf", "/data/out.pdf"},
		{"列目录不自动取", "/d/1.pdf /d/2.pdf /d/3.pdf /d/4.pdf /d/5.pdf", true, "/d/1.pdf /d/2.pdf /d/3.pdf /d/4.pdf /d/5.pdf", "/d/1.pdf /d/2.pdf /d/3.pdf /d/4.pdf /d/5.pdf", ""},
		{"链接写法", "见[周报](sandbox:/mnt/data/周报.docx)。\n![图](file:///tmp/x.jpg)\n完", true, "见周报。\n完", "/mnt/data/周报.docx /tmp/x.jpg", "/mnt/data/周报.docx /tmp/x.jpg"},
		{"家目录", "~/out/表.xlsx 好了", true, "~/out/表.xlsx 好了", "~/out/表.xlsx", "~/out/表.xlsx"},
		{"网址不算", "见 https://example.com/a.pdf 和 http://example.com:80/b/c.png", true, "见 https://example.com/a.pdf 和 http://example.com:80/b/c.png", "", ""},
		{"代码块里不算", "```sh\ncp /tmp/a.pdf /tmp/b.pdf\nMEDIA:/tmp/c.pdf\n```\n完", true, "```sh\ncp /tmp/a.pdf /tmp/b.pdf\nMEDIA:/tmp/c.pdf\n```\n完", "", ""},
		{"没写完的代码块", "```\n/tmp/a.pdf", true, "```\n/tmp/a.pdf", "", ""},
		{"别的扩展名不算", "/tmp/a.pdf.bak /tmp/run.sh /tmp/auth.json /tmp/a.pdfx", true, "/tmp/a.pdf.bak /tmp/run.sh /tmp/auth.json /tmp/a.pdfx", "", ""},
		{"不能取的地方：记号去掉，但不取", "好\nMEDIA:/etc/x.txt\nMEDIA:/data/.ssh/k.png\nMEDIA:/a/../etc/x.txt\nMEDIA:/data/.config/app/conf.json\nMEDIA:/opt/data/config.yaml\nMEDIA:/work/.env", true, "好", "/etc/x.txt /data/.ssh/k.png /a/../etc/x.txt /data/.config/app/conf.json /opt/data/config.yaml /work/.env", ""},
		{"不能取的地方：没有记号就当普通文字", "看 /etc/x.txt 和 /data/.config/app/a.txt", true, "看 /etc/x.txt 和 /data/.config/app/a.txt", "", ""},
		{"浏览器截图放在隐藏目录里", "看：\n\nMEDIA:/opt/data/home/.config/browser-harness/tmp/p-1/shot.png", true, "看：", "/opt/data/home/.config/browser-harness/tmp/p-1/shot.png", "/opt/data/home/.config/browser-harness/tmp/p-1/shot.png"},
		{"带记号的什么类型都行", "MEDIA:/out/data.json\n- `MEDIA:/out/run.py`\nMEDIA:/out/Dockerfile\nMEDIA:/out/a.tar.gz", true, "", "/out/data.json /out/run.py /out/Dockerfile /out/a.tar.gz", "/out/data.json /out/run.py /out/Dockerfile /out/a.tar.gz"},
		{"一行里有两个", "MEDIA:/out/data.json 和 /out/b.pdf。", true, "data.json 和 /out/b.pdf。", "/out/data.json /out/b.pdf", "/out/data.json"},
		{"句末的标点不算", "在 MEDIA:/out/data.json.", true, "在 data.json.", "/out/data.json", "/out/data.json"},
		{"在讲写法", "单独写一行 MEDIA:/绝对路径 就行，或者 MEDIA:<路径>", true, "单独写一行 MEDIA:/绝对路径 就行，或者 MEDIA:<路径>", "", ""},
		{"句末的点", "在 /tmp/a.txt.", true, "在 /tmp/a.txt.", "/tmp/a.txt", "/tmp/a.txt"},
		{"没有文件", "你好\n\n\n\n世界", true, "你好\n\n\n\n世界", "", ""},
	} {
		sep := " "
		if strings.Contains(x.paths, "|") {
			sep = "|"
		}
		clean, made, auto := takeMade(x.text, x.worked)
		var paths []string
		for _, m := range made {
			paths = append(paths, m.Path)
			if m.Name != m.Path[strings.LastIndex(m.Path, "/")+1:] {
				t.Errorf("%s：名字不对 %+v", x.name, m)
			}
		}
		if clean != x.clean || strings.Join(paths, sep) != x.paths || strings.Join(auto, sep) != x.auto {
			t.Errorf("%s：\n文字 %q\n文件 %q\n自动 %q", x.name, clean, paths, auto)
		}
	}
	long := strings.Repeat("MEDIA:/d/x.png\n", 3)
	for i := range 20 {
		long += fmt.Sprintf("MEDIA:/d/%d.png\n", i)
	}
	if _, made, auto := takeMade(long, true); len(made) != maxMade || len(auto) != maxMade {
		t.Errorf("文件个数没有限制：%d %d", len(made), len(auto))
	}
}

func TestParseFiles(t *testing.T) {
	enc := func(s string) string {
		return "![image](data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(s)) + ")"
	}
	out := "FILE 1 10\nPART " + enc("hello") + "\nPART " + enc("world") + "\nFILE 2 gone\nFILE 3 big\nFILE 4 later\n" +
		"FILE 5 9\nPART " + enc("短了") + "\nFILE 6 " + enc("直接给的") + "\nFILE 7 MEDIA:/tmp/x.png\nFILE 99 3\nPART " + enc("abc") + "\n"
	g := parseFiles(out, 8)
	want := []got{{data: []byte("helloworld")}, {state: "gone"}, {state: "big"}, {}, {state: "failed"}, {data: []byte("直接给的")}, {state: "failed"}, {state: "failed"}}
	for i := range want {
		if g[i].state != want[i].state || !bytes.Equal(g[i].data, want[i].data) {
			t.Errorf("第 %d 个：%q %q", i+1, g[i].state, g[i].data)
		}
	}
}

func zipOf(t *testing.T, names ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range names {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("<x/>"))
	}
	z.Close()
	return b.Bytes()
}

func TestFileType(t *testing.T) {
	for _, x := range []struct {
		name, want string
		data       []byte
	}{
		{"a.png", "image/png", []byte("\x89PNG\r\n\x1a\n0000")},
		{"假的.png", "text/plain", []byte("<html><script>alert(1)</script></html>")},
		{"a.html", "text/html", []byte("<!doctype html><h1>x</h1>")},
		{"a.json", "text/plain", []byte("{\"a\":1}")},
		{"a.epub", "application/epub+zip", zipOf(t, "mimetype", "META-INF/container.xml")},
		{"a.mp3", "audio/mpeg", []byte{0xff, 0xf3, 0x44, 0xc4, 0, 0}},
		{"a.ogg", "audio/ogg", []byte("OggS\x00\x02aaaa")},
		{"a.flac", "audio/flac", []byte("fLaC\x00\x00")},
		{"a.m4a", "audio/mp4", []byte("\x00\x00\x00\x20ftypM4A \x00\x00\x00\x00M4A mp42isom\x00\x00\x00\x00")},
		{"a.mov", "video/mp4", []byte("\x00\x00\x00\x14ftypqt  \x00\x00\x02\x00qt  ")},
		{"a.avif", "image/avif", []byte("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00avifmif1")},
		{"a.heic", "application/octet-stream", []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic")},
		{"a.svg", "image/svg+xml", []byte("<svg xmlns='http://www.w3.org/2000/svg'/>")},
		{"a.txt", "application/pdf", []byte("%PDF-1.7\n")},
		{"a.pptx", zipParts["ppt/presentation.xml"], zipOf(t, "[Content_Types].xml", "ppt/presentation.xml")},
		{"a.docx", zipParts["word/document.xml"], zipOf(t, "word/document.xml")},
		{"a.xlsx", zipParts["xl/workbook.xml"], zipOf(t, "xl/workbook.xml")},
		{"假的.docx", "application/zip", zipOf(t, "a.txt")},
		{"a.csv", "text/csv", []byte("a,b\n1,2\n")},
		{"a.md", "text/markdown", []byte("# 标题")},
		{"a.md", "application/octet-stream", []byte{1, 2, 0, 3, 0xff}},
	} {
		if got := fileType(x.name, x.data); got != x.want {
			t.Errorf("%s：得到 %s，应该是 %s", x.name, got, x.want)
		}
	}
}

// 发给 Hermes 的那条命令在真的 shell 里跑一遍：分段、缺文件、太大、总量超了、路径里有引号和空格。
func TestCopyCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("命令在 Hermes 那台机器上跑，不会是 Windows")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("没有 sh")
	}
	dir := t.TempDir()
	write := func(name string, n int) (string, []byte) {
		b := bytes.Repeat([]byte("Aleph 的示例内容\n"), n/20+1)[:n]
		p := filepath.ToSlash(filepath.Join(dir, name))
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p, b
	}
	a, da := write("it's $(touch pwned) `x` 报告.pdf", 1234)
	b, db := write("大一点.pptx", madePart*2+77)
	big, _ := write("big.zip", maxAttachSize+1)
	later, _ := write("later.zip", maxAttachSize-madePart)
	prompt := copyPrompt([]string{a, b, dir + "/none.pdf", big, later})
	_, cmdline, _ := strings.Cut(prompt, "\n\n")
	cmd := exec.Command(sh, "-c", cmdline)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TMPDIR="+dir)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	// 像 Hermes 那样把 MEDIA 换成内容
	out := regexp.MustCompile(`MEDIA:(\S+)`).ReplaceAllStringFunc(string(raw), func(s string) string {
		data, err := os.ReadFile(strings.TrimPrefix(s, "MEDIA:"))
		if err != nil || len(data) > 5<<20 {
			t.Fatalf("%s：%v，%d 字节", s, err, len(data))
		}
		return "![image](data:image/png;base64," + base64.StdEncoding.EncodeToString(data) + ")"
	})
	g := parseFiles(out, 5)
	if !bytes.Equal(g[0].data, da) || !bytes.Equal(g[1].data, db) || g[2].state != "gone" || g[3].state != "big" || g[4].state != "" || g[4].data != nil {
		t.Fatalf("取回来的不对：%d %d %q %q %q\n%.600s", len(g[0].data), len(g[1].data), g[2].state, g[3].state, g[4].state, raw)
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
		t.Fatal("路径里的命令被执行了")
	}
	if got := shellPath("~/a b.pdf"); got != `"$HOME"/'a b.pdf'` {
		t.Fatalf("家目录写错了：%s", got)
	}
}

// madeHermes 是带文件的假 Hermes：每轮回答 reply；单独问的话按 files 里的内容把文件带出来。
type madeHermes struct {
	*httptest.Server
	mu      sync.Mutex
	reply   string
	files   map[string][]byte
	guide   string
	asks    []string
	open    map[string]bool // 还没删的临时会话
	approve bool            // 单独问时停下来等批准
	stopped []string
	gate    chan struct{}
}

func newMadeHermes(t *testing.T) *madeHermes {
	f := &madeHermes{files: map[string][]byte{}, open: map[string]bool{}}
	event := func(w http.ResponseWriter, name string, v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"data":[]}`) })
	mux.HandleFunc("POST /v1/runs", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Guide string `json:"instructions"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		f.guide = in.Guide
		f.mu.Unlock()
		fmt.Fprint(w, `{"run_id":"run-1"}`)
	})
	mux.HandleFunc("GET /v1/runs/run-1/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, v := range []map[string]any{{"event": "tool.started", "tool": "terminal", "tool_call_id": "t1"}, {"event": "run.completed", "output": f.reply}} {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
	})
	mux.HandleFunc("POST /v1/runs/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.stopped = append(f.stopped, r.PathValue("id"))
		f.mu.Unlock()
		fmt.Fprint(w, `{}`)
	})
	mux.HandleFunc("POST /api/sessions", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID, Title string }
		json.NewDecoder(r.Body).Decode(&in)
		if in.ID == "" || in.Title == "" {
			t.Errorf("临时会话要有编号和标题：%+v", in)
		}
		f.mu.Lock()
		f.open[in.ID] = true
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{}`)
	})
	mux.HandleFunc("DELETE /api/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		delete(f.open, r.PathValue("id"))
		f.mu.Unlock()
		fmt.Fprint(w, `{}`)
	})
	mux.HandleFunc("POST /api/sessions/{id}/chat/stream", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Message string }
		json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		f.asks = append(f.asks, in.Message)
		files, approve, gate := f.files, f.approve, f.gate
		f.mu.Unlock()
		if gate != nil {
			<-gate
		}
		w.Header().Set("Content-Type", "text/event-stream")
		event(w, "run.started", map[string]any{"run_id": "run-ask"})
		fmt.Fprint(w, ": keepalive\n\n")
		if approve {
			event(w, "approval.request", map[string]any{"run_id": "run-ask", "command": "mv"})
			return
		}
		img := func(b []byte) string {
			return "![image](data:image/png;base64," + base64.StdEncoding.EncodeToString(b) + ")"
		}
		var out strings.Builder
		for i, m := range regexp.MustCompile(`(?m)^FILE \d+ MEDIA:"(.+)"$`).FindAllStringSubmatch(in.Message, -1) {
			if b, ok := files[m[1]]; ok && len(b) <= 5<<20 {
				fmt.Fprintf(&out, "FILE %d %s\n", i+1, img(b))
			} else {
				fmt.Fprintf(&out, "FILE %d MEDIA:%q\n", i+1, m[1])
			}
		}
		for i, m := range regexp.MustCompile(`(?m)^give '(.+)'$`).FindAllStringSubmatch(in.Message, -1) {
			b, ok := files[m[1]]
			if !ok {
				fmt.Fprintf(&out, "FILE %d gone\n", i+1)
				continue
			}
			fmt.Fprintf(&out, "FILE %d %d\n", i+1, len(b))
			for part := range slices.Chunk(b, madePart) {
				fmt.Fprintf(&out, "PART %s\n", img(part))
			}
		}
		event(w, "assistant.completed", map[string]any{"content": out.String()})
		event(w, "done", map[string]any{})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func (f *madeHermes) set(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

type madeItem struct {
	At   int64        `json:"at"`
	Made []store.Made `json:"made"`
}

func TestMadeFiles(t *testing.T) {
	f := newMadeHermes(t)
	h := newHarness(t)
	if rec := h.do("PUT", "/api/v1/settings/hermes", `{"url":"`+f.URL+`","key":"k"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接失败：%d %s", rec.Code, rec.Body)
	}
	list := func(chat string) []madeItem {
		var out struct{ Messages []madeItem }
		json.Unmarshal(h.do("GET", "/api/v1/chats/made?chat="+chat, "").Body.Bytes(), &out)
		return out.Messages
	}
	// settled 等到最后一条回答里的文件都有了结果
	settled := func(chat string, n int) madeItem {
		t.Helper()
		for range 300 {
			if l := list(chat); len(l) == n && !slices.ContainsFunc(l[n-1].Made, func(m store.Made) bool { return m.State == "loading" }) {
				return l[n-1]
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("文件一直没取完：%+v", list(chat))
		return madeItem{}
	}
	say := func(chat, reply string) string {
		t.Helper()
		f.set(func() { f.reply = reply })
		rec := h.do("POST", "/api/v1/chats/send", fmt.Sprintf(`{"chat":%q,"text":"做一份"}`, chat))
		var out struct{ Chat string }
		json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != http.StatusOK {
			t.Fatalf("发消息失败：%d %s", rec.Code, rec.Body)
		}
		return out.Chat
	}

	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 200)...)
	pptx := zipOf(t, "ppt/presentation.xml")
	pdf := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("x"), madePart+10)...)
	f.set(func() {
		f.files = map[string][]byte{"/out/图.png": png, "/out/汇报.pptx": pptx, "/out/周报.pdf": pdf}
		f.gate = make(chan struct{})
	})

	// 一、带记号的自动取来；取的时候页面看得到“正在取”，记号从文字里去掉
	id := say("", "做好了。\nMEDIA:/out/图.png\nMEDIA:/out/汇报.pptx\nMEDIA:/out/周报.pdf\nMEDIA:/out/没有.docx")
	for range 300 {
		if l := list(id); len(l) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if l := list(id); len(l) != 1 || l[0].Made[0].State != "loading" {
		t.Fatalf("应该正在取：%+v", l)
	}
	close(f.gate)
	m := settled(id, 1)
	f.set(func() {
		f.gate = nil
		if f.guide != madeGuide {
			t.Errorf("没有告诉 Hermes 怎么交文件：%q", f.guide)
		}
		if len(f.open) != 0 {
			t.Errorf("临时会话没有删：%v", f.open)
		}
	})
	if len(m.Made) != 4 || m.Made[3].State != "gone" || m.Made[3].File != nil {
		t.Fatalf("文件不对：%+v", m.Made)
	}
	types := []string{"image/png", zipParts["ppt/presentation.xml"], "application/pdf"}
	for i, want := range [][]byte{png, pptx, pdf} {
		file := m.Made[i].File
		if file == nil || file.Type != types[i] || file.Size != int64(len(want)) {
			t.Fatalf("第 %d 个没取对：%+v", i+1, m.Made[i])
		}
		rec := h.do("GET", "/api/v1/chats/files/"+file.ID, "")
		if !bytes.Equal(rec.Body.Bytes(), want) || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("第 %d 个内容不对：%d 字节", i+1, rec.Body.Len())
		}
		if got := rec.Header().Get("Content-Type"); (i == 0) != (got == "image/png") {
			t.Fatalf("第 %d 个的响应类型不对：%s", i+1, got)
		}
	}
	if ch, _ := h.chats.Get(id); ch.Messages[1].Text != "做好了。" {
		t.Fatalf("记号应该去掉：%q", ch.Messages[1].Text)
	}

	// 二、只能取这条回答里写过的路径，不能自己给
	for _, body := range []string{
		fmt.Sprintf(`{"chat":%q,"at":%d,"path":"/out/别的.pdf"}`, id, m.At),
		fmt.Sprintf(`{"chat":%q,"at":%d,"path":"/out/图.png"}`, id, m.At+1),
	} {
		if rec := h.do("POST", "/api/v1/chats/made", body); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "made_not_found") {
			t.Fatalf("不该取没写过的路径：%d %s", rec.Code, rec.Body)
		}
	}
	// 三、没取到的可以再取一次
	f.set(func() { f.files["/out/没有.docx"] = zipOf(t, "word/document.xml") })
	if rec := h.do("POST", "/api/v1/chats/made", fmt.Sprintf(`{"chat":%q,"at":%d,"path":"/out/没有.docx"}`, id, m.At)); rec.Code != http.StatusAccepted {
		t.Fatalf("重取失败：%d %s", rec.Code, rec.Body)
	}
	if m = settled(id, 1); m.Made[3].File == nil || m.Made[3].State != "" {
		t.Fatalf("重取以后还是没有：%+v", m.Made[3])
	}

	// 四、只有图片时先直接要；没要到的接着跑命令再取一次，要到了的不重复取
	time.Sleep(1100 * time.Millisecond) // 回答按秒区分
	say(id, "看图：\nMEDIA:/out/图.png\nMEDIA:/out/丢了.png")
	m2 := settled(id, 2)
	if m2.Made[0].File == nil || m2.Made[1].State != "gone" {
		t.Fatalf("图片没取对：%+v", m2.Made)
	}
	f.set(func() {
		n := len(f.asks)
		if first, last := f.asks[n-2], f.asks[n-1]; strings.Contains(first, "mktemp") || !strings.Contains(last, "give '/out/丢了.png'") || strings.Contains(last, "/out/图.png") {
			t.Errorf("取图片的两步不对：\n%s\n%s", first, last)
		}
	})

	// 浏览器的截图在隐藏目录里，Hermes 不直接交出来：一开始就用命令取。放密钥的地方点了也不取
	time.Sleep(1100 * time.Millisecond)
	shot := "/opt/data/home/.config/browser-harness/tmp/p-1/shot.png"
	f.set(func() { f.files[shot] = png })
	say(id, "看：\nMEDIA:"+shot+"\nMEDIA:/opt/data/home/.ssh/id.png")
	m3 := settled(id, 3)
	if m3.Made[0].File == nil || m3.Made[1].State != "denied" {
		t.Fatalf("隐藏目录里的截图没取来：%+v", m3.Made)
	}
	f.set(func() {
		if last := f.asks[len(f.asks)-1]; !strings.Contains(last, "give '"+shot+"'") || strings.Contains(last, ".ssh") {
			t.Errorf("取截图的命令不对：%s", last)
		}
	})
	if rec := h.do("POST", "/api/v1/chats/made", fmt.Sprintf(`{"chat":%q,"at":%d,"path":"/opt/data/home/.ssh/id.png"}`, id, m3.At)); rec.Code != http.StatusNotFound {
		t.Fatalf("不该取放密钥的地方：%d", rec.Code)
	}

	// 五、Hermes 要批准才肯做：停掉那一轮，算没取成
	f.set(func() { f.approve = true })
	h.do("POST", "/api/v1/chats/made", fmt.Sprintf(`{"chat":%q,"at":%d,"path":"/out/丢了.png"}`, id, m2.At))
	for range 300 {
		if m2 = list(id)[1]; m2.Made[1].State != "loading" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if m2.Made[1].State != "failed" {
		t.Fatalf("要批准时应该算没取成：%+v", m2.Made[1])
	}
	f.set(func() {
		if len(f.stopped) != 1 || f.stopped[0] != "run-ask" {
			t.Errorf("应该停掉那一轮：%v", f.stopped)
		}
	})

	// 六、删会话时取来的文件一起删
	file := m.Made[2].File.ID
	if rec := h.do("DELETE", "/api/v1/chats/"+id, ""); rec.Code != http.StatusOK {
		t.Fatalf("删除失败：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("GET", "/api/v1/chats/files/"+file, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("文件应该跟着会话删掉：%d", rec.Code)
	}
}

// 资料库里同一个文件只列最近交出来的那份，哪怕交旧那份的会话后来又说过话。
func TestLibraryNewest(t *testing.T) {
	h := newHarness(t)
	give := func(at int64, path, state string) store.Message {
		return store.Message{Role: "assistant", At: at, Made: []store.Made{{Path: path, Name: "x", State: state}}}
	}
	for _, c := range []store.Chat{
		{ID: "c-new", Agent: "hermes", Messages: []store.Message{give(2000, "/out/a.md", ""), give(2100, "/out/.ssh/k", "denied")}},
		{ID: "c-old", Agent: "hermes", Messages: []store.Message{give(1000, "/out/a.md", ""), give(1500, "/out/b.md", ""), {Role: "user", At: 3000, Text: "还在吗"}}},
		{ID: "c-bot", Agent: "hermes", Bot: &store.Bot{Profile: "xhs", Name: "小红书"}, Messages: []store.Message{give(4000, "/out/c.md", "")}},
	} {
		if err := h.chats.Put(c); err != nil {
			t.Fatal(err)
		}
	}
	var out struct {
		Files []struct {
			Chat string
			At   int64
			Made store.Made
		}
	}
	json.Unmarshal(h.do("GET", "/api/v1/chats/library?agent=hermes", "").Body.Bytes(), &out)
	if len(out.Files) != 2 || out.Files[0].Chat != "c-new" || out.Files[0].At != 2000 || out.Files[1].Made.Path != "/out/b.md" {
		t.Fatalf("资料库：%+v", out.Files)
	}
}
