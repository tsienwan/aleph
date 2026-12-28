package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

func TestSubtitleAt(t *testing.T) {
	if _, present, ok := subtitleAt("sub=embed:0"); present || !ok {
		t.Fatal("无位置的请求应保留整片接口")
	}
	for raw, want := range map[string]int{"at=0": 0, "sub=embed:0&at=30": 30, "at=604800": 604800} {
		if at, present, ok := subtitleAt(raw); !ok || !present || at != want {
			t.Errorf("未识别有效位置 %s", raw)
		}
	}
	for _, bad := range []string{"at", "at=", "at=-1", "at=3.0", "at=12&at=9", "at=+4", "at=604801", "at=4294967296", "at=%", "at=0;1"} {
		if _, _, ok := subtitleAt(bad); ok {
			t.Errorf("异常位置不能回退到整片提取 %s", bad)
		}
	}
}

func TestSubWindowClock(t *testing.T) {
	var c subClock
	for _, line := range []string{"#tb 0: 1/0", "0, 100000, 1, 2", "#tb 0: 1/90000", "0, -300, 0, 0", "0, 899999, 900500, 1"} {
		if c.past(line, 10) {
			t.Fatalf("错误的帧时间 %q", line)
		}
	}
	if !c.past("0,    900000, 900900, 0", 10) {
		t.Fatal("应按时间基识别窗口末尾")
	}
}

func TestSubWindowAhead(t *testing.T) {
	medium := embedInfo{Size: 512 << 20, Duration: 1024}
	fast := embedInfo{Size: 20 << 30, Duration: 6000}
	if subtitleAhead("片.MKV", medium) != 54 || subtitleAhead("片.webm", fast) != 20 ||
		subtitleAhead("片.mp4", fast) != 90 || subtitleAhead("片.mkv", embedInfo{}) != 90 {
		t.Fatal("应按交错封装码率调整预读时长")
	}
}

func TestSubWindowBudget(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	b := &subReadBudget{stop: stop}
	b.left.Store(5)
	first := subBudgetReader{strings.NewReader("ab"), b}
	if body, err := io.ReadAll(first); err != nil || string(body) != "ab" || b.left.Load() != 3 {
		t.Fatal("按实际读取字节扣减额度")
	}
	next := subBudgetReader{strings.NewReader("cdefgh"), b}
	if body, err := io.ReadAll(next); err != videoRange || string(body) != "cde" || ctx.Err() == nil {
		t.Fatal("多次跳读必须共用上限，超限时停止转换")
	}
	ctx, stop = context.WithCancel(t.Context())
	defer stop()
	b = &subReadBudget{stop: stop}
	for range 128 {
		if !b.allow() {
			t.Fatal("过早拒绝跳读")
		}
	}
	if b.allow() || ctx.Err() == nil {
		t.Fatal("不能无限次跳读")
	}
}

func TestSubWindowSourceIgnoresSeek(t *testing.T) {
	partial := &http.Response{StatusCode: http.StatusPartialContent, Header: make(http.Header)}
	partial.Header.Set("Content-Range", "bytes 100-199/200")
	if !subRangeMatches("bytes=100-", partial) || subRangeMatches("bytes=10-", partial) {
		t.Fatal("应核对响应的字节起点")
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Range") != "bytes=100-" {
			t.Error("未传递范围")
		}
		io.WriteString(w, "不应返回整片")
	}))
	defer up.Close()
	rx := newRemuxer(RemuxOptions{})
	rx.inURL = "/in/"
	src, release := rx.ticket(remuxSource{c: lumibox.New(up.URL, store.NewID()), file: "/clip.mkv", window: &subReadBudget{stop: stop}})
	defer release()
	req := httptest.NewRequest("GET", src, nil)
	req.Header.Set("Range", "bytes=100-")
	rec := httptest.NewRecorder()
	rx.serveSource(rec, req)
	if rec.Code != http.StatusRequestedRangeNotSatisfiable || ctx.Err() == nil || strings.Contains(rec.Body.String(), "不应返回") {
		t.Fatal("远端忽略跳读时应停止转换")
	}
}

func TestSubWindowSlots(t *testing.T) {
	rx := newRemuxer(RemuxOptions{})
	for range cap(rx.subWindows) {
		rx.subWindows <- struct{}{}
	}
	a := &lb{rx: rx}
	rec := httptest.NewRecorder()
	a.sendSubWindow(rec, httptest.NewRequest("GET", "/", nil), videoSource{}, embedInfo{}, 0, 0)
	if rec.Code != http.StatusServiceUnavailable || len(rx.subJobs) != 0 || len(rx.tickets)+len(rx.subSlot)+len(rx.probeSlot)+len(rx.slot) != 0 {
		t.Fatal("短片段繁忙不应挤占整片任务、探测或转换名额")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := rx.subWindow(ctx, videoSource{}, 0, 0, 90); !errors.Is(err, context.Canceled) || len(rx.tickets) != 0 {
		t.Fatalf("请求离开后应立即释放票据 %v", err)
	}
}
