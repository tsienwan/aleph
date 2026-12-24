package store

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// 资料的清理，每天一次。换资料、删作品时都不当场删人和图：它们是几部作品共用的，
// 每天从头算一遍谁还用着，比给每样东西记引用数可靠。

const (
	goneAfter = 90 * 24 * time.Hour // 作品在网盘里连续这么久找不到才删它的资料：回收站里找回来还接得上
	looseFor  = 24 * time.Hour      // 没人用的图片至少放这么久，刚取到、还没记进作品的不会被删
)

// maxPhotos 是人和角色的照片一共最多占多少；超了先删最久没看的，看到时再取。测试里会改小。
var maxPhotos int64 = 200 << 20

// Present 按刚列出来的一个库目录更新里面的作品：找不到的记下从什么时候起找不到，又出现了就抹掉，太久的删掉资料。
// 目录读不到、列出来是空的，不要调用它：多半是网盘出了问题，不是作品没了。
func (s *Infos) Present(kind, dir string, names []string, now time.Time) error {
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next, changed := maps.Clone(s.m), false
	for k, it := range s.m {
		if it.Kind != kind || it.Dir != dir || have[it.Name] && it.Gone == 0 {
			continue
		}
		switch {
		case have[it.Name]:
			it.Gone = 0
		case it.Gone == 0:
			it.Gone = now.UnixMilli()
		case now.Sub(time.UnixMilli(it.Gone)) > goneAfter:
			delete(next, k)
			changed = true
			continue
		default:
			continue
		}
		next[k], changed = it, true
	}
	if !changed {
		return nil
	}
	return s.commit(next, nil)
}

// Sweep 清掉没有作品引用的人、没有人和作品用着的图片，照片占得太多时删掉最久没看的。
// 正在取资料时什么都不做，返回 false，明天再来。
func (s *Infos) Sweep(now time.Time) (bool, error) {
	if !s.busy.TryLock() {
		return false, nil
	}
	defer s.busy.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	people := maps.Clone(s.people)
	maps.DeleteFunc(people, func(ref string, _ Person) bool { return len(s.works[ref]) == 0 })
	if len(people) != len(s.people) {
		if err := s.savePeople(people); err != nil {
			return true, err
		}
		s.people = people
		s.index()
	}
	s.files.Lock()
	defer s.files.Unlock()
	list, err := os.ReadDir(s.dir)
	if err != nil {
		return true, err
	}
	type photo struct {
		name string
		size int64
		seen time.Time
	}
	var photos []photo
	total := int64(0)
	for _, e := range list {
		st, err := e.Info()
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		image := ImageName.MatchString(e.Name())
		im, used := s.used[e.Name()]
		switch {
		case !image && !strings.HasSuffix(e.Name(), ".tmp"):
		case !used:
			if now.Sub(st.ModTime()) > looseFor {
				os.Remove(filepath.Join(s.dir, e.Name()))
			}
		case im.URL != "" && !im.Cover:
			photos = append(photos, photo{e.Name(), st.Size(), st.ModTime()})
			total += st.Size()
		}
	}
	if total > maxPhotos {
		slices.SortFunc(photos, func(a, b photo) int { return a.seen.Compare(b.seen) })
		for _, p := range photos {
			if total <= maxPhotos*9/10 {
				break
			}
			if os.Remove(filepath.Join(s.dir, p.name)) == nil {
				total -= p.size
			}
		}
	}
	return true, nil
}
