package server

import (
	"context"
	"net/http"
	"path"
	"slices"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 看完一集之后，“继续看”里换成下一集；整部看完才从那里消失。

const (
	upNextMax     = 8 // 首页最多替多少部去查有没有下一集（每部要列一次目录）
	upNextTimeout = 4 * time.Second
)

// 漫画按页码判断，哪怕只剩最后一页也要留在这一卷。视频和小说沿用原有阈值。
func finished(p store.Progress) bool {
	if p.Kind == "comic" {
		return p.Total > 0 && p.Pos >= p.Total
	}
	return p.Total > 0 && p.Pos/p.Total >= 0.97
}

// after 给出看完 p 之后接着看的那一部分；没有下一部分时 ok 是 false。同一集、同一部片的另一个版本不算下一部分。
func after(list []part, p store.Progress) (next store.Progress, ok bool) {
	at := slices.IndexFunc(list, func(x part) bool { return x.ID == p.Part })
	if at < 0 {
		return p, false
	}
	for _, x := range list[at+1:] {
		if !x.Same {
			p.Part, p.Pos, p.Total = x.ID, 0, 0
			return p, true
		}
	}
	return p, false
}

// lastPart 是最后一集；同一集有几个版本时是第一个。
func lastPart(list []part) string {
	for _, x := range slices.Backward(list) {
		if !x.Same {
			return x.ID
		}
	}
	return ""
}

// upNext 从最近看完一集的几部里查出下一集，按进度在列表里的下标返回。查不到（没有下一集、一时连不上）的不在里面。
func (a *lb) upNext(ctx context.Context, c *lumibox.Client, st store.State, kind string) map[int]store.Progress {
	ctx, cancel := context.WithTimeout(ctx, upNextTimeout)
	defer cancel()
	out := map[int]store.Progress{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	n := 0
	for i, p := range st.Progress {
		if n == upNextMax {
			break
		}
		if p.Hidden || p.Part == "" || !finished(p) || (kind != "" && p.Kind != kind) || !st.Lumibox.Libraries.Has(p.Kind, p.Dir) {
			continue
		}
		n++
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := target{c: c, kind: p.Kind, dir: p.Dir, full: path.Join(p.Dir, p.Name), e: lumibox.Entry{Name: p.Name, IsDir: true}}
			list, err := a.parts(ctx, t)
			if err != nil {
				return
			}
			if q, ok := after(list, p); ok {
				mu.Lock()
				out[i] = q
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}

// markProgress 手动改一项的状态：done 是整部看完了，none 是当作没看过，hidden 是从“继续看”里拿掉（位置还留着）。
func (a *lb) markProgress(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind  string `json:"kind"`
		Dir   string `json:"dir"`
		Name  string `json:"name"`
		State string `json:"state"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.State != "done" && in.State != "none" && in.State != "hidden" {
		writeErr(w, http.StatusBadRequest, "bad_request", "进度的内容不对。")
		return
	}
	dir := libDir(a.o.Store.Lumibox().Libraries, in.Kind, in.Dir)
	if dir == "" || !validName(in.Name) || len(in.Name) > 512 {
		writeErr(w, http.StatusBadRequest, "bad_request", "没有这一项。")
		return
	}
	last := ""
	if in.State == "done" {
		t, err := a.lookup(r.Context(), in.Kind, dir, in.Name)
		if err != nil {
			a.notFoundOrFail(w, err)
			return
		}
		list, err := a.parts(r.Context(), t)
		if err != nil {
			fail(w, err)
			return
		}
		last = lastPart(list)
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if in.State == "done" && a.staleMedia(r.Context(), dir, in.Name, last) {
		writeErr(w, http.StatusNotFound, "not_found", "这项内容已删除。")
		return
	}
	err := a.o.Store.Update(func(s *store.State) {
		next := make([]store.Progress, 0, len(s.Progress)+1)
		if in.State == "done" {
			next = append(next, store.Progress{Kind: in.Kind, Dir: dir, Name: in.Name, Part: last, Pos: 1, Total: 1, Updated: time.Now().Unix()})
		}
		for _, p := range s.Progress {
			if p.Kind == in.Kind && p.Dir == dir && p.Name == in.Name {
				if in.State != "hidden" {
					continue
				}
				p.Hidden = true
			}
			if len(next) < maxProgress {
				next = append(next, p)
			}
		}
		s.Progress = next
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	if in.State == "done" && a.foot != nil && a.foot.h != nil {
		a.foot.h.Add(in.Kind, dir, in.Name, "", 0, true, time.Now())
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
