package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

func TestSubtitles(t *testing.T) {
	lbx := fakeLumibox(t)
	defer lbx.Close()
	h := newHarness(t)
	h.connect(lbx.URL)

	q := "kind=video&dir=" + url.QueryEscape("/视频") + "&name=" + url.QueryEscape("电影.mkv")
	rec := h.do("GET", "/api/v1/subtitles?"+q, "")
	var out struct{ Subtitles []subtitle }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("字幕列表不对：%d %s", rec.Code, rec.Body)
	}
	// 只认“电影.<语言>.<字幕扩展名>”：别的视频的、扩展名不对的都不算；扩展名不分大小写。
	want := []subtitle{{ID: "电影.SRT", Label: "", Format: "srt"}, {ID: "电影.chs.ass", Label: "chs", Format: "ass"}}
	if len(out.Subtitles) != len(want) || out.Subtitles[0] != want[0] || out.Subtitles[1] != want[1] {
		t.Fatalf("字幕列表不对：%+v", out.Subtitles)
	}

	rec = h.do("GET", "/api/v1/subtitle?"+q+"&sub="+url.QueryEscape("电影.SRT"), "")
	if rec.Code != http.StatusOK || rec.Body.String() != "WHOLE" || rec.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("转发字幕不对：%d %q %s", rec.Code, rec.Body, rec.Header().Get("Content-Type"))
	}
	// 只能取刚列出来的字幕：别的文件、带路径的、别的视频的都不行。
	for _, sub := range []string{"电影2.srt", "笔记.docx", "../secret/cover.jpg", "无封面.en.vtt", ""} {
		if rec := h.do("GET", "/api/v1/subtitle?"+q+"&sub="+url.QueryEscape(sub), ""); rec.Code != http.StatusNotFound {
			t.Errorf("%q 应该是 404，得到 %d", sub, rec.Code)
		}
	}
	// 没有 ffmpeg（这里没开视频转换）时，视频里自带的字幕列出来是空的，也取不到。
	rec = h.do("GET", "/api/v1/subtitles?"+q+"&embedded=1", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"subtitles\":[]}\n" {
		t.Fatalf("没有 ffmpeg 时内嵌字幕应该是空的：%d %s", rec.Code, rec.Body)
	}
	if rec := h.do("GET", "/api/v1/subtitle?"+q+"&sub=embed:0", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("没有 ffmpeg 时内嵌字幕应该是 404，得到 %d", rec.Code)
	}
	for _, bad := range []string{
		"kind=comic&name=" + url.QueryEscape("单行本.cbz"),
		q + "&part=..",
	} {
		if rec := h.do("GET", "/api/v1/subtitles?"+bad, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s 应该是 404，得到 %d", bad, rec.Code)
		}
	}
}
