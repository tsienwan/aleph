package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 用可定位的 MKV，字幕之间留出几分钟空白。要写到文件，让封装器能回填索引。
func subtitleWindowVideo(t *testing.T, dir string) string {
	t.Helper()
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("没有 %s", bin)
		}
	}
	const cues = `1
00:00:03,250 --> 00:00:05,500
opening

2
00:06:42,000 --> 00:06:45,000
after silence

3
00:09:57,250 --> 00:10:03,750
already showing

4
00:10:32,125 --> 00:10:38,875
next line

5
00:11:43,500 --> 00:11:47,200
outside window

6
00:19:50,500 --> 00:19:54,000
ending
`
	srt := filepath.Join(dir, "cues.srt")
	if err := os.WriteFile(srt, []byte(cues), 0o600); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "indexed.mkv")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin",
		"-f", "lavfi", "-i", "testsrc2=duration=1200:size=320x180:rate=2", "-i", srt,
		"-map", "0:v", "-map", "1:s", "-c:v", "mpeg4", "-threads:v", "1", "-q:v", "2",
		"-g", "4", "-c:s", "srt", "-cluster_time_limit", "2000", src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成带内嵌字幕的样片失败：%v %s", err, out)
	}
	return src
}

// Range 可以只指定起点，按实际发出的字节计数，不能累加响应里的 Content-Length。
type subtitleWindowWriter struct {
	http.ResponseWriter
	sent  *atomic.Int64
	burst int
}

func (w *subtitleWindowWriter) Write(p []byte) (int, error) {
	// 模拟网盘的传输速度，避免回环连接在 ffmpeg 定位前就把几兆内容塞进内核缓冲区。
	w.burst += len(p)
	if w.burst >= 128<<10 {
		time.Sleep(time.Millisecond)
		w.burst = 0
	}
	return countWriter{w.ResponseWriter, w.sent}.Write(p)
}

func TestEmbeddedSubtitleWindow(t *testing.T) {
	dir := t.TempDir()
	src := subtitleWindowVideo(t, dir)
	stat, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	var sent, seeks atomic.Int64
	token := store.NewID()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/fs/list":
			fmt.Fprintf(w, `{"items":[{"name":"片子.mkv","size":%d,"mtime":"1970-01-01T00:00:01Z"}]}`, stat.Size())
		case "/d/视频/片子.mkv":
			f, err := os.Open(src)
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			defer f.Close()
			if v := r.Header.Get("Range"); strings.HasPrefix(v, "bytes=") && !strings.HasPrefix(v, "bytes=0-") {
				seeks.Add(1)
			}
			http.ServeContent(&subtitleWindowWriter{ResponseWriter: w, sent: &sent}, r, "", time.Unix(1, 0), f)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	h := videoHarness(t, dir, nil)
	cfg := h.st.Lumibox()
	cfg.URL, cfg.Token = up.URL, token
	if err := h.st.SetLumibox(cfg); err != nil {
		t.Fatal(err)
	}
	q := "kind=video&dir=" + url.QueryEscape("/视频") + "&name=" + url.QueryEscape("片子.mkv")
	if rec := h.do("GET", "/api/v1/subtitles?"+q+"&embedded=1", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "embed:0") {
		t.Fatalf("找不到内嵌字幕：%d %s", rec.Code, rec.Body)
	}
	path := "/api/v1/subtitle?" + q + "&sub=embed:0"
	filePath := strings.Replace(path, "kind=video", "kind=file", 1)
	filePath += "&playback_key=" + jobID(videoKey(h.st.Lumibox().Connection, "/视频/片子.mkv", stat.Size(), 1))
	window := func(endpoint, at, from, until string) string {
		t.Helper()
		rec := h.do("GET", endpoint+"&at="+at, "")
		if rec.Code != http.StatusOK || rec.Header().Get("X-Aleph-Sub-From") != from || rec.Header().Get("X-Aleph-Sub-Until") != until ||
			!strings.HasPrefix(rec.Header().Get("Content-Type"), "text/vtt") || !strings.HasPrefix(rec.Body.String(), "WEBVTT") {
			t.Fatalf("第 %s 秒的分段字幕响应不对：%d %v %q", at, rec.Code, rec.Header(), rec.Body)
		}
		return rec.Body.String()
	}
	// 首次选字幕只取到当前位置后 20 秒，保留横跨当前位置的台词和它的完整时间。
	quick := window(path+"&quick=1", "600", "590", "620")
	if strings.Count(quick, "-->") != 1 ||
		!regexp.MustCompile(`(?m)^(?:00:)?09:57\.250 --> (?:00:)?10:03\.750\r?\nalready showing\r?$`).MatchString(quick) {
		t.Fatalf("首次字幕混入后续预取段或时间错误：%q", quick)
	}
	if start := window(filePath+"&quick=1", "0", "0", "20"); strings.Count(start, "-->") != 1 || !strings.Contains(start, "opening") {
		t.Fatalf("文件页首次字幕不对：%q", start)
	}
	// 模拟拖到第十分钟。刚拖过去时还在显示的那一句也要有，时间仍对应原片。
	before, seekBefore := sent.Load(), seeks.Load()
	mid := window(path, "600", "590", "690")
	if strings.Count(mid, "-->") != 2 ||
		!regexp.MustCompile(`(?m)^(?:00:)?09:57\.250 --> (?:00:)?10:03\.750\r?\nalready showing\r?$`).MatchString(mid) ||
		!regexp.MustCompile(`(?m)^(?:00:)?10:32\.125 --> (?:00:)?10:38\.875\r?\nnext line\r?$`).MatchString(mid) {
		t.Fatalf("字幕越界或偏离原片时间轴：%q", mid)
	}
	read := sent.Load() - before
	t.Logf("跳到第十分钟读取 %d / %d 字节，非零起点请求 %d 次", read, stat.Size(), seeks.Load()-seekBefore)
	if seeks.Load() == seekBefore || read <= 0 || read >= stat.Size() {
		t.Fatal("跳转时应按范围读取，不应拉完整片")
	}
	if gap := window(path, "300", "290", "390"); strings.Contains(gap, "-->") {
		t.Fatalf("空白片段混入了其他时间的字幕：%q", gap)
	}
	// 文件页跳入七分钟的空白期，不能读到下一句才结束（这段约 11 MiB）。
	before = sent.Load()
	if gap := window(filePath, "750", "740", "840"); strings.Contains(gap, "-->") {
		t.Fatalf("文件页空白片段混入了其他时间的字幕：%q", gap)
	}
	read = sent.Load() - before
	t.Logf("文件页长空白段读取 %d 字节", read)
	if read <= 0 || read >= 8<<20 {
		t.Fatal("长时间没有字幕也应在窗口结束后停止读取")
	}
	if start := window(filePath, "0", "0", "90"); strings.Count(start, "-->") != 1 || !strings.Contains(start, "opening") {
		t.Fatalf("文件页片头字幕不对：%q", start)
	}
	// 不带 at 时仍能提取全片。取好后再拖到相同位置，完整缓存应优先于分段。
	full := h.do("GET", path, "")
	for deadline := time.Now().Add(30 * time.Second); full.Code == http.StatusAccepted && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
		full = h.do("GET", path, "")
	}
	if full.Code != http.StatusOK || strings.Count(full.Body.String(), "-->") != 6 || !strings.Contains(full.Body.String(), "ending") {
		t.Fatalf("全片字幕不完整：%d %q", full.Code, full.Body)
	}
	before = sent.Load()
	for _, endpoint := range []string{path, filePath, path + "&quick=1", filePath + "&quick=1"} {
		rec := h.do("GET", endpoint+"&at=600", "")
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), full.Body.Bytes()) || rec.Header().Get("X-Aleph-Sub-From") != "" ||
			rec.Header().Get("X-Aleph-Sub-Until") != "" || sent.Load() != before {
			t.Fatalf("未直接返回全片字幕缓存：%d %v %q", rec.Code, rec.Header(), rec.Body)
		}
	}
}
