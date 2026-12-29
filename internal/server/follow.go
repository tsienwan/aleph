package server

import (
	"context"
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 追更：收藏的、最近在看的作品，定时看看里面有没有多出新的一集（一话、一卷），有就放进铃铛、推一条通知。
// 只看 Lumibox 里已经有的文件，不去外面查有没有出新的。

const (
	followFirst = time.Minute         // 启动后多久看第一次
	followEvery = 30 * time.Minute    // 之后多久看一次
	followIdle  = 60 * 24 * time.Hour // 这么久没看、也没收藏的，不再当作在追
	followMax   = 100                 // 一次最多看多少部，免得把网盘的接口打满
)

func (a *lb) followed(t target, list []part) store.Followed {
	title := t.e.Name
	if !t.e.IsDir {
		title, _ = splitExt(t.e.Name)
	}
	if a.o.Infos != nil {
		if in, ok := a.o.Infos.Get(t.kind, t.dir, t.e.Name); ok && in.Title != "" {
			title = in.Title
		}
	}
	f := store.Followed{Kind: t.kind, Dir: t.dir, Name: t.e.Name, Title: title}
	for _, p := range list {
		if p.Same {
			continue // 同一集又下了一个版本，不算多了一集
		}
		f.Parts = append(f.Parts, store.FollowedPart{ID: p.ID, Title: p.Title})
	}
	return f
}

// following 是正在追的作品：收藏的在前，再是最近看过的。分开放的系列算在它归到的那一项上。
func (a *lb) following(ctx context.Context) []playRef {
	st := a.o.Store.Get()
	c := lumibox.New(st.Lumibox.URL, st.Lumibox.Token)
	groups, seen, out := map[[2]string]grouping{}, map[playRef]bool{}, []playRef{}
	add := func(kind, dir, name string) {
		if !st.Lumibox.Libraries.Has(kind, dir) || hiddenPath(st.Lumibox, store.MediaPart(dir, name, "")) || len(out) >= followMax {
			return
		}
		k := [2]string{kind, dir}
		g, ok := groups[k]
		if !ok {
			g = a.groupOf(ctx, c, kind, dir)
			groups[k] = g
		}
		name, _ = g.owner(name, "")
		if r := (playRef{kind, dir, name}); !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	for _, f := range st.Favorites {
		if f.Visible(st.Lumibox.Connection) {
			add(f.Kind, f.Dir, f.Name)
		}
	}
	since := time.Now().Add(-followIdle).Unix()
	for _, p := range st.Progress {
		if p.Updated >= since {
			add(p.Kind, p.Dir, p.Name)
		}
	}
	return out
}

// follow 看一遍正在追的作品。读不到的（网盘掉线、文件没了）跳过，下次再看。
func (a *lb) follow(ctx context.Context) {
	if a.news == nil || a.o.Store.Lumibox().URL == "" {
		return
	}
	list := a.following(ctx)
	keep := map[playRef]bool{}
	for _, r := range list {
		keep[r] = true
		t, err := a.lookup(ctx, r.Kind, r.Dir, r.Name)
		if err != nil || !t.e.IsDir || a.renaming(t.full) {
			continue // 单个文件不会多出一集；正在改名的可能新旧两份都在，改完再看
		}
		parts, err := a.parts(ctx, t)
		if err != nil {
			continue
		}
		if err := a.news.Observe(a.followed(t, parts), time.Now()); err != nil {
			log.Printf("记下追更：%v", err)
			return
		}
	}
	if ctx.Err() == nil && len(list) < followMax {
		if err := a.news.Forget(func(kind, dir, name string) bool { return keep[playRef{kind, dir, name}] }); err != nil {
			log.Printf("清理追更记录：%v", err)
		}
	}
}

func (a *lb) followLoop(ctx context.Context) {
	t := time.NewTimer(followFirst)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		c, cancel := context.WithTimeout(ctx, 10*time.Minute)
		a.follow(c)
		cancel()
		t.Reset(followEvery)
	}
}

// updateItems 是铃铛里“追的有更新”那几条，点进去是作品的详情页；打开过详情页就没了。
func (a *lb) updateItems() []InboxItem {
	if a.news == nil {
		return nil
	}
	// 铃铛也可能用于锁屏推送，不能继承查看它的设备当前的解锁状态。
	cfg := a.o.Store.Lumibox()
	ctx, cancel := context.WithTimeout(context.Background(), inboxFetchMax)
	defer cancel()
	visible := a.summaryVisible(ctx, cfg)
	out := []InboxItem{}
	for _, u := range a.news.Updates() {
		if !cfg.Libraries.Has(u.Kind, u.Dir) || hiddenPath(cfg, store.MediaPart(u.Dir, u.Name, u.Part)) || !visible(u.Dir, u.Name) {
			continue
		}
		if len(out) == inboxPerKind {
			break
		}
		out = append(out, InboxItem{ID: "update:" + workKey(u.Kind, u.Dir, u.Name) + ":" + workKey("", "", u.Part)[:8], Kind: "update",
			Title: clipInbox(u.Title), Detail: clipInbox(u.PartTitle), At: u.At, Count: u.N,
			Link: "/title/" + u.Kind + "/" + url.PathEscape(u.Name) + "?dir=" + url.QueryEscape(u.Dir)})
	}
	return out
}

// taskTitle 是一个离线下载任务该显示的名字：从资源搜索里加的用当时的名字；磁力链自己带名字的取出来；别的照原样。
func (a *lb) taskTitle(origin string, t lumibox.Task) string {
	if a.news != nil {
		if s := a.news.TaskName(origin, t.ID); s != "" {
			return s
		}
	}
	s := strings.TrimPrefix(t.Title, "离线下载 ")
	if q, ok := strings.CutPrefix(s, "magnet:?"); ok {
		if v, err := url.ParseQuery(q); err == nil && v.Get("dn") != "" {
			return v.Get("dn")
		}
	}
	return s
}

// byAgent 报告一个下载任务是不是 Agent 交出去的。
func (a *lb) byAgent(origin string, t lumibox.Task) bool {
	return a.news != nil && a.news.FromAgent(origin, t.ID, t.CreatedAt)
}
