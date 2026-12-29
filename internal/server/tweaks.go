package server

import (
	"math"
	"net/http"

	"github.com/tsienwan/aleph/internal/store"
)

const (
	maxTweaks   = 500
	maxIntro    = 600 // 片头最长多少秒
	maxOutro    = 900 // 片尾最长多少秒
	maxSubShift = 120 // 字幕最多挪多少秒
)

// setTweak 记下一部剧的片头片尾和字幕偏移；全是 0 就是去掉这一条。
func (a *lb) setTweak(w http.ResponseWriter, r *http.Request) {
	var in store.Tweak
	if !readJSON(w, r, &in) {
		return
	}
	dir := libDir(a.o.Store.Lumibox().Libraries, "video", in.Dir)
	ok := func(f, lo, hi float64) bool { return !math.IsNaN(f) && f >= lo && f <= hi }
	if dir == "" || !validName(in.Name) || len(in.Name) > 512 ||
		!ok(in.Intro, 0, maxIntro) || !ok(in.Outro, 0, maxOutro) || !ok(in.Sub, -maxSubShift, maxSubShift) {
		writeErr(w, http.StatusBadRequest, "bad_tweak", "片头最长 10 分钟，片尾最长 15 分钟，字幕最多挪 2 分钟。")
		return
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if a.staleMedia(r.Context(), dir, in.Name, "") {
		writeErr(w, http.StatusNotFound, "not_found", "这项内容已删除。")
		return
	}
	in.Dir = dir
	err := a.o.Store.Update(func(s *store.State) {
		next := []store.Tweak{}
		if in.Intro != 0 || in.Outro != 0 || in.Sub != 0 {
			next = append(next, in)
		}
		for _, t := range s.Tweaks {
			if (t.Dir != dir || t.Name != in.Name) && len(next) < maxTweaks {
				next = append(next, t)
			}
		}
		s.Tweaks = next
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tweakView(in))
}

func tweakView(t store.Tweak) map[string]float64 {
	return map[string]float64{"intro": t.Intro, "outro": t.Outro, "sub": t.Sub}
}

func tweakOf(st store.State, dir, name string) store.Tweak {
	for _, t := range st.Tweaks {
		if t.Dir == dir && t.Name == name {
			return t
		}
	}
	return store.Tweak{}
}
