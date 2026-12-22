package server

import (
	"context"
	"io"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"
)

// 外挂字幕：视频旁边同名的 .srt / .ass / .ssa / .vtt，比如“电影.mkv”旁边的“电影.srt”“电影.chs.ass”“电影.en.vtt”。
// 这里只列出来、原样转发字节；认编码（UTF-8、UTF-16、GB18030）和转成播放器的字幕由界面做，
// 因为 GB18030 只有浏览器自带解码，后端不为它加依赖。和别的播放接口一样，字幕只能是刚列出来的那几个文件名。

const maxSubtitle = 4 << 20 // 一个字幕文件最多转发多少字节

var subtitleExt = set("srt", "ass", "ssa", "vtt")

// subtitle 是一个外挂字幕。Label 是文件名里视频名和扩展名之间的部分（“chs”“en”），没有时为空。
// 视频里自带的字幕也用它（见 embedsubs.go）：ID 是“embed:N”，Label 是语言代码，Name 是字幕轨的名字，格式总是 vtt。
type subtitle struct {
	ID       string `json:"id"` // 文件名
	Label    string `json:"label"`
	Format   string `json:"format"` // srt | ass | ssa | vtt
	Name     string `json:"name,omitempty"`
	Embedded bool   `json:"embedded,omitempty"`
	Default  bool   `json:"default,omitempty"`
}

// subtitleList 找出一集视频旁边的字幕，返回它们所在的目录。part 必须是 parts 列出来的其中一个。
func (a *lb) subtitleList(ctx context.Context, t target, part string) (dir string, subs []subtitle, err error) {
	full, _, err := a.resolve(ctx, t, part)
	if err != nil {
		return "", nil, err
	}
	dir, file := path.Dir(full), path.Base(full)
	stem, _ := splitExt(file)
	entries, err := a.list(ctx, t.c, dir)
	if err != nil {
		return "", nil, err
	}
	subs = []subtitle{}
	for _, e := range entries {
		s, ext := splitExt(e.Name)
		if e.IsDir || !subtitleExt[ext] || len(s) < len(stem) || !strings.EqualFold(s[:len(stem)], stem) {
			continue
		}
		label := s[len(stem):]
		if label != "" && label[0] != '.' { // “电影2.srt”不是“电影.mkv”的字幕
			continue
		}
		subs = append(subs, subtitle{ID: e.Name, Label: strings.TrimPrefix(label, "."), Format: ext})
	}
	sort.SliceStable(subs, func(i, j int) bool { return naturalLess(subs[i].ID, subs[j].ID) })
	return dir, subs, nil
}

// subtitles 列出一集视频的外挂字幕；带 embedded=1 时列出视频里自带的字幕（要读文件头，比较慢，所以分开请求）。
func (a *lb) subtitles(w http.ResponseWriter, r *http.Request) {
	t, ok := a.locate(w, r, r.Context())
	if !ok {
		return
	}
	if t.kind != "video" {
		writeErr(w, http.StatusNotFound, "not_found", "没有这一项。")
		return
	}
	if r.URL.Query().Get("embedded") == "1" {
		a.embeddedSubtitles(w, r, t)
		return
	}
	_, subs, err := a.subtitleList(r.Context(), t, r.URL.Query().Get("part"))
	if err != nil {
		a.notFoundOrFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subtitles": subs})
}

// subtitleFile 转发一个外挂字幕的原始字节；“embed:N”是视频里自带的字幕。
func (a *lb) subtitleFile(w http.ResponseWriter, r *http.Request) {
	if id := r.URL.Query().Get("sub"); strings.HasPrefix(id, embedPrefix) {
		t, ok := a.locate(w, r, r.Context())
		if !ok {
			return
		}
		if t.kind != "video" {
			writeErr(w, http.StatusNotFound, "not_found", "没有这一项。")
			return
		}
		a.embeddedSubtitleFile(w, r, t, id)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	t, ok := a.locate(w, r, ctx)
	if !ok {
		return
	}
	q := r.URL.Query()
	dir, subs, err := a.subtitleList(ctx, t, q.Get("part"))
	if err != nil || t.kind != "video" {
		writeErr(w, http.StatusNotFound, "not_found", "没有这一项。")
		return
	}
	id := q.Get("sub")
	found := false
	for _, s := range subs {
		found = found || s.ID == id
	}
	if !found {
		writeErr(w, http.StatusNotFound, "not_found", "没有这个字幕。")
		return
	}
	res, err := t.c.Download(ctx, path.Join(dir, id), "", "")
	if err != nil {
		fail(w, err)
		return
	}
	defer res.Body.Close()
	if res.ContentLength > maxSubtitle {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "这个字幕文件太大了。")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	out, done := gzipBody(w, r)
	defer done()
	io.Copy(out, io.LimitReader(res.Body, maxSubtitle))
}
