package server

import (
	"context"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
)

// 快速打开：在媒体库的标题、会话、主机名里找，边打字边出结果。页面和设置项由界面自己找（名字要按语言翻译）。
// 会话搜索（在聊过的内容里找）和“随便挑一部”也在这里。

const (
	jumpMax    = 6 // 每一类最多几条
	jumpWait   = 4 * time.Second
	findMax    = 30
	findAround = 40 // 命中的地方前后各带多少字
)

// rank 给一个名字打分：开头就对上的最好，其次是从一个词的开头对上，再是中间对上；对不上是 -1。
func rank(name, q string) int {
	name = strings.ToLower(name)
	i := strings.Index(name, q)
	switch {
	case i < 0:
		return -1
	case name == q:
		return 0
	case i == 0:
		return 1
	case strings.ContainsAny(name[i-1:i], " -_·.（([《"):
		return 2
	}
	return 3
}

// best 挑出对得上的，最好的在前。一样东西有几个名字时，哪个对得上都算，按最好的那个排。
func best[T any](list []T, q string, names ...func(T) string) []T {
	type hit struct {
		v T
		n int
	}
	hits := []hit{}
	for _, v := range list {
		n := -1
		for _, name := range names {
			if x := rank(name(v), q); x >= 0 && (n < 0 || x < n) {
				n = x
			}
		}
		if n >= 0 {
			hits = append(hits, hit{v, n})
		}
	}
	slices.SortStableFunc(hits, func(x, y hit) int { return x.n - y.n })
	out := []T{}
	for _, h := range hits {
		if len(out) == jumpMax {
			break
		}
		out = append(out, h.v)
	}
	return out
}

// library 是整个媒体库（三类合在一起）。读不到的目录跳过。
func (a *lb) library(ctx context.Context, kinds ...string) []Item {
	cfg := a.o.Store.Lumibox()
	if cfg.URL == "" {
		if !a.o.Demo {
			return nil
		}
		out := []Item{}
		for _, it := range demoItems {
			if slices.Contains(kinds, it.Kind) {
				out = append(out, it)
			}
		}
		return out
	}
	c := lumibox.New(cfg.URL, cfg.Token)
	parts := make([][]Item, len(kinds))
	var wg sync.WaitGroup
	for i, kind := range kinds {
		if dirs := cfg.Libraries.Of(kind); len(dirs) > 0 {
			wg.Go(func() { parts[i], _, _ = a.collect(ctx, c, kind, dirs) })
		}
	}
	wg.Wait()
	return slices.Concat(parts...)
}

type jumper struct {
	a  *lb
	hw *ho
	ch *chat
}

func (j jumper) handle(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	out := map[string]any{"items": []Item{}, "chats": []chatSummary{}, "hosts": []jumpHost{}}
	if q == "" || len(q) > 200 {
		writeJSON(w, http.StatusOK, out)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), jumpWait)
	defer cancel()
	out["items"] = best(j.a.library(ctx, "video", "comic", "novel"), q, func(it Item) string { return it.Title })
	out["chats"] = best(j.ch.summaries(), q, func(c chatSummary) string { return c.Title })
	out["hosts"] = best(j.hw.names(), q, func(h jumpHost) string { return h.Alias }, func(h jumpHost) string { return h.Name })
	writeJSON(w, http.StatusOK, out)
}

// random 随便挑一部还没看过的；都看过了就从看过的里挑。not 是这一轮已经挑过的，换一个；
// 一轮挑完了返回空，由页面从头再来（没看过的挑完一轮不会改挑看过的）。
func (a *lb) random(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kinds := []string{"video", "comic", "novel"}
	if k := q.Get("kind"); k != "" {
		if !slices.Contains(kinds, k) {
			writeErr(w, http.StatusBadRequest, "bad_kind", "类型只能是 video、comic 或 novel")
			return
		}
		kinds = []string{k}
	}
	cfg := a.o.Store.Lumibox()
	all := a.library(r.Context(), kinds...)
	st := a.o.Store.Get()
	seen := map[[3]string]bool{}
	for _, p := range st.Progress {
		seen[[3]string{p.Kind, p.Dir, p.Name}] = true
	}
	if a.foot != nil && a.foot.h != nil {
		_, works, _ := a.foot.h.View()
		for _, x := range works {
			seen[[3]string{x.Kind, x.Dir, x.Name}] = true
		}
	}
	not := q["not"]
	pick := func(ok func(Item) bool) *Item {
		list := []Item{}
		for _, it := range all {
			if !slices.Contains(not, it.Kind+"/"+it.ID) && ok(it) {
				list = append(list, it)
			}
		}
		if len(list) == 0 {
			return nil
		}
		i := rand.IntN(len(list))
		a.addBackdrops(cfg, list[i:i+1])
		return &list[i]
	}
	unseen := func(it Item) bool { return it.Progress == 0 && !seen[[3]string{it.Kind, it.Dir, it.ID}] }
	fresh := slices.ContainsFunc(all, unseen)
	ok := unseen
	if !fresh {
		ok = func(Item) bool { return true }
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": pick(ok), "fresh": fresh})
}

// ---------- 在聊过的内容里找 ----------

type chatHit struct {
	chatSummary
	Snippet string `json:"snippet"` // 命中的地方，前后各带几个字；只对上标题时为空
	Role    string `json:"role,omitempty"`
	At      int64  `json:"at,omitempty"`
	N       int    `json:"n"` // 这个会话里一共有几条消息对上
}

func (c *chat) find(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	out := []chatHit{}
	if q != "" && len(q) <= 200 {
		for _, s := range c.summaries() {
			ch, ok := c.o.Chats.Get(s.ID)
			if !ok {
				continue
			}
			h := chatHit{chatSummary: s}
			for i := len(ch.Messages) - 1; i >= 0; i-- {
				m := ch.Messages[i]
				snip := around(m.Text, q)
				if snip == "" {
					continue
				}
				if h.N++; h.N == 1 { // 最近的那一条
					h.Snippet, h.Role, h.At = snip, m.Role, m.At
				}
			}
			if h.N > 0 || rank(ch.Title, q) >= 0 {
				out = append(out, h)
			}
			if len(out) == findMax {
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"chats": out})
}

// around 取出 text 里第一次出现 q（已经是小写）的地方，前后各带一点，换行压成空格；没有时返回空。
func around(text, q string) string {
	rs, low := []rune(text), []rune(strings.ToLower(text))
	want := []rune(q)
	if len(low) != len(rs) { // 个别字母变小写后长度会变，对不上位置
		low = rs
	}
	for i := 0; i+len(want) <= len(low); i++ {
		if !slices.Equal(low[i:i+len(want)], want) {
			continue
		}
		from, to := max(0, i-findAround), min(len(rs), i+len(want)+findAround)
		s := strings.Join(strings.Fields(string(rs[from:to])), " ")
		if !strings.ContainsAny(q, "*`") { // Markdown 的记号在摘要里只是杂音
			s = strings.NewReplacer("**", "", "`", "").Replace(s)
		}
		if from > 0 {
			s = "…" + s
		}
		if to < len(rs) {
			s += "…"
		}
		return s
	}
	return ""
}

func (c *chat) summaries() []chatSummary {
	c.mu.Lock()
	defer c.mu.Unlock()
	out, last := []chatSummary{}, c.o.Chats.Last()
	for _, ch := range c.o.Chats.List() {
		_, running := c.busy[ch.ID]
		m := last[ch.ID]
		out = append(out, chatSummary{Last: chatLine(m), Bad: m.State == "failed" || m.Error != "",
			ID: ch.ID, Agent: ch.Agent, Bot: ch.Bot, Title: ch.Title, TitleBy: ch.TitleBy, Updated: ch.Updated, Running: running})
	}
	return out
}

// jumpHost 是一台主机的真名和别名：打哪个都找得到，列出来的是别名（没有就是真名）。
type jumpHost struct {
	Name  string `json:"name"`
	Alias string `json:"alias,omitempty"`
}

// names 是最近一次读到的主机名；还没读过时是空的，不为了找名字专门去问一次。
func (h *ho) names() []jumpHost {
	if !h.o.Store.Get().Hosts {
		return []jumpHost{}
	}
	h.mu.Lock()
	hosts := h.hosts
	h.mu.Unlock()
	if h.demo() {
		hosts = demoHosts()
	}
	out := make([]jumpHost, len(hosts))
	for i, x := range hosts {
		out[i] = jumpHost{x.Name, x.Alias}
	}
	return out
}
