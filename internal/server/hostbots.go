package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

// 经 Hostower 的会话入口：新建和修改智能体、在会话里找内容、资料库；还有告诉 Hermes 它有哪些队友。
//   - 新建和修改的命令由 Hostower 拼、照常判级。要不要批准看那边给这个会话令牌设的档位；这里不能批准，只给去批准的链接。
//   - 能改的是名字、头像、介绍、设定、默认模型和备用模型，每个智能体各改各的，只把改过的几项交过去；旧一点的 Hostower 不能从这里改，给链接。
//   - 删智能体、指定主 Agent 只能在 Hostower 的网页上做，这里给链接。

const (
	maxBotName    = 80
	maxBotDuty    = 500
	maxBotPersona = 8000
	maxModelName  = 200
	maxFallback   = 50 // 最多几个备用模型由 Hostower 定；用命令设过很多个的也要能改，这里只挡住离谱的
	maxTeam       = 12
)

// botJobView 是给页面的进度：等批准的带上去批准的地址，都用保存的地址拼。
type botJobView struct {
	*hostower.BotJob
	Wait *linkWait `json:"wait,omitempty"`
	// TierURL 是 Hostower 里设档位的地方：给会话令牌设成“自动”，以后新建和修改就不用每次批准。
	TierURL string       `json:"tier_url,omitempty"`
	Edit    *botEditView `json:"edit,omitempty"`
}

type botEditView struct {
	*hostower.BotEdit
	Job *editJobView `json:"job,omitempty"`
}

type editJobView struct {
	State   string    `json:"state"`
	Error   string    `json:"error,omitempty"`
	Wait    *linkWait `json:"wait,omitempty"`
	TierURL string    `json:"tier_url,omitempty"`
}

func botJobOf(base string, b *hostower.BotJob) botJobView {
	wait := func(w *hostower.LinkWait) (*linkWait, string) {
		if w == nil {
			return nil, ""
		}
		return &linkWait{*w, approveURL(base, w.ID)}, base + "/settings?tab=security"
	}
	v := botJobView{BotJob: b}
	v.Wait, v.TierURL = wait(b.Wait)
	if b.Edit != nil {
		v.Edit = &botEditView{BotEdit: b.Edit}
		if j := b.Edit.Job; j != nil {
			v.Edit.Job = &editJobView{State: j.State, Error: j.Error}
			v.Edit.Job.Wait, v.Edit.Job.TierURL = wait(j.Wait)
		}
	}
	return v
}

// botLinkFail：新建时的 409 和 429 说的不是会话，另外说清楚。
func botLinkFail(w http.ResponseWriter, err error) {
	var he *hostower.Error
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusConflict:
			writeErr(w, http.StatusConflict, "hostower_refused", "Hostower："+he.Message)
			return
		case http.StatusTooManyRequests:
			writeErr(w, http.StatusTooManyRequests, "bot_too_many", "这一小时新建得太多了，过一会儿再来。")
			return
		}
	}
	linkFail(w, err)
}

func (h *ho) linkBotCreate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		hostower.NewBot
		URL string `json:"url"`
		// 只有省略 instance 才能走原有的聊天入口，空串或 null 不能退回默认容器。
		Instance json.RawMessage `json:"instance"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Name, in.Duty, in.Persona = strings.TrimSpace(in.Name), strings.TrimSpace(in.Duty), strings.TrimSpace(in.Persona)
	b := store.Bot{Profile: in.Retry, Name: in.Name, Face: in.Face}
	if in.Retry == "" {
		b.Profile = "new"
	}
	if !b.Ok() || !okPeer(hostower.Peer{Host: in.Host, Kind: "hermes"}) || utf8.RuneCountInString(in.Name) > maxBotName ||
		utf8.RuneCountInString(in.Duty) > maxBotDuty || utf8.RuneCountInString(in.Persona) > maxBotPersona {
		writeErr(w, http.StatusBadRequest, "bad_bot", "名字不能空着，几样内容也不能太长。")
		return
	}
	if max(len(in.Provider), len(in.Model), len(in.Effort)) > maxModelName {
		writeErr(w, http.StatusBadRequest, "bad_model", "选的模型或思考强度不对。")
		return
	}
	conf, ok := h.linkConfig(w)
	if !ok {
		return
	}
	// 指定实例的页面必须仍连接着同一面板。旧面板没有实例清单，不能退回按主机选第一个容器。
	explicit := in.Instance != nil || in.URL != ""
	if explicit {
		if json.Unmarshal(in.Instance, &in.NewBot.Instance) != nil ||
			!verifyResourceTarget(r.Context(), h.o.Store, conf, store.ResourceTarget{URL: in.URL, Host: in.Host, Instance: in.NewBot.Instance}) {
			targetInvalid(w)
			return
		}
	}
	// 页面断开了也要等到结果：这时候多半已经提交了。
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 40*time.Second)
	defer cancel()
	c := hostower.New(conf.URL, "", conf.ChatToken)
	b2, err := c.CreateBot(ctx, in.NewBot)
	if explicit && conf != h.o.Store.Watched() {
		targetInvalid(w)
		return
	}
	if err != nil {
		botLinkFail(w, err)
		return
	}
	if explicit && (b2.Host != in.Host || b2.Kind != "hermes" || b2.Instance != in.NewBot.Instance || !store.OkProfile(b2.Profile) || in.Retry != "" && in.Retry != b2.Profile) {
		targetInvalid(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bot": botJobOf(conf.URL, b2)})
}

// botEditFail：修改时的 400、403、409、429 各说清是什么事、接下来怎么办。
func botEditFail(w http.ResponseWriter, err error) {
	var he *hostower.Error
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusBadRequest:
			writeErr(w, he.Status, "bot_edit_refused", "Hostower 没有收下这次修改："+he.Message)
			return
		case http.StatusForbidden:
			writeErr(w, he.Status, "bot_edit_web", "这台主机上的修改要更高一级的批准，只能到 Hostower 的网页上改。")
			return
		case http.StatusConflict:
			writeErr(w, he.Status, "bot_edit_busy", "上一次的修改还没做完，等它做完再改。")
			return
		case http.StatusTooManyRequests:
			writeErr(w, he.Status, "bot_edit_too_many", "这一小时改得太多了，过一会儿再来。改好的还在，不用重新填。")
			return
		}
	}
	linkFail(w, err)
}

// botPeer 取地址里说的那个智能体；不认识时已经写好回应。
func botPeer(w http.ResponseWriter, r *http.Request) (hostower.Peer, bool) {
	p := hostower.Peer{Host: r.PathValue("host"), Kind: "hermes", Profile: r.PathValue("profile")}
	if !okPeer(p) || p.Profile == "" {
		writeErr(w, http.StatusBadRequest, "bad_agent", "不认识这个 Agent。")
		return p, false
	}
	return p, true
}

// linkBotEdit 修改一个智能体。没带的几项不动；什么都没带的不去问 Hostower。
func (h *ho) linkBotEdit(w http.ResponseWriter, r *http.Request) {
	p, ok := botPeer(w, r)
	if !ok {
		return
	}
	var in hostower.BotChange
	if !readJSON(w, r, &in) {
		return
	}
	b := store.Bot{Profile: p.Profile, Name: "-"}
	long := false
	for _, x := range []struct {
		s   *string
		max int
	}{{in.Name, maxBotName}, {in.Duty, maxBotDuty}, {in.Persona, maxBotPersona}} {
		if x.s != nil {
			*x.s = strings.TrimSpace(*x.s)
			long = long || utf8.RuneCountInString(*x.s) > x.max
		}
	}
	if in.Name != nil {
		b.Name = *in.Name
	}
	if in.Face != nil {
		b.Face = *in.Face
	}
	if long || !b.Ok() || (in.Face != nil && b.Face == "") || in == (hostower.BotChange{}) {
		writeErr(w, http.StatusBadRequest, "bad_bot", "名字不能空着，几样内容也不能太长。")
		return
	}
	if t := in.Tune; t != nil && max(len(t.Provider), len(t.Model), len(t.Effort)) > maxModelName {
		writeErr(w, http.StatusBadRequest, "bad_model", "选的模型或思考强度不对。")
		return
	}
	if f := in.Fallback; f != nil && !okFallback(f) {
		writeErr(w, http.StatusBadRequest, "bad_fallback", "备用模型选得不对：自己选时至少选一个，同一个不能选两次。")
		return
	}
	c, base := h.link(w)
	if c == nil {
		return
	}
	// 页面断开了也要等到结果：这时候多半已经提交了。
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 40*time.Second)
	defer cancel()
	got, err := c.EditBot(ctx, p.Host, p.Profile, in)
	if err != nil {
		botEditFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bot": botJobOf(base, got)})
}

// okFallback 只管写法对不对；选的模型能不能用、是不是默认模型由 Hostower 判断，它才读得到清单。
func okFallback(f *hostower.BotFallback) bool {
	if f.Mode == "follow" || f.Mode == "off" {
		f.List = []hostower.ModelRef{}
		return true
	}
	for i, m := range f.List {
		if m.Provider == "" || m.Model == "" || max(len(m.Provider), len(m.Model)) > maxModelName || slices.Contains(f.List[:i], m) {
			return false
		}
	}
	return f.Mode == "own" && len(f.List) > 0 && len(f.List) <= maxFallback
}

func (h *ho) linkBot(w http.ResponseWriter, r *http.Request) {
	p, ok := botPeer(w, r)
	if !ok {
		return
	}
	conf, ok := h.linkConfig(w)
	if !ok {
		return
	}
	// 资源配对跨页面等批准。等候期间连接可能已更换，不能把原主机名和智能体编号交给另一个面板。
	q, err := url.ParseQuery(r.URL.RawQuery)
	bound := q.Has("url")
	if err != nil || bound && (len(q["url"]) != 1 || q.Get("url") != conf.URL) {
		targetInvalid(w)
		return
	}
	c := hostower.New(conf.URL, "", conf.ChatToken)
	b, err := c.BotJob(r.Context(), p.Host, p.Profile)
	if bound && conf != h.o.Store.Watched() {
		targetInvalid(w)
		return
	}
	if err != nil {
		botLinkFail(w, err)
		return
	}
	if bound && (b.Host != p.Host || b.Kind != p.Kind || b.Profile != p.Profile) {
		targetInvalid(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bot": botJobOf(conf.URL, b)})
}

func (h *ho) linkFind(w http.ResponseWriter, r *http.Request) {
	word := strings.TrimSpace(r.URL.Query().Get("q"))
	if word == "" || utf8.RuneCountInString(word) > 100 {
		writeJSON(w, http.StatusOK, map[string]any{"chats": []any{}})
		return
	}
	c, _ := h.link(w)
	if c == nil {
		return
	}
	list, err := c.FindChats(r.Context(), word)
	if err != nil {
		linkFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"chats": list})
}

// linkLibrary 的 key 是“主机/种类[/编号]”，和 Hostower 的写法一样；几个就是群聊的。
func (h *ho) linkLibrary(w http.ResponseWriter, r *http.Request) {
	var peers []hostower.Peer
	for _, k := range r.URL.Query()["key"] {
		x := strings.Split(k, "/")
		if len(x) == 2 {
			x = append(x, "")
		}
		if len(x) != 3 || !okPeer(hostower.Peer{Host: x[0], Kind: x[1], Profile: x[2]}) || len(peers) == maxLinkAgents {
			peers = nil
			break
		}
		peers = append(peers, hostower.Peer{Host: x[0], Kind: x[1], Profile: x[2]})
	}
	if len(peers) == 0 {
		writeErr(w, http.StatusBadRequest, "bad_agent", "不认识这个 Agent。")
		return
	}
	c, _ := h.link(w)
	if c == nil {
		return
	}
	list, err := c.Library(r.Context(), peers)
	if err != nil {
		linkFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": list})
}

// ---------- 队友 ----------

// team 是上次从 Hostower 读到的智能体名单，和主 Agent 是谁。发消息时不去问 Hostower，只用这一份：打开会话页时都会读一次。
type team struct {
	mu   sync.Mutex
	base string
	list []hostower.ChatAgent
	lead hostower.ChatAgent // 没指定时是空的
}

func (t *team) set(base string, list []hostower.ChatAgent) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.base, t.lead = base, hostower.ChatAgent{}
	if i := slices.IndexFunc(list, func(a hostower.ChatAgent) bool { return a.Lead }); i >= 0 {
		t.lead = list[i]
	}
	t.list = slices.DeleteFunc(slices.Clone(list), func(a hostower.ChatAgent) bool { return a.Kind != "hermes" || a.Profile == "" })
}

// guide 是开始一轮之前另外要告诉直接连着的 Hermes（me 为空）或它里面的智能体 me 的：有哪些队友；它是主 Agent 时，怎么把事情交给别处的助手。
func (h *ho) guide(me *store.Bot, chat string) string { return h.teamNote(me, chat) + h.leadNote(me) }

// leadNote 只有 Hostower 指定的主 Agent 才有。写法和 Hostower 里的一样，改的时候两边一起改。
func (h *ho) leadNote(me *store.Bot) string {
	conf := h.o.Store.Watched()
	host := h.o.Store.AgentHosts()["hermes"]
	if conf.URL == "" || conf.ChatToken == "" || host == "" {
		return ""
	}
	h.team.mu.Lock()
	defer h.team.mu.Unlock()
	if l := h.team.lead; h.team.base != conf.URL || l.Host != host || l.Kind != "hermes" || l.Profile != me.ID() {
		return ""
	}
	return "\n\n你是 Hostower 的主 Agent。能自己做的就自己做；要用到别的主机、或者不在上面队友里的助手时，" +
		"用 hostower 这个 MCP 服务的工具（list_agents、host_overview、dispatch_task、get_task）交给合适的助手，等它们做完再汇总成一份回答。" +
		"工具列表里没直接看到它们时，先用 tool_search 找 hostower；确实没有就直说，不要假装派过。"
}

// teamNote 告诉直接连着的 Hermes（me 为空），或者它里面的智能体 me：同一个 Hermes 里有哪些队友、怎么找。没有队友时是空的。
// 找队友用的是 Hermes 自己的命令行，话只在它的容器里走；队友收到的话里没有这份名单，所以不会互相问个没完。
// 主 Agent 不在名单里：别人能回头找它，就等于也有了派任务的工具，还会绕圈。
// 每个会话里每一对队友各用一条会话：前面问过什么记得住，不同会话不混。写法和 Hostower 里的一样，改的时候两边一起改。
func (h *ho) teamNote(me *store.Bot, chat string) string {
	conf := h.o.Store.Watched()
	host := h.o.Store.AgentHosts()["hermes"]
	if conf.URL == "" || conf.ChatToken == "" || host == "" {
		return ""
	}
	h.team.mu.Lock()
	defer h.team.mu.Unlock()
	if h.team.base != conf.URL {
		return ""
	}
	list, n := "", 0
	for _, a := range h.team.list {
		if a.Host != host || a.Profile == me.ID() || a.Lead || !store.OkProfile(a.Profile) || n == maxTeam {
			continue
		}
		n++
		list += "- 「" + clip(strings.Join(strings.Fields(a.Name), " "), 40) + "」（编号 " + a.Profile + "）"
		if d := strings.Join(strings.Fields(a.Duty), " "); d != "" {
			list += "：" + clip(d, 80)
		}
		list += "\n"
	}
	if list == "" {
		return ""
	}
	who, from := "hermes", ""
	if me != nil {
		who, from = me.Profile, "「"+me.Name+"」"
	}
	return "\n\n你有这些队友，各有自己的专长和记忆：\n" + list +
		"需要谁的专长，或者用户让你去问谁、交给谁时，自己在终端里运行下面这一段（换掉编号和内容，超时设成 600 秒），等它答完再接着做：\n" +
		"hermes -p 编号 chat --in ~ -c aleph-" + chat + "-" + who + " --create-if-missing -Q --query-file - <<'EOF'\n" +
		"来自队友" + from + "：要它做什么，带上它需要知道的背景\nEOF\n" +
		"它看不到这段对话。自己能答好的就不要问；用了谁的结果，在回答里说一声。"
}
