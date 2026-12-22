package node

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 测试里的“Codex”就是测试程序自己：带上 ALEPH_FAKE_CODEX 运行时，按参数和标准输入假装跑一轮。
func TestMain(m *testing.M) {
	if mode := os.Getenv("ALEPH_FAKE_CODEX"); mode != "" {
		fakeCodex(mode)
		return
	}
	os.Exit(m.Run())
}

func fakeCodex(mode string) {
	args := strings.Join(os.Args[1:], " ")
	if args == "--version" {
		fmt.Println("codex-cli 0.0.0-test")
		return
	}
	in, _ := io.ReadAll(os.Stdin)
	thread := "11111111-2222-3333-4444-555555555555"
	fmt.Println(`{"type":"thread.started","thread_id":"` + thread + `"}`)
	fmt.Println("不是 JSON 的一行")
	switch mode {
	case "crash":
		fmt.Fprintln(os.Stderr, "2026-01-01T00:00:00Z ERROR 没有登录")
		os.Exit(1)
	case "slow":
		time.Sleep(time.Minute)
	}
	b, _ := json.Marshal(map[string]any{"type": "item.completed", "item": map[string]any{"id": "item_0", "type": "agent_message", "text": "收到：" + string(in) + " | " + args}})
	fmt.Println(string(b))
	fmt.Println(`{"type":"turn.completed","usage":{}}`)
}

// workdir 给测试一个“不在临时目录里”的工作目录：把临时目录指到别处。
func workdir(t *testing.T) string {
	t.Helper()
	dir, other := t.TempDir(), t.TempDir()
	for _, k := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(k, other)
	}
	return dir
}

var testKey = strings.Repeat("test-", 8)

func newTestNode(t *testing.T, mode string) *httptest.Server {
	t.Helper()
	t.Setenv("ALEPH_FAKE_CODEX", mode)
	n, err := New(Config{Codex: os.Args[0], Workdir: workdir(t), Sandbox: "read-only", Key: testKey, MaxRuns: 1, State: filepath.Join(t.TempDir(), "threads.json")})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(n.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func post(t *testing.T, srv *httptest.Server, key, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("POST", srv.URL+"/v1/turns", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func events(t *testing.T, res *http.Response) []map[string]any {
	t.Helper()
	defer res.Body.Close()
	var out []map[string]any
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		var e map[string]any
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatalf("不是 JSON：%s", sc.Text())
		}
		out = append(out, e)
	}
	return out
}

func TestNodeTurn(t *testing.T) {
	srv := newTestNode(t, "ok")

	if res := post(t, srv, "wrong", `{"text":"hi"}`); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("密钥不对应该 401：%d", res.StatusCode)
	}
	if res := post(t, srv, testKey, `{"text":"hi","thread":"../../etc"}`); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("会话编号不对应该 400：%d", res.StatusCode)
	}

	ev := events(t, post(t, srv, testKey, `{"text":"你好"}`))
	if len(ev) != 3 || ev[0]["type"] != "thread.started" || ev[2]["type"] != "turn.completed" {
		t.Fatalf("事件不对：%v", ev)
	}
	text := ev[1]["item"].(map[string]any)["text"].(string)
	if !strings.Contains(text, "收到：你好") || !strings.Contains(text, "-s read-only") || !strings.Contains(text, "--ignore-user-config") || !strings.Contains(text, `approval_policy="never"`) || strings.Contains(text, "resume") {
		t.Fatalf("参数或消息不对：%s", text)
	}

	// 不是节点开的会话不接着（Codex 接着会话时沿用当时的沙箱）
	if res := post(t, srv, testKey, `{"text":"再来","thread":"99999999-2222-3333-4444-555555555555"}`); res.StatusCode != http.StatusConflict {
		t.Fatalf("别处开的会话应该 409：%d", res.StatusCode)
	}

	// 接着节点自己开的会话：沙箱参数在 resume 前面
	ev = events(t, post(t, srv, testKey, `{"text":"再来","thread":"11111111-2222-3333-4444-555555555555"}`))
	text = ev[1]["item"].(map[string]any)["text"].(string)
	if !strings.Contains(text, "-s read-only -C") || !strings.Contains(text, "resume 11111111-2222-3333-4444-555555555555 -") {
		t.Fatalf("接着会话的参数不对：%s", text)
	}

	// 一次性的问答：--ephemeral、只读，不记成能接着的会话
	ev = events(t, post(t, srv, testKey, `{"text":"起个标题","ephemeral":true}`))
	text = ev[1]["item"].(map[string]any)["text"].(string)
	if !strings.Contains(text, "--ephemeral") || !strings.Contains(text, "-s read-only") {
		t.Fatalf("一次性问答的参数不对：%s", text)
	}

	req, _ := http.NewRequest("GET", srv.URL+"/v1/info", nil)
	req.Header.Set("Authorization", "Bearer "+testKey)
	res, _ := http.DefaultClient.Do(req)
	var info map[string]any
	json.NewDecoder(res.Body).Decode(&info)
	if info["version"] != "codex-cli 0.0.0-test" || info["sandbox"] != "read-only" {
		t.Fatalf("info 不对：%v", info)
	}
}

func TestNodeCrash(t *testing.T) {
	srv := newTestNode(t, "crash")
	ev := events(t, post(t, srv, testKey, `{"text":"hi"}`))
	last := ev[len(ev)-1]
	msg, _ := last["error"].(map[string]any)["message"].(string)
	if last["type"] != "turn.failed" || !strings.Contains(msg, "没有登录") {
		t.Fatalf("Codex 意外退出时应该补一条失败：%v", ev)
	}
}

func TestNodeBusyAndCancel(t *testing.T) {
	srv := newTestNode(t, "slow")
	res := post(t, srv, testKey, `{"text":"hi"}`)
	// 读到第一行说明 Codex 已经在跑
	br := bufio.NewReader(res.Body)
	if _, err := br.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	if r2 := post(t, srv, testKey, `{"text":"hi"}`); r2.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("超过同时轮数应该 429：%d", r2.StatusCode)
	}
	// 断开连接就停下 Codex，名额空出来
	res.Body.Close()
	deadline := time.Now().Add(15 * time.Second)
	for {
		r3 := post(t, srv, testKey, `{"text":"hi"}`)
		r3.Body.Close()
		if r3.StatusCode == http.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("断开以后名额没空出来")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestNewConfig(t *testing.T) {
	if _, err := New(Config{Codex: "codex", Workdir: workdir(t), Sandbox: "danger-full-access", Key: testKey}); err == nil {
		t.Fatal("不允许跳过沙箱")
	}
	if _, err := New(Config{Codex: "codex", Workdir: workdir(t), Sandbox: "read-only", Key: "short"}); err == nil {
		t.Fatal("密钥太短应该拒绝")
	}
	// 系统临时目录里的工作目录：只读沙箱挡不住写入，不让用
	in := filepath.Join(os.TempDir(), "proj")
	os.MkdirAll(in, 0o700)
	defer os.RemoveAll(in)
	if _, err := New(Config{Codex: "codex", Workdir: in, Sandbox: "read-only", Key: testKey}); err == nil {
		t.Fatal("临时目录里的工作目录应该拒绝")
	}
}
