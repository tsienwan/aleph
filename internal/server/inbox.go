package server

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 等你处理的事（顶栏的铃铛），从三处汇总：
//   - Agent 正在等你确认的回答（内存里正在进行的回答，不用访问别的服务）；
//   - Hostower 会话里还在等批准的请求（填了会话令牌才有）。批准只能在 Hostower 的网页上做，这里给出去那里的链接；
//   - Lumibox 里最近一天失败的离线下载。
//
// 另外还有两类只是告诉你一声的：追的作品有更新（见 follow.go）、离线下载完成。看过就没了，界面上和要处理的分开放。
//
// 每处单独取，哪一处连不上就跳过它、在结果里说一声，不让一个服务出问题就让整个铃铛报错。
// 看 Hostower 的会话不写审计，但也不用问得太勤；Lumibox 的缓存短一些。

// 缓存多久（测试里会改短）。
var (
	inboxHostTTL = 60 * time.Second
	inboxLumiTTL = 20 * time.Second
)

const (
	inboxFailWin  = 24 * time.Hour // 失败的下载在铃铛里留多久
	inboxDetail   = 200            // 补充说明最多多少字
	inboxPerKind  = 20
	inboxFetchMax = 10 * time.Second
)

// InboxItem 是铃铛里的一条。Title、Detail 是来源给的原文（请求的意图、会话标题、文件名、失败原因），按纯文本显示；
// 说明这是什么事的文字由界面按 Kind 自己写，后端不输出界面文案。
type InboxItem struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // approval（Hostower 待批准）| agent（Agent 等你确认）| download（下载失败）| update（追的有更新）| download_done（下载完成）
	Title    string `json:"title"`
	Detail   string `json:"detail,omitempty"`
	Level    string `json:"level,omitempty"` // 审批的风险等级，例如 L2
	At       int64  `json:"at,omitempty"`    // Unix 秒
	Link     string `json:"link,omitempty"`  // 站内路径，或 External 时是 Hostower 网页上这个请求的地址
	External bool   `json:"external,omitempty"`
	Count    int    `json:"count,omitempty"` // 更新了几集；登录连着错了几次
	What     string `json:"what,omitempty"`  // host：offline、disk、mem、traffic；login：failed（有人连着输错），空的是有新登录
	Value    int    `json:"value,omitempty"` // host：用到百分之几

	session string // login：是哪个会话登录的，给它自己看时不列
}

type inboxCache struct {
	key   string // 用的是哪个地址和令牌；设置一变就作废
	at    time.Time
	items []InboxItem
	err   bool
}

func (c *inboxCache) fresh(key string, ttl time.Duration) bool {
	return c.key == key && !c.at.IsZero() && time.Since(c.at) < ttl
}

type inbox struct {
	follows   *followService
	resources *agentRes
	o         Options
	ho        *ho
	ch        *chat
	lb        *lb
	al        *alarms  // 主机告警；测试里可以没有
	bk        *backups // 自动备份；测试里可以没有

	mu   sync.Mutex // 同一时间只有一个请求去取，别的等它的结果
	host inboxCache
	lumi inboxCache
}

func newInbox(o Options, h *ho, c *chat, a *lb) *inbox { return &inbox{o: o, ho: h, ch: c, lb: a} }

func (b *inbox) handle(w http.ResponseWriter, r *http.Request) {
	if b.o.Demo && b.o.Store.Lumibox().URL == "" {
		writeJSON(w, http.StatusOK, map[string]any{"inbox": demoInbox, "unreachable": []string{}})
		return
	}
	items, unreachable := b.collect(r.Context())
	if b.resources != nil {
		if item, ok := b.resources.inboxItem(); ok {
			items = append([]InboxItem{item}, items...)
		}
	}
	if me, ok := b.o.Store.SessionID(sessionHash(r)); ok {
		items = slices.DeleteFunc(items, func(it InboxItem) bool { return it.session == me })
	}
	writeJSON(w, http.StatusOK, map[string]any{"inbox": items, "unreachable": unreachable})
}

// collect 汇总三处的事，按先后排好；连不上的来源记在 unreachable 里。推送通知也用它。
func (b *inbox) collect(parent context.Context) ([]InboxItem, []string) {
	items := b.agentItems()
	unreachable := []string{}

	b.mu.Lock()
	// 页面关掉或刷新会取消请求；取到的结果是大家共用的，不跟着取消，否则“被取消”会当成“连不上”缓存起来
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), inboxFetchMax)
	var wg sync.WaitGroup
	hc := b.o.Store.Watched()
	hostKey := ""
	if hc.URL != "" && hc.ChatToken != "" {
		hostKey = hc.URL + "\x00" + hc.ChatToken
	}
	if hostKey != "" && !b.host.fresh(hostKey, inboxHostTTL) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := hostItems(ctx, hc)
			b.host = inboxCache{key: hostKey, at: time.Now(), items: items, err: err != nil}
		}()
	}
	lc := b.o.Store.Lumibox()
	lumiKey := ""
	if lc.URL != "" {
		lumiKey = lc.URL + "\x00" + lc.Token + "\x00" + lc.Connection + "\x00" + strings.Join(lc.Hidden, "\x00")
	}
	if lumiKey != "" && !b.lumi.fresh(lumiKey, inboxLumiTTL) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := b.lumiItems(ctx, lc)
			b.lumi = inboxCache{key: lumiKey, at: time.Now(), items: items, err: err != nil}
		}()
	}
	wg.Wait()
	cancel()
	if hostKey != "" {
		items = append(items, b.host.items...)
		if b.host.err {
			unreachable = append(unreachable, "hostower")
		}
	}
	if lumiKey != "" {
		for _, it := range b.lumi.items {
			// 完成的下载：看过下载任务页就不再提。缓存里留着全部，这里再挑
			if it.Kind != "download_done" || b.lb.news != nil && it.At > b.lb.news.DownloadsSeen() {
				items = append(items, it)
			}
		}
		if b.lumi.err {
			unreachable = append(unreachable, "lumibox")
		}
	}
	b.mu.Unlock()
	if lumiKey != "" {
		items = append(items, b.lb.updateItems()...)
	}
	st := b.o.Store.Get()
	if b.follows != nil {
		items = append(items, b.follows.items(st)...)
	}
	items = append(items, loginItems(st.Auth)...)
	if b.al != nil && st.Hosts { // 刚收起来时，下一次看之前还记着旧的
		items = append(items, b.al.items()...)
	}
	if b.bk != nil {
		if c, late := b.bk.late(time.Now()); late && !hiddenPath(st.Lumibox, c.Dir) {
			items = append(items, InboxItem{ID: "backup:" + strconv.FormatInt(c.Last, 10), Kind: "backup", Title: c.Dir, Detail: clipInbox(c.Error), At: c.Last, Link: "/settings/backup"})
		}
	}
	if b.lb.news != nil { // 点过“知道了”的
		items = slices.DeleteFunc(items, func(it InboxItem) bool { return b.lb.news.Dismissed(it.ID) })
	}

	// 先是要你拿主意的（审批、Agent 等确认），再是失败的下载，最后是只告诉你一声的；同一类里新的在前。
	rank := map[string]int{"approval": 0, "agent": 1, "host": 2, "backup": 3, "download": 4, "login": 5, "update": 6, "download_done": 7}
	sort.SliceStable(items, func(i, j int) bool {
		if rank[items[i].Kind] != rank[items[j].Kind] {
			return rank[items[i].Kind] < rank[items[j].Kind]
		}
		return items[i].At > items[j].At
	})
	return items, unreachable
}

// agentItems：正在等你确认、等你回答问题的会话，链接到那个会话。
func (b *inbox) agentItems() []InboxItem {
	b.ch.mu.Lock()
	runs := make([]*run, 0, len(b.ch.runs))
	for _, ru := range b.ch.runs {
		runs = append(runs, ru)
	}
	b.ch.mu.Unlock()
	out := []InboxItem{}
	for _, ru := range runs {
		v, _ := ru.snapshot()
		if v.State != "running" || (v.Approval == nil && v.Question == nil) {
			continue
		}
		title := ""
		if c, ok := b.o.Chats.Get(v.Chat); ok {
			title = c.Title
		}
		detail := ""
		if v.Approval == nil {
			detail = v.Question.Text
		} else if detail = v.Approval.Description; detail == "" {
			detail = v.Approval.Command
		}
		out = append(out, InboxItem{ID: "agent:" + v.ID, Kind: "agent", Title: clipInbox(title), Detail: clipInbox(detail),
			Link: "/agent?c=" + url.QueryEscape(v.Chat)})
		if len(out) >= inboxPerKind {
			break
		}
	}
	return out
}

// hostItems：Hostower 会话里还在等批准的请求。列表只说哪个会话里有，是哪个请求、什么等级要打开那个会话才知道。
func hostItems(ctx context.Context, conf store.Hostower) ([]InboxItem, error) {
	c := hostower.New(conf.URL, "", conf.ChatToken)
	list, _, err := c.Chats(ctx)
	if err != nil {
		return nil, err
	}
	items := []InboxItem{}
	for _, x := range list {
		if !x.Waiting || !okLinkID(x.ID) || len(items) >= inboxPerKind {
			continue
		}
		chat, err := c.Chat(ctx, x.ID)
		if err != nil {
			return nil, err
		}
		who := []string{} // 智能体写名字，别的写在哪台主机上；主机的别名只有列表里带着
		for _, p := range x.Peers {
			if name := cmp.Or(p.Name, p.Alias, p.Host); !slices.Contains(who, name) {
				who = append(who, name)
			}
		}
		for _, q := range chat.Waits {
			link := approveURL(conf.URL, q.ID)
			items = append(items, InboxItem{ID: "approval:" + q.ID, Kind: "approval", Title: clipInbox(chat.Title),
				Detail: clipInbox(strings.Join(who, "、")), Level: clipInbox(q.Level), At: chat.At.Unix(), Link: link, External: link != ""})
		}
	}
	return items, nil
}

// lumiItems：最近一天失败和完成的离线下载，链接到“下载任务”页。
func (b *inbox) lumiItems(ctx context.Context, conf store.Lumibox) ([]InboxItem, error) {
	ts, err := lumibox.New(conf.URL, conf.Token).Tasks(ctx)
	if err != nil {
		return nil, err
	}
	var plans map[string]store.Plan
	if b.lb.news != nil {
		plans = b.lb.plansFor(conf.URL)
	}
	since := time.Now().Add(-inboxFailWin).Unix()
	items := []InboxItem{}
	count := map[string]int{}
	for _, t := range ts {
		kind := map[string]string{"failed": "download", "succeeded": "download_done"}[t.State]
		if t.Kind != "offline" || kind == "" || t.FinishedAt < since || count[kind] == inboxPerKind {
			continue
		}
		if p, ok := planOf(t, plans); ok && !b.lb.visibleMedia(context.Background(), conf, p.Path()) {
			continue
		}
		count[kind]++
		items = append(items, InboxItem{ID: kind + ":" + strconv.FormatInt(t.ID, 10), Kind: kind,
			Title: clipInbox(b.lb.taskTitle(conf.Connection, t)), Detail: clipInbox(t.Error), At: t.FinishedAt, Link: "/downloads"})
	}
	return items, nil
}

// read 把只告诉一声的那几条标成看过了。what 是 downloads 时只标下载（打开下载任务页时），logins 只标登录，all 是全部；
// one 是对要处理的某一条（主机告警、失败的下载、备份没成功）说“知道了”，不再提它。
func (b *inbox) read(w http.ResponseWriter, r *http.Request) {
	var in struct {
		What string `json:"what"`
		ID   string `json:"id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var err error
	switch kind, _, _ := strings.Cut(in.ID, ":"); in.What {
	case "downloads", "all":
		if b.lb.news != nil {
			err = b.lb.news.Read(in.What == "downloads")
		}
	case "logins":
	case "one":
		// 待批准的和 Agent 的问题不能当没看见
		if (kind == "host" || kind == "download" || kind == "backup") && len(in.ID) < 300 && b.lb.news != nil {
			err = b.lb.news.Dismiss(in.ID, time.Now())
			break
		}
		fallthrough
	default:
		writeErr(w, http.StatusBadRequest, "bad_request", "没有这一项。")
		return
	}
	if err == nil && (in.What == "all" || in.What == "logins") && len(loginItems(b.o.Store.Get().Auth)) > 0 {
		err = b.o.Store.Update(func(s *store.State) { s.Auth.LogSeen = time.Now().Unix() })
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func clipInbox(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > inboxDetail {
		return string(r[:inboxDetail]) + "…"
	}
	return s
}
