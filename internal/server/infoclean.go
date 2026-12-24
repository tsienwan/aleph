package server

import (
	"context"
	"log"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
)

const (
	infoFirst = 10 * time.Minute // 启动以后多久清理第一次
	infoEvery = 24 * time.Hour
)

// infoLoop 每天把作品资料清理一次。只列库目录看作品还在不在，不访问资料网站。
func (a *lb) infoLoop(ctx context.Context) {
	if a.o.Infos == nil {
		return
	}
	t := time.NewTimer(infoFirst)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		c, cancel := context.WithTimeout(ctx, 10*time.Minute)
		a.cleanInfos(c, time.Now())
		cancel()
		t.Reset(infoEvery)
	}
}

// cleanInfos 先看每部作品还在不在网盘里，再清掉没人用的人和图片。
func (a *lb) cleanInfos(ctx context.Context, now time.Time) {
	cfg := a.o.Store.Lumibox()
	if cfg.URL != "" {
		c := lumibox.New(cfg.URL, cfg.Token)
		for _, kind := range []string{"video", "comic", "novel"} {
			for _, dir := range cfg.Libraries.Of(kind) {
				if a.acquire(ctx) != nil {
					return
				}
				list, err := c.List(ctx, dir) // 不用缓存：要的是这会儿真的在不在
				a.release()
				if err != nil || len(list) == 0 {
					continue // 读不到、是空的，多半是网盘没挂上，不是作品都没了
				}
				names := make([]string, len(list))
				for i, e := range list {
					names[i] = e.Name
				}
				if err := a.o.Infos.Present(kind, dir, names, now); err != nil {
					log.Printf("记下不在网盘里的作品：%v", err)
				}
			}
		}
	}
	if _, err := a.o.Infos.Sweep(now); err != nil {
		log.Printf("清理作品资料：%v", err)
	}
}
