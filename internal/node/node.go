// Package node 是 Aleph 的节点：装在有 Codex 的机器上，把 Aleph 发来的消息交给 `codex exec --json`，
// 再把 Codex 输出的事件一行一行原样传回去。
//
// 能做什么由节点这边定：工作目录和沙箱级别在启动节点时给出，Aleph 改不了；
// 沙箱只允许 read-only（只读）和 workspace-write（只能改工作目录），不提供跳过沙箱的选项。
// Codex 在非交互模式下没有审批：沙箱不允许的操作直接失败。节点不读 Codex 的用户配置，免得它放宽沙箱；
// 工作目录也不能在系统临时目录里（沙箱总是允许写临时目录）。
package node

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	maxBody     = 12 << 20 // 一次请求最大（带图片）
	maxText     = 64 << 10
	maxImages   = 6
	maxLine     = 4 << 20 // Codex 一行事件最长多少
	turnTimeout = 30 * time.Minute
)

// Config 是节点的设置，启动时定下。
type Config struct {
	Codex   string // codex 可执行文件
	Workdir string // Codex 的工作目录
	Sandbox string // read-only 或 workspace-write
	Model   string // 为空用 Codex 自己的默认
	Key     string // Aleph 访问节点用的密钥
	MaxRuns int    // 同时跑几轮
	State   string // 记下节点开过的会话（会话编号 → 当时的沙箱）的文件；为空时只记在内存里
}

// Sandboxes 是允许的沙箱级别。
var Sandboxes = []string{"read-only", "workspace-write"}

var threadRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Node 是节点的 HTTP 服务。
type Node struct {
	c Config

	mu      sync.Mutex
	running int
	threads map[string]bool   // 正在跑的会话：同一个会话同时只跑一轮
	known   map[string]string // 节点开过的会话 → 开的时候的沙箱和工作目录
	version string
}

const maxKnown = 5000

// Codex 接着一个会话时沿用这个会话开始时的沙箱，命令行上的 -s 和 -c 都改不了它（实测：在完全放开时开的会话，
// 之后用 -s read-only 接着，照样能写文件）。所以节点只接着自己在现在这个沙箱下开的会话，别的一律拒绝。
func (n *Node) loadKnown() error {
	n.known = map[string]string{}
	if n.c.State == "" {
		return nil
	}
	b, err := os.ReadFile(n.c.State)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var st struct {
		Version int               `json:"version"`
		Threads map[string]string `json:"threads"`
	}
	if err := json.Unmarshal(b, &st); err != nil || st.Version != 1 {
		return fmt.Errorf("会话记录 %s 坏了", n.c.State)
	}
	if st.Threads != nil {
		n.known = st.Threads
	}
	return nil
}

// scope 是会话开始时的权限范围：沙箱和工作目录，两样有一样变了就不接着旧会话。
func (n *Node) scope() string { return n.c.Sandbox + "|" + n.c.Workdir }

// remember 记下新开的会话。调用方持有 n.mu。
func (n *Node) remember(thread string) {
	if len(n.known) >= maxKnown {
		for k := range n.known { // 满了随便丢掉一些旧的；被丢掉的会话之后要开新对话
			delete(n.known, k)
			if len(n.known) < maxKnown*9/10 {
				break
			}
		}
	}
	n.known[thread] = n.scope()
	if n.c.State == "" {
		return
	}
	b, _ := json.Marshal(map[string]any{"version": 1, "threads": n.known})
	tmp := n.c.State + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		os.Rename(tmp, n.c.State)
	}
}

// New 检查设置并返回节点。
func New(c Config) (*Node, error) {
	ok := false
	for _, s := range Sandboxes {
		ok = ok || c.Sandbox == s
	}
	if !ok {
		return nil, fmt.Errorf("沙箱只能是 %s", strings.Join(Sandboxes, " 或 "))
	}
	if len(c.Key) < 32 {
		return nil, errors.New("密钥太短")
	}
	st, err := os.Stat(c.Workdir)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("工作目录 %q 不存在", c.Workdir)
	}
	if inTemp(c.Workdir) {
		return nil, errors.New("工作目录不能放在系统的临时目录里：Codex 的沙箱总是允许写临时目录，只读在那里不起作用")
	}
	if c.MaxRuns <= 0 {
		c.MaxRuns = 2
	}
	n := &Node{c: c, threads: map[string]bool{}}
	if err := n.loadKnown(); err != nil {
		return nil, err
	}
	return n, nil
}

// inTemp 报告 dir 是不是在系统的临时目录里（实测 Windows 上 Codex 的只读沙箱挡不住对临时目录的写入）。
func inTemp(dir string) bool {
	norm := func(p string) string {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		p = filepath.Clean(p)
		if os.PathSeparator == '\\' {
			p = strings.ToLower(p)
		}
		return p
	}
	d := norm(dir)
	for _, t := range []string{os.TempDir(), os.Getenv("TMP"), os.Getenv("TEMP"), os.Getenv("TMPDIR")} {
		if t == "" {
			continue
		}
		t = norm(t)
		if d == t || strings.HasPrefix(d, t+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

// Handler 返回节点的接口。
func (n *Node) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", n.info)
	mux.HandleFunc("POST /v1/turns", n.turn)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(n.c.Key)) != 1 {
			fail(w, http.StatusUnauthorized, "密钥不对")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		mux.ServeHTTP(w, r)
	})
}

func fail(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// info 报告节点的样子：Codex 的版本、沙箱级别、工作目录的名字（只给最后一段）、默认模型。
func (n *Node) info(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	v := n.version
	n.mu.Unlock()
	if v == "" {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		out, err := exec.CommandContext(ctx, n.c.Codex, "--version").Output()
		cancel()
		if err != nil {
			fail(w, http.StatusBadGateway, "运行不了 Codex："+err.Error())
			return
		}
		v = strings.TrimSpace(string(out))
		n.mu.Lock()
		n.version = v
		n.mu.Unlock()
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"agent": "codex", "version": v, "sandbox": n.c.Sandbox, "workdir": filepath.Base(n.c.Workdir), "model": n.c.Model})
}

// Image 是一张随消息发来的图片，Data 是 base64。
type Image struct {
	Type string `json:"type"`
	Data string `json:"data"`
}

// Turn 是一轮：Thread 为空时开新会话。Ephemeral 是一次性的问答（比如给会话起标题）：
// 不存会话、不能接着，沙箱固定只读。
type Turn struct {
	Thread    string  `json:"thread"`
	Text      string  `json:"text"`
	Images    []Image `json:"images"`
	Ephemeral bool    `json:"ephemeral"`
}

var imageExt = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/gif": ".gif"}

// args 是 codex 的参数：全局的沙箱、工作目录放在 resume 前面（resume 自己不认这两个）。消息从标准输入给。
// 不读这台机器上 Codex 的用户配置（--ignore-user-config，登录信息照常用）：用户配置里的 sandbox_mode、审批设置
// 能让命令跑到沙箱外面（实测 sandbox_mode = "danger-full-access" 时 -s read-only 也能写文件），节点的沙箱不能被它放宽。
// 审批固定为 never：没有人在场批准，沙箱不允许的操作直接失败。
func (n *Node) args(t Turn, images []string) []string {
	a := []string{"exec", "--json", "--skip-git-repo-check", "--ignore-user-config", "-c", `approval_policy="never"`}
	a = append(a, platformArgs...)
	sandbox := n.c.Sandbox
	if t.Ephemeral {
		a = append(a, "--ephemeral")
		sandbox = "read-only"
	}
	a = append(a, "-s", sandbox, "-C", n.c.Workdir)
	if n.c.Model != "" {
		a = append(a, "-m", n.c.Model)
	}
	if t.Thread != "" {
		a = append(a, "resume", t.Thread)
	}
	for _, p := range images {
		a = append(a, "-i", p)
	}
	return append(a, "-")
}

// turn 跑一轮，把 Codex 的事件按 NDJSON 一行一行写回去；Aleph 断开连接就停下 Codex。
func (n *Node) turn(w http.ResponseWriter, r *http.Request) {
	var t Turn
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		fail(w, http.StatusBadRequest, "请求格式不对")
		return
	}
	t.Text = strings.TrimSpace(t.Text)
	if (t.Text == "" && len(t.Images) == 0) || len(t.Text) > maxText || len(t.Images) > maxImages {
		fail(w, http.StatusBadRequest, "消息不能为空，也不能太长")
		return
	}
	if (t.Thread != "" && !threadRe.MatchString(t.Thread)) || (t.Ephemeral && (t.Thread != "" || len(t.Images) > 0)) {
		fail(w, http.StatusBadRequest, "会话编号不对")
		return
	}
	n.mu.Lock()
	if t.Thread != "" && n.known[t.Thread] != n.scope() {
		n.mu.Unlock()
		fail(w, http.StatusConflict, "这个会话不是在节点现在的沙箱和工作目录下开的，接着它会沿用当时的权限。请开一个新对话。")
		return
	}
	if n.running >= n.c.MaxRuns || (t.Thread != "" && n.threads[t.Thread]) {
		n.mu.Unlock()
		fail(w, http.StatusTooManyRequests, "节点正忙，等一会儿再试")
		return
	}
	n.running++
	if t.Thread != "" {
		n.threads[t.Thread] = true
	}
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		n.running--
		delete(n.threads, t.Thread)
		n.mu.Unlock()
	}()

	// 图片写到临时目录交给 codex -i，跑完就删
	var images []string
	if len(t.Images) > 0 {
		dir, err := os.MkdirTemp("", "aleph-node-")
		if err != nil {
			fail(w, http.StatusInternalServerError, "存不下图片")
			return
		}
		defer os.RemoveAll(dir)
		for i, im := range t.Images {
			ext, ok := imageExt[im.Type]
			b, err := base64.StdEncoding.DecodeString(im.Data)
			if !ok || err != nil {
				fail(w, http.StatusBadRequest, "图片格式不对")
				return
			}
			p := filepath.Join(dir, fmt.Sprintf("%d%s", i, ext))
			if err := os.WriteFile(p, b, 0o600); err != nil {
				fail(w, http.StatusInternalServerError, "存不下图片")
				return
			}
			images = append(images, p)
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), turnTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, n.c.Codex, n.args(t, images)...)
	cmd.Dir = n.c.Workdir
	cmd.Stdin = strings.NewReader(t.Text)
	prepare(cmd)
	cmd.Cancel = func() error { return killTree(cmd) }
	cmd.WaitDelay = 5 * time.Second
	var stderr tail
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := cmd.Start(); err != nil {
		fail(w, http.StatusBadGateway, "运行不了 Codex："+err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	if fl != nil {
		fl.Flush() // 先把响应头发出去：Codex 启动可能要一会儿，Aleph 等响应头有上限
	}
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), maxLine)
	ended := false
	for sc.Scan() {
		line := sc.Bytes()
		var e struct {
			Type string `json:"type"`
		}
		// 只传 JSON 事件；Codex 偶尔混进来的别的输出不要
		if json.Unmarshal(line, &e) != nil || e.Type == "" {
			continue
		}
		ended = ended || e.Type == "turn.completed" || e.Type == "turn.failed"
		if e.Type == "thread.started" && t.Thread == "" && !t.Ephemeral {
			var ts struct {
				ThreadID string `json:"thread_id"`
			}
			if json.Unmarshal(line, &ts) == nil && threadRe.MatchString(ts.ThreadID) {
				n.mu.Lock()
				n.remember(ts.ThreadID)
				n.mu.Unlock()
			}
		}
		w.Write(line)
		w.Write([]byte("\n"))
		if fl != nil {
			fl.Flush()
		}
	}
	err = cmd.Wait()
	if !ended && r.Context().Err() == nil {
		// Codex 没说这一轮怎么结束就退出了：补一条失败，带上它最后的报错
		msg := "Codex 意外退出了"
		if ctx.Err() == context.DeadlineExceeded {
			msg = "这一轮太久了，节点把 Codex 停下了"
		} else if s := strings.TrimSpace(stderr.String()); s != "" {
			msg += "：" + s
		} else if err != nil {
			msg += "：" + err.Error()
		}
		b, _ := json.Marshal(map[string]any{"type": "turn.failed", "error": map[string]string{"message": msg}})
		w.Write(append(b, '\n'))
	}
}

// tail 只留标准错误输出的最后一段，报错时用。
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > 2000 {
		t.b = t.b[len(t.b)-2000:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	// 只要最后几行里真正的报错，略过 Codex 的普通日志
	var keep []string
	for _, l := range strings.Split(string(t.b), "\n") {
		if strings.Contains(l, "ERROR") || strings.Contains(strings.ToLower(l), "error:") {
			keep = append(keep, strings.TrimSpace(l))
		}
	}
	if len(keep) == 0 {
		return ""
	}
	s := strings.Join(keep[max(0, len(keep)-3):], "\n")
	if len(s) > 600 {
		s = s[len(s)-600:]
	}
	return s
}

var _ io.Writer = (*tail)(nil)
