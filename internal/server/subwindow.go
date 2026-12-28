package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// 位置缺失才走旧接口。空值、重复值和损坏的转义都不能意外启动整片读取。
func subtitleAt(raw string) (int, bool, bool) {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return 0, false, false
	}
	if !q.Has("at") {
		return 0, false, true
	}
	at, err := strconv.ParseUint(q.Get("at"), 10, 32)
	return int(at), true, err == nil && len(q["at"]) == 1 && at <= 7*24*60*60
}

// MKV/WebM 要连画面一起读，按平均码率为一段预留约 32 MiB，给关键帧、探头和码率波动留余量。
func subtitleAhead(file string, info embedInfo) int {
	_, ext := splitExt(file)
	if (ext == "mkv" || ext == "webm") && info.Duration > 0 && info.Size > 0 {
		span := (32 << 20) * info.Duration / float64(info.Size)
		return int(max(20, min(90, span-10)))
	}
	return 90
}

// 片段只保存在播放器中，整片字幕一旦就绪就接替它。不占转码、探测和整片字幕的名额。
func (a *lb) sendSubWindow(w http.ResponseWriter, r *http.Request, src videoSource, info embedInfo, track, at int) {
	select {
	case a.rx.subWindows <- struct{}{}:
		defer func() { <-a.rx.subWindows }()
	default:
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, videoBusy.code, videoBusy.message)
		return
	}
	ahead := subtitleAhead(src.file, info)
	if r.URL.Query().Get("quick") == "1" {
		// 首次显示或暂停后定位只取附近的台词，后续预取再按码率扩大窗口。
		ahead = min(ahead, 20)
	}
	from, until := max(0, at-10), at+ahead
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	data, err := a.rx.subWindow(ctx, src, track, from, until)
	if !src.allowed(a.o.Store.Lumibox()) {
		writeErr(w, http.StatusNotFound, "not_found", "没有这个字幕。")
		return
	}
	if err != nil {
		switch {
		case errors.Is(err, context.Canceled):
			return
		case errors.Is(err, context.DeadlineExceeded):
			writeErr(w, http.StatusGatewayTimeout, videoSlow.code, videoSlow.message)
		case err == videoRange:
			writeErr(w, http.StatusUnprocessableEntity, "extract_failed", "无法分段读取这条字幕。")
		default:
			issue := videoIssue(err)
			writeErr(w, http.StatusBadGateway, issue.code, issue.message)
		}
		return
	}
	w.Header().Set("X-Aleph-Sub-From", strconv.Itoa(from))
	w.Header().Set("X-Aleph-Sub-Until", strconv.Itoa(until))
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(data)
}

// 即使容器索引失效或源站忽略跳读，也不能为一次字幕请求反复从片头下载。
type subReadBudget struct {
	left     atomic.Int64
	requests atomic.Int32
	stop     context.CancelFunc
}

func (b *subReadBudget) allow() bool {
	if b.requests.Add(1) > 128 {
		b.stop()
		return false
	}
	return true
}

// 跳读要求返回正确的起点，不能把片头误当成请求时刻。
func subRangeMatches(rng string, res *http.Response) bool {
	if rng == "" {
		return true
	}
	if res.StatusCode != http.StatusPartialContent {
		return res.StatusCode == http.StatusOK && rng == "bytes=0-"
	}
	offset, _, ok := strings.Cut(strings.TrimPrefix(rng, "bytes="), "-")
	return ok && offset != "" && strings.HasPrefix(res.Header.Get("Content-Range"), "bytes "+offset+"-")
}

type subBudgetReader struct {
	io.Reader
	budget *subReadBudget
}

func (r subBudgetReader) Read(p []byte) (int, error) {
	b := r.budget
	for {
		left := b.left.Load()
		if left <= 0 {
			b.stop()
			return 0, videoRange
		}
		n := min(int64(len(p)), left)
		if b.left.CompareAndSwap(left, left-n) {
			count, err := r.Reader.Read(p[:n])
			b.left.Add(n - int64(count))
			return count, err
		}
	}
}

// -to 只能在遇到下一条字幕时才知道该停止。MKV/WebM 的字幕和画面交错存放，
// 同步读取未解码的视频包时间，经过窗口末尾后即撤销票据，不等几分钟后的下一句。
// MP4 的字幕有单独的样本索引，反而应让解复用器直接跳到字幕包。
func (r *remuxer) subWindow(ctx context.Context, src videoSource, track, from, until int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	run, stop := context.WithCancel(ctx)
	defer stop()
	budget := &subReadBudget{stop: stop}
	budget.left.Store(96 << 20)
	var issue atomic.Pointer[videoError]
	in, release := r.ticket(remuxSource{c: src.c, file: src.file, issue: &issue, window: budget})
	defer release()
	args := append([]string{"-nostdin", "-hide_banner", "-loglevel", "quiet", "-copyts", "-start_at_zero",
		"-ss", strconv.Itoa(from), "-t", strconv.Itoa(until - from + 8)}, ffInputLimits...)
	args = append(args, "-i", in, "-map", fmt.Sprintf("0:s:%d", track), "-to", strconv.Itoa(until),
		"-c:s", "webvtt", "-flush_packets", "1", "-f", "webvtt", "pipe:1")
	if _, ext := splitExt(src.file); ext == "mkv" || ext == "webm" {
		args = append(args, "-map", "0:V:0", "-c:v", "copy", "-flush_packets", "1", "-f", "framecrc", "pipe:2")
	}
	cmd := exec.CommandContext(run, r.ffmpeg, args...)
	var out bytes.Buffer
	cmd.Stdout = &limitWriter{w: &out, n: maxSubtitle + 1}
	clock, err := cmd.StderrPipe()
	if err != nil || cmd.Start() != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, videoConvert
	}
	backgroundVideo(cmd.Process.Pid)
	scan := bufio.NewScanner(clock)
	var tick subClock
	reached := false
	for scan.Scan() {
		if !reached && tick.past(scan.Text(), until+2) {
			reached = true
			release()
		}
	}
	if scan.Err() != nil {
		stop()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if run.Err() != nil {
		return nil, videoRange
	}
	if failure := issue.Load(); failure != nil {
		return nil, failure
	}
	if err != nil && !reached || out.Len() > maxSubtitle || !bytes.HasPrefix(out.Bytes(), []byte("WEBVTT")) {
		return nil, videoRange
	}
	return out.Bytes(), nil
}

// framecrc 的时间基示例为「#tb 0: 1/1000」，包记录的第二列是解码时间戳。
type subClock struct{ seconds float64 }

func (c *subClock) past(line string, until int) bool {
	if strings.HasPrefix(line, "#tb 0:") {
		var num, den int
		if _, err := fmt.Sscanf(line, "#tb 0: %d/%d", &num, &den); err == nil && num > 0 && den > 0 {
			c.seconds = float64(num) / float64(den)
		}
		return false
	}
	if c.seconds == 0 || !strings.HasPrefix(line, "0,") {
		return false
	}
	raw, _, _ := strings.Cut(line[2:], ",")
	dts, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	return err == nil && float64(dts)*c.seconds >= float64(until)
}
