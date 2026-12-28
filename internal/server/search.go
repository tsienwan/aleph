package server

import (
	"context"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 搜索和离线下载。搜索用 Lumibox 自己的索引，只在令牌限定的目录里找；
// 离线下载交给 Lumibox 去拉，Aleph 只提交链接、显示进度，不经手下载的内容。

const (
	maxSearchHits = 200
	maxLinks      = 20
	maxLinkLen    = 4096
)

// playRef 指向媒体库里的一项，搜索结果里有它就能直接打开播放或阅读。
type playRef struct {
	Kind string `json:"kind"`
	Dir  string `json:"dir"`
	Name string `json:"name"`
}

type searchHit struct {
	Path  string   `json:"path"`
	Name  string   `json:"name"`
	Dir   string   `json:"dir"`
	IsDir bool     `json:"is_dir"`
	Size  int64    `json:"size"`
	Mtime int64    `json:"mtime"`
	Thumb string   `json:"thumb,omitempty"`
	Play  *playRef `json:"play,omitempty"`
}

var kindExts = map[string]map[string]bool{"video": videoExt, "comic": comicExt, "novel": novelExt}

// mediaRef 判断一条结果是不是媒体库里的一项：它得直接放在某个库目录下，并且是文件夹或认得的文件。
func mediaRef(libs interface {
	Has(kind, dir string) bool
}, dir, name string, isDir bool) *playRef {
	_, ext := splitExt(name)
	for _, kind := range []string{"video", "comic", "novel"} {
		if libs.Has(kind, dir) && (isDir || kindExts[kind][ext]) && !strings.HasPrefix(name, ".") {
			return &playRef{Kind: kind, Dir: dir, Name: name}
		}
	}
	return nil
}

func (a *lb) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || utf8.RuneCountInString(q) > 100 {
		writeErr(w, http.StatusBadRequest, "bad_query", "搜索词不能为空，也不能超过 100 个字。")
		return
	}
	cfg := a.o.Store.Lumibox()
	if cfg.URL == "" {
		writeJSON(w, http.StatusOK, map[string]any{"state": "disconnected", "indexed": false, "items": []searchHit{}})
		return
	}
	scope := cfg.Root()
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := a.acquire(ctx); err != nil {
		return
	}
	res, err := lumibox.New(cfg.URL, cfg.Token).Search(ctx, q, scope)
	a.release()
	if err != nil {
		fail(w, err)
		return
	}
	items := make([]searchHit, 0, min(len(res.Hits), maxSearchHits))
	for _, h := range res.Hits {
		full := cleanDir(h.Path)
		if full == "" || full == "/" || len(items) >= maxSearchHits {
			continue
		}
		dir, name := path.Dir(full), path.Base(full)
		it := searchHit{Path: full, Name: name, Dir: dir, IsDir: h.IsDir, Size: h.Size, Mtime: h.Mtime}
		if _, ext := splitExt(name); !h.IsDir && imageExt[ext] {
			it.Thumb = "/api/v1/files/thumb?" + url.Values{"path": {full}, "v": {strconv.FormatInt(h.Size, 10) + "-" + strconv.FormatInt(h.Mtime, 10)}}.Encode()
		}
		it.Play = mediaRef(cfg.Libraries, dir, name, h.IsDir)
		items = append(items, it)
	}
	writeJSON(w, http.StatusOK, map[string]any{"state": "ok", "indexed": res.Indexed > 0, "items": items, "more": len(res.Hits) > maxSearchHits})
}

// validLink 只认 http(s) 链接和磁力链，和 Lumibox 一致。
func validLink(s string) bool {
	low := strings.ToLower(s)
	if len(s) > maxLinkLen || strings.ContainsAny(s, " \t\r\n\x00") {
		return false
	}
	if strings.HasPrefix(low, "magnet:?") {
		return true
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (a *lb) offline(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URLs []string `json:"urls"`
		Dst  string   `json:"dst"`
		Save *saveAs  `json:"save"` // 要存成什么，只有一个链接时才行；没有就原样存
	}
	if !readJSON(w, r, &in) {
		return
	}
	var c *lumibox.Client
	var connection string
	if !a.demo() {
		if connection, c = a.connection(w); c == nil {
			return
		}
	}
	dst := cleanDir(in.Dst)
	if dst == "" {
		writeErr(w, http.StatusBadRequest, "bad_path", "目录要写成以 / 开头的路径。")
		return
	}
	links := []string{}
	for _, u := range in.URLs {
		if u = strings.TrimSpace(u); u == "" {
			continue
		}
		if !validLink(u) {
			writeErr(w, http.StatusBadRequest, "bad_link", "只支持 http(s) 链接和磁力链。")
			return
		}
		links = append(links, u)
	}
	if len(links) == 0 || len(links) > maxLinks || in.Save != nil && len(links) > 1 {
		writeErr(w, http.StatusBadRequest, "bad_link_count", "一次添加 1 到 20 个链接。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	p := parcel{links: links, deal: deal{dst: dst}}
	if in.Save != nil {
		ok := false
		if p.deal, ok = a.agree(ctx, w, c, *in.Save, linkName(links[0]), nil, dst); !ok {
			return
		}
	}
	if a.demo() {
		demoHand(w, p)
		return
	}
	ids, err := a.hand(ctx, c, connection, p)
	if err != nil {
		handFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": ids})
}

// downloads 列出离线下载任务（只看离线下载，Lumibox 的其他后台任务不在这里显示），最新的在前。
func (a *lb) downloads(w http.ResponseWriter, r *http.Request) {
	cfg := a.o.Store.Lumibox()
	if a.demo() {
		writeJSON(w, http.StatusOK, map[string]any{"state": "ok", "tasks": a.demoTasks(time.Now())})
		return
	}
	if cfg.URL == "" {
		writeJSON(w, http.StatusOK, map[string]any{"state": "disconnected", "tasks": []lumibox.Task{}})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	c := lumibox.New(cfg.URL, cfg.Token)
	ts, err := c.Tasks(ctx)
	if err != nil {
		fail(w, err)
		return
	}
	out := []taskRow{}
	plans := map[string]store.Plan{}
	if a.news != nil {
		plans = a.plansFor(cfg.URL)
	}
	// 保持最新的在前，优先给未结束的下载留位置，避免旧的暂停任务被历史记录挤掉。
	const limit = 100
	history := limit
	for _, t := range ts {
		if t.Kind == "offline" && taskAlive(t) {
			history--
		}
	}
	for _, t := range ts {
		if t.Kind != "offline" {
			continue
		}
		if !taskAlive(t) {
			if history <= 0 {
				continue
			}
			history--
		}
		t.Title = a.taskTitle(cfg.Connection, t)
		out = append(out, taskRow{Task: t, Ref: taskRef(cfg.Connection, t), Agent: a.byAgent(cfg.Connection, t), Saved: a.savedOf(t, plans)})
		if len(out) == limit {
			break
		}
	}
	if !a.currentConnection(c, cfg.Connection) {
		writeErr(w, http.StatusConflict, "task_changed", "这个下载刚刚变了样子，看一眼再点。")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"state": "ok", "tasks": out})
}
