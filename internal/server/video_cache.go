package server

import (
	"net/http"

	"github.com/tsienwan/aleph/internal/store"
)

const maxCacheGiB = 1024

func (r *remuxer) cacheLimit() int64 {
	if gib := r.cacheGiB.Load(); gib > 0 {
		return gib << 30
	}
	return r.o.MaxBytes
}

// 启动参数给出初始额度，显式关闭转换的实例不能从页面开启。
func (a *lb) videoCache(w http.ResponseWriter, r *http.Request) {
	rx := a.rx
	enabled := rx.o.Dir != "" && rx.o.MaxBytes > 0
	if r.Method == http.MethodPut {
		var in struct {
			GiB *int `json:"override_gib"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		if in.GiB == nil || *in.GiB < 0 || *in.GiB > maxCacheGiB {
			writeErr(w, 400, "bad_cache_limit", "请选择启动默认值或输入 1 到 1024 之间的整数。")
			return
		}
		if !enabled {
			writeErr(w, 409, "cache_disabled", "启动时已关闭视频转换。")
			return
		}
		// 保存与切换额度串行进行，失败时沿用原额度。读流和等待 FFmpeg 不持有此锁。
		rx.cacheMu.Lock()
		before := rx.cacheLimit()
		err := a.o.Store.Update(func(s *store.State) { s.RemuxCacheGiB = *in.GiB })
		if err == nil {
			rx.cacheGiB.Store(int64(*in.GiB))
		}
		rx.cacheMu.Unlock()
		if err != nil {
			writeErr(w, 500, "save_failed", "保存失败。")
			return
		}
		if rx.cacheLimit() < before {
			rx.evict(0)
		}
	}
	result := map[string]any{
		"enabled": enabled, "default_gib": rx.o.MaxBytes >> 30, "override_gib": rx.cacheGiB.Load(), "max_gib": maxCacheGiB,
	}
	if enabled {
		if free, ok := rx.availableBytes(rx.o.Dir); ok {
			result["free_bytes"] = free
		}
	}
	writeJSON(w, 200, result)
}
