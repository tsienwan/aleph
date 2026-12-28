package server

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 足迹：每天看了多久、看过和看完了哪些。时长按两次报进度之间隔了多久算，隔太久的（暂停、放下手机）不算。

const (
	gapVideo = 45 * time.Second
	gapRead  = 4 * time.Minute // 一页可以看很久
	histShow = 120             // 页面上列最近多少部
)

var dayRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

type footprints struct {
	h    *store.History
	mu   sync.Mutex
	last map[string]footstep
}

type footstep struct {
	at  time.Time
	pos float64
}

// viewerDay 是看的人那边的日期：页面自己报的，和服务器的日期差得太多时不信。
func viewerDay(s string, now time.Time) string {
	if dayRe.MatchString(s) {
		if d, err := time.Parse("2006-01-02", s); err == nil && d.Sub(now).Abs() < 49*time.Hour {
			return s
		}
	}
	return now.Format("2006-01-02")
}

// step 是报了一次进度。
func (f *footprints) step(kind, dir, name, part, day string, pos float64, done bool, now time.Time) {
	if f == nil || f.h == nil {
		return
	}
	key := kind + "\x00" + dir + "\x00" + name + "\x00" + part
	gap := gapRead
	if kind == "video" {
		gap = gapVideo
	}
	f.mu.Lock()
	secs := int64(0)
	if l, ok := f.last[key]; ok && pos != l.pos {
		if d := now.Sub(l.at); d > 0 && d <= gap {
			secs = int64(d.Round(time.Second).Seconds())
		}
	}
	for k, l := range f.last {
		if now.Sub(l.at) > gapRead {
			delete(f.last, k)
		}
	}
	f.last[key] = footstep{now, pos}
	f.mu.Unlock()
	f.h.Add(kind, dir, name, viewerDay(day, now), secs, done, now)
}

type seenView struct {
	Item
	First int64 `json:"first"`
	Last  int64 `json:"last"`
	Secs  int64 `json:"secs"`
	Done  int64 `json:"done,omitempty"`
}

// itemOf 按名字拼出一项给页面画卡片用，不去 Lumibox 查。
func (a *lb) itemOf(st store.State, kind, dir, name string) Item {
	title := name
	if stem, ext := splitExt(name); videoExt[ext] || comicExt[ext] || novelExt[ext] {
		title = stem
	}
	it := Item{ID: name, Dir: dir, Kind: kind, Title: title, Favorite: isFavorite(st, kind, dir, name),
		Cover: "/api/v1/cover?" + url.Values{"kind": {kind}, "dir": {dir}, "name": {name}, "v": {"0"}}.Encode()}
	a.decorate(&it)
	return it
}

func (a *lb) history(w http.ResponseWriter, r *http.Request) {
	if a.o.Demo && a.o.Store.Lumibox().URL == "" {
		writeJSON(w, http.StatusOK, demoHistory(time.Now()))
		return
	}
	if a.foot == nil || a.foot.h == nil {
		writeErr(w, http.StatusInternalServerError, "history_broken", "足迹的文件读不了，看看日志。")
		return
	}
	days, works, paused := a.foot.h.View()
	st := a.o.Store.Get()
	list, done := []seenView{}, 0
	for _, x := range works {
		if x.Done > 0 {
			done++
		}
		if len(list) < histShow && st.Lumibox.Libraries.Has(x.Kind, x.Dir) {
			list = append(list, seenView{Item: a.itemOf(st, x.Kind, x.Dir, x.Name), First: x.First, Last: x.Last, Secs: x.Secs, Done: x.Done})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": days, "works": list, "total": len(works), "done": done, "paused": paused})
}

// setHistory 停下或继续记、全部清空、去掉其中一部。
func (a *lb) setHistory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Do   string `json:"do"` // pause | resume | clear | forget
		Kind string `json:"kind"`
		Dir  string `json:"dir"`
		Name string `json:"name"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if a.foot == nil || a.foot.h == nil {
		writeErr(w, http.StatusInternalServerError, "history_broken", "足迹的文件读不了，看看日志。")
		return
	}
	var err error
	switch in.Do {
	case "pause", "resume":
		err = a.foot.h.Pause(in.Do == "pause")
	case "clear":
		err = a.foot.h.Clear()
	case "forget":
		err = a.foot.h.Forget(in.Kind, in.Dir, in.Name)
	default:
		writeErr(w, http.StatusBadRequest, "bad_request", "没有这一项。")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	a.history(w, r)
}

// demoHistory 是演示数据里的足迹：按日期算出来的，每次都一样。
func demoHistory(now time.Time) map[string]any {
	days := map[string]store.Day{}
	for i := range 120 {
		d := now.AddDate(0, 0, -i)
		n := int64(d.YearDay()*7919+d.Year()) % 97
		if n%4 == 0 && i > 0 {
			continue
		}
		v := store.Day{Video: n * 70, Novel: (n * 31 % 50) * 60, Comic: (n * 17 % 23) * 60}
		if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
			v.Video += 3600
		}
		days[d.Format("2006-01-02")] = v
	}
	works, done := []seenView{}, 0
	for i, it := range demoItems {
		if i%5 == 4 {
			continue
		}
		at := now.Add(-time.Duration(i*i*5+2) * time.Hour)
		v := seenView{Item: it, First: at.AddDate(0, 0, -3).Unix(), Last: at.Unix(), Secs: int64(i*41%17+2) * 900}
		if it.Progress == 0 {
			v.Done = at.Unix()
			done++
		}
		works = append(works, v)
	}
	return map[string]any{"days": days, "works": works, "total": len(works), "done": done, "paused": false}
}

// ---------- 清理空间 ----------

// clearStore 清掉能重新生成的东西：转换好的视频，或者存着的封面。正在转换的不动。
func (a *lb) clearStore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		What string `json:"what"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var freed int64
	switch in.What {
	case "remux":
		freed = a.rx.clear()
	case "covers":
		freed = a.art.clear()
	default:
		writeErr(w, http.StatusBadRequest, "bad_request", "没有这一项。")
		return
	}
	a.cache.reset()
	writeJSON(w, http.StatusOK, map[string]int64{"freed": freed})
}

// clear 删掉转换好的视频、取出来的字幕和截的封面，返回腾出了多少字节。正在转的那一个和它的临时文件留着。
func (r *remuxer) clear() int64 {
	if r.o.Dir == "" {
		return 0
	}
	r.mu.Lock()
	busy := map[string]bool{}
	for id, j := range r.jobs {
		if j.State == "waiting" || j.State == "running" {
			busy[id] = true
			busy[jobID(j.key)] = true // 转换顺带取出的字幕使用独立于设备策略的编号。
		} else {
			if j.live != nil {
				j.live.mu.Lock()
				j.live.expired = true
				os.Remove(r.path(id) + ".part")
				j.live.mu.Unlock()
			}
			delete(r.jobs, id)
		}
	}
	for id := range r.subJobs {
		busy[id] = true
	}
	for id := range r.frameJobs {
		busy[id] = true
	}
	r.mu.Unlock()
	names, _ := filepath.Glob(filepath.Join(r.o.Dir, "*"))
	return removeFiles(names, func(base string) bool {
		for id := range busy {
			if len(base) >= len(id) && base[:len(id)] == id {
				return true
			}
		}
		return filepath.Ext(base) == ".part"
	})
}

func (s *coverStore) clear() int64 {
	if s.dir == "" {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	names, _ := filepath.Glob(filepath.Join(s.dir, "*"))
	return removeFiles(names, func(base string) bool { return filepath.Ext(base) == ".tmp" })
}

func removeFiles(names []string, keep func(base string) bool) int64 {
	var freed int64
	for _, n := range names {
		st, err := os.Stat(n)
		if err != nil || !st.Mode().IsRegular() || keep(filepath.Base(n)) {
			continue
		}
		if os.Remove(n) == nil {
			freed += st.Size()
		}
	}
	return freed
}
