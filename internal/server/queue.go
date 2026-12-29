package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

// 连着发消息：它还在回答时发来的先排队，答完按顺序接着发；Hermes 还可以“现在就说”，直接告诉正在干活的它。
//
// 队伍存在会话里（store.Chat.Queue），由后端接着发，关掉页面、锁屏都不影响。
// “这一轮记进会话”和“下一条开始”在 c.mu 里一次做完、只存一次盘：谁来读会话，看到的要么是还在答，
// 要么是答完了而且下一条已经在答，不会看到中间的样子。
//
// 会话没在回答、队里却有东西，就是停住了（原因见 hold 开头的几个）：等你点“接着发”，或者再发一条新的。

const (
	holdFailed  = "failed"  // 上一条没做成
	holdRestart = "restart" // Aleph 重启过，不知道你还要不要发
	holdOff     = "off"     // 这个 Agent 现在没连着
	holdBusy    = "busy"    // 同时在回答的太多了，有空位就自己接着发
)

const (
	steerTimeout  = 10 * time.Second
	recallTimeout = 4 * time.Second
	settleTimeout = 15 * time.Second // 读会话时最多等收尾多久；比上面两个加起来长，收尾可能在等它们
)

// msgIDRe 是页面给消息起的编号。
var msgIDRe = regexp.MustCompile(`^m_[0-9a-zA-Z]{8,40}$`)

// chatView 是页面看到的一个会话。
type chatView struct {
	Chat store.Chat `json:"chat"`
	Run  string     `json:"run"`            // 正在回答的是哪一轮，没有就是空的
	Held string     `json:"held,omitempty"` // 队伍停着的原因
	Rev  int64      `json:"rev"`            // 越大越新：同时问了几次、回来的先后又乱了时，页面只认最新的
}

func (c *chat) view(ctx context.Context, id string) (chatView, bool) {
	c.mu.Lock()
	ru := c.runs[c.busy[id]]
	c.mu.Unlock()
	if ru != nil && ru.settled != nil && ru.done() {
		// 刚答完、正在收尾：等它收完再读，一次就能看到这条回答和接着开始的下一条
		select {
		case <-ru.settled:
		case <-ctx.Done():
		case <-time.After(settleTimeout):
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.look(id)
}

// look 取一个会话现在的样子。调用方拿着 c.mu。
func (c *chat) look(id string) (chatView, bool) {
	ch, ok := c.o.Chats.Get(id)
	if !ok {
		return chatView{}, false
	}
	if ch.Messages == nil {
		ch.Messages = []store.Message{}
	}
	c.dressUp(&ch)
	ch.ClearContactRefs()
	ch.ProductionTarget, ch.ProductionRequest, ch.ProductionGroup, ch.ProductionStep = "", "", "", nil
	// 没记下原地址的话题让用户明确确认当前 Hermes。只在页面副本上补，不能覆盖实际绑定。
	if ch.HermesTarget == "" && ch.Agent == "hermes" && c.o.Store != nil {
		if target := hermesChatTarget(c.o.Store.Hermes(), ch); target != "" {
			ch.HermesTarget = unverifiedTarget + target
		}
	}
	v := chatView{Chat: ch, Run: c.busy[id], Rev: c.o.Chats.Rev()} // 在哪一轮、为什么停着，变的时候都会跟着存一次
	if ru := c.runs[v.Run]; ru != nil && ru.done() {
		// 回答已经存进会话、这一轮还没收完尾：两样都给的话，页面上同一条回答会出现两遍，还一直写着“正在回答”。
		if n := len(ch.Messages); n > 0 && ch.Messages[n-1].Role == "assistant" {
			v.Run = ""
		}
	}
	if v.Run == "" && len(ch.Waiting()) > 0 {
		if v.Held = c.held[id]; v.Held == "" {
			v.Held = holdRestart
		}
	}
	return v, true
}

func (c *chat) writeView(w http.ResponseWriter, r *http.Request, id string) {
	v, ok := c.view(r.Context(), id)
	if !ok {
		writeErr(w, http.StatusNotFound, "chat_not_found", "没有这个会话。")
		return
	}
	writeBig(w, r, v)
}

// active 是正在回答的有几轮。调用方拿着 c.mu。
func (c *chat) active() int {
	n := 0
	for _, x := range c.runs {
		if !x.done() {
			n++
		}
	}
	return n
}

// offline 说明这个 Agent 为什么用不了；连着时两个都是空的。
func (c *chat) offline(agent string) (code, text string) {
	_, hermesOK := c.client()
	_, clawOK := c.claw()
	_, codexOK := c.codexCl()
	switch {
	case agent == "openclaw" && !clawOK:
		return "openclaw_not_connected", "还没有连接 OpenClaw。"
	case agent == "codex" && !codexOK:
		return "codex_not_connected", "还没有连接 Codex 节点。"
	case agent == "hermes" && !hermesOK:
		return "hermes_not_connected", "还没有连接 Hermes。"
	}
	return "", ""
}

// enqueue 把一条消息排到队尾，first 是排到最前面。它没在回答（队伍停着）时，从最前面的开始接着发。
// 调用方拿着 c.mu；返回的那一步放到锁外面做（见 advance）。
func (c *chat) enqueue(id string, q store.Queued, first bool) (func(), error) {
	if _, err := c.o.Chats.Edit(id, func(ch *store.Chat) error {
		at := len(ch.Queue)
		if first {
			at = 0
		}
		ch.Queue = slices.Insert(ch.Queue, at, q)
		return nil
	}); err != nil {
		return nil, err
	}
	if c.busy[id] != "" {
		return func() {}, nil
	}
	return c.advance(id, nil), nil
}

// advance 让会话往下走一步：先用 end 记下刚结束的这一轮（没有就不记），再把排在最前面的那条记进会话、登记成新的一轮。
// end 返回队伍要停住的原因，空的就是接着发。调用方拿着 c.mu，这个会话现在没有别的在回答。
// 返回真正交给 Agent 的那一步，放到锁外面做；没有下一条时它什么也不做。
func (c *chat) advance(id string, end func(*store.Chat) string) func() {
	var next *store.Queued
	why := ""
	ch, err := c.o.Chats.Edit(id, func(ch *store.Chat) error {
		if end != nil {
			why = end(ch)
		}
		wait := ch.Waiting()
		if len(wait) == 0 {
			why = ""
			return nil
		}
		if why == "" {
			if code, _ := c.offline(ch.Agent); code != "" || c.changedHermes(*ch) {
				why = holdOff
			} else if c.active() >= maxRuns {
				why = holdBusy
			}
		}
		if why != "" {
			return nil
		}
		next = &wait[0]
		ch.Queue = slices.DeleteFunc(ch.Queue, func(q store.Queued) bool { return q.ID == next.ID })
		now := time.Now().Unix()
		ch.Messages = append(ch.Messages, next.Said(now))
		ch.Model, ch.Updated = next.Model, now
		return nil
	})
	delete(c.busy, id)
	delete(c.held, id)
	if err != nil {
		if !errors.Is(err, store.ErrNoChat) {
			// 这时多半没有请求可以回错误，只能记下来；日志里只写会话编号，不写内容。
			log.Printf("记不下会话 %s：%v", id, err)
			c.held[id] = holdFailed
		}
		return func() {}
	}
	if next == nil {
		if why != "" {
			c.held[id] = why
		}
		return func() {}
	}
	ru := c.enter(ch)
	return func() {
		var ids []string
		for _, f := range next.Files {
			ids = append(ids, f.ID)
		}
		turn, _, bad := c.turnOf(next.Text, ids)
		if bad != nil { // 排队的时候还在，现在没了
			ru.fail(bad.text)
			if ru.cancel != nil {
				ru.cancel()
			}
			c.wrapUp(ru)
			return
		}
		guide, err := c.chatSkill(next.Skill, next.Draft)
		if err != nil {
			ru.fail(err.Error())
			if ru.cancel != nil {
				ru.cancel()
			}
			c.wrapUp(ru)
			return
		}
		if guide != "" {
			turn.Text += "\n\n" + guide
		}
		c.launch(ru, ch, turn, false)
	}
}

// wake 让等空位的几个会话接着发。调用方拿着 c.mu。
func (c *chat) wake() func() {
	var start []func()
	for _, ch := range c.o.Chats.List() {
		if !c.deleting[ch.ID] && c.held[ch.ID] == holdBusy && c.busy[ch.ID] == "" && c.active() < maxRuns {
			start = append(start, c.advance(ch.ID, nil))
		}
	}
	return func() {
		for _, fn := range start {
			go fn()
		}
	}
}

// told 按这一轮结束时的样子，把队伍分成两份：said 是真的告诉过它的，rest 是还要发的，没来得及告诉它的排在最前面。
// pending 是 Hermes 还回来的、没来得及告诉它的话，好几句用换行连在一起；没有就是都告诉了。
func told(queue []store.Queued, pending string) (said, rest []store.Queued) {
	pending = strings.TrimSpace(pending)
	back := split(queue, pending)
	if back == nil && pending != "" {
		// 对不上哪几条（别处也在和它说话），就整个当成一条接着发，已经在里面的不再单独留
		q := store.Queued{ID: randomID("m_"), Text: pending, At: time.Now().Unix()}
		queue = slices.DeleteFunc(slices.Clone(queue), func(x store.Queued) bool {
			in := x.Text != "" && strings.Contains("\n"+pending+"\n", "\n"+x.Text+"\n")
			if in {
				q.Model = x.Model
			}
			return in
		})
		back = []store.Queued{q}
	}
	for _, q := range queue {
		switch {
		case slices.ContainsFunc(back, func(x store.Queued) bool { return x.ID == q.ID }):
		case q.Told:
			said = append(said, q)
		default:
			rest = append(rest, q)
		}
	}
	for i := range back {
		back[i].Told = false
	}
	return said, append(back, rest...)
}

// split 找出 pending 是队里的哪几条连起来的，按它连的先后；对不上是空的。
// 没标着“告诉过”的也可能在里面：问的时候 Hermes 收下了，只是回应没送到。
func split(queue []store.Queued, pending string) []store.Queued {
	var tried []string                       // 一样的话排着好几条时，试一条就够了
	for _, ok := range []bool{true, false} { // 先认告诉过的那条
		for i, q := range queue {
			after, is := strings.CutPrefix(pending, q.Text)
			if q.Told != ok || q.Text == "" || !is || slices.Contains(tried, q.Text) {
				continue
			}
			tried = append(tried, q.Text)
			if after == "" {
				return []store.Queued{q}
			}
			if after[0] != '\n' {
				continue
			}
			if more := split(slices.Delete(slices.Clone(queue), i, i+1), after[1:]); more != nil {
				return append([]store.Queued{q}, more...)
			}
		}
	}
	return nil
}

// foldTold 在启动时用：重启以前告诉过它的几条已经说出去了，记进会话，不再留在队里。
func (c *chat) foldTold() {
	for _, x := range c.o.Chats.List() {
		if !slices.ContainsFunc(x.Queue, func(q store.Queued) bool { return q.Told }) {
			continue
		}
		if _, err := c.o.Chats.Edit(x.ID, func(ch *store.Chat) error {
			said, rest := told(ch.Queue, "")
			for _, q := range said {
				ch.Messages = append(ch.Messages, q.Said(q.At))
			}
			ch.Queue = rest
			return nil
		}); err != nil {
			log.Printf("记不下会话 %s：%v", x.ID, err)
		}
	}
}

// queued 找到地址里说的那一条，找不到时写好错误。调用方拿着 c.mu。
func (c *chat) queued(w http.ResponseWriter, r *http.Request) (store.Chat, store.Queued, bool) {
	ch, ok := c.o.Chats.Get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "chat_not_found", "没有这个会话。")
		return ch, store.Queued{}, false
	}
	i := slices.IndexFunc(ch.Queue, func(q store.Queued) bool { return q.ID == r.PathValue("q") })
	if i < 0 {
		writeErr(w, http.StatusNotFound, "queue_gone", "这一条已经发出去了。")
		return ch, store.Queued{}, false
	}
	return ch, ch.Queue[i], true
}

// lately 记着最近撤回的几条。撤回的字只在这一次回应里还给页面，回应没送到、页面又来撤回一次时要照样还给它，不然写的就没了。
type lately[T any] struct {
	keys  []string
	items []T
}

const maxLately = 50

func (l *lately[T]) add(key string, x T) {
	l.keys, l.items = append(l.keys, key), append(l.items, x)
	if n := len(l.keys) - maxLately; n > 0 {
		l.keys, l.items = slices.Delete(l.keys, 0, n), slices.Delete(l.items, 0, n)
	}
}

func (l *lately[T]) get(key string) (T, bool) {
	if i := slices.Index(l.keys, key); i >= 0 {
		return l.items[i], true
	}
	var none T
	return none, false
}

// withdraw 撤回一条还没发的，把它原样还给页面，好放回输入框。
func (c *chat) withdraw(w http.ResponseWriter, r *http.Request) {
	reply := func(v chatView, q store.Queued) {
		writeBig(w, r, struct {
			chatView
			Item store.Queued `json:"item"`
		}{v, q})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.blockDeleting(w, r.PathValue("id")) {
		return
	}
	key := r.PathValue("id") + "/" + r.PathValue("q")
	if q, ok := c.back.get(key); ok {
		if v, ok := c.look(r.PathValue("id")); ok {
			reply(v, q)
			return
		}
	}
	ch, q, ok := c.queued(w, r)
	if !ok {
		return
	}
	if q.Told || c.telling[q.ID] {
		writeErr(w, http.StatusConflict, "queue_told", "已经告诉它了，收不回来。")
		return
	}
	if _, err := c.o.Chats.Edit(ch.ID, func(ch *store.Chat) error {
		ch.Queue = slices.DeleteFunc(ch.Queue, func(x store.Queued) bool { return x.ID == q.ID })
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	c.back.add(key, q)
	v, _ := c.look(ch.ID)
	reply(v, q)
}

// resume 让停住的队伍接着发。
func (c *chat) resume(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	c.mu.Lock()
	if c.blockDeleting(w, id) {
		c.mu.Unlock()
		return
	}
	ch, ok := c.o.Chats.Get(id)
	if !ok {
		c.mu.Unlock()
		writeErr(w, http.StatusNotFound, "chat_not_found", "没有这个会话。")
		return
	}
	if code, text := c.offline(ch.Agent); code != "" {
		c.mu.Unlock()
		writeErr(w, http.StatusConflict, code, text)
		return
	}
	if c.changedHermes(ch) {
		c.mu.Unlock()
		chatTargetChanged(w)
		return
	}
	start := func() {}
	if c.busy[id] == "" && len(ch.Waiting()) > 0 {
		start = c.advance(id, nil)
	}
	v, _ := c.look(id)
	c.mu.Unlock()
	go start()
	writeBig(w, r, v)
}

// tell 是“现在就说”：不等这一轮答完，直接告诉正在干活的 Hermes。它不收的留在队里，答完照常发。
func (c *chat) tell(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	ch, q, ok := c.queued(w, r)
	ru := c.runs[c.busy[ch.ID]]
	switch {
	case !ok:
	case q.Told:
		c.mu.Unlock()
		c.writeView(w, r, ch.ID)
		return
	case ch.Agent != "hermes" || len(q.Files) > 0 || q.Draft != "" || q.Skill != nil:
		ok = false
		writeErr(w, http.StatusBadRequest, "steer_text_only", "只有发给 Hermes 的纯文字才能现在就说，这一条答完会接着发。")
	case ru == nil || c.telling[q.ID]:
		ok = false
		steerLate(w)
	}
	if !ok {
		c.mu.Unlock()
		return
	}
	c.telling[q.ID] = true
	c.mu.Unlock()
	err := c.steer(ru, ch, q)
	c.mu.Lock()
	delete(c.telling, q.ID)
	c.mu.Unlock()

	var he *hermes.Error
	switch {
	case err == nil:
		c.writeView(w, r, ch.ID)
	case errors.Is(err, hermes.ErrNoSteer):
		writeErr(w, http.StatusConflict, "steer_unsupported", "这个版本的 Hermes 还不能中途插话。这一条还排着，答完就发。")
	case errors.Is(err, errSteerLate), errors.As(err, &he) && (he.Status == http.StatusConflict || he.Code == "run_not_found"):
		steerLate(w)
	default:
		botFail(w, ch.Bot, err)
	}
}

// toldNow 记下这一句是在它做完几批工具以后说的。Hermes 要等手上这一批工具做完才把话交给模型看，
// 中间没有做完过工具，就是还没看到。
func (r *run) toldNow(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.toldAt == nil {
		r.toldAt = map[string]int{}
	}
	r.toldAt[id] = r.batches
}

// unheard 把“现在就说”里它还没看到的几条改回没告诉过。只在这一轮没有好好答完时用：
// 答完的，没来得及看的由 Hermes 还回来（pending_steer）；你点了停下的，它直接扔掉、什么也不说。
// sure 是已经照着 Hermes 的会话对过了，队里剩下的就是没看到的；读不到会话时，才按说完以后它有没有做完过工具来猜。
func (r *run) unheard(queue []store.Queued, sure bool) []store.Queued {
	r.mu.Lock()
	defer r.mu.Unlock()
	var back, rest []store.Queued
	for _, q := range queue {
		if n, ok := r.toldAt[q.ID]; q.Told && (sure || ok && n == r.batches) {
			q.Told = false
			back = append(back, q)
		} else {
			rest = append(rest, q)
		}
	}
	return append(back, rest...)
}

// apart 是在读不到会话时猜的：中途说的话里有没有哪一句，说完以后它再没做完过工具，
// 那它多半是先答完手上这句、再接着答那一句的，出过的字里前面还有一段。
func (r *run) apart(queue []store.Queued) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.HasSuffix(strings.TrimSpace(r.view.Text), strings.TrimSpace(r.view.final)) && slices.ContainsFunc(queue, func(q store.Queued) bool {
		n, ok := r.toldAt[q.ID]
		return ok && q.Told && n == r.batches
	})
}

// recall 在说过“现在就说”的一轮结束时，读它在 Hermes 的会话里记成了什么样；没说过、读不到都是空的。
func (c *chat) recall(ru *run) []hermes.Line {
	ru.mu.Lock()
	remote, spoke := ru.remote, ru.spoke
	ru.mu.Unlock()
	if !spoke {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), recallTimeout)
	defer cancel()
	cl, ok := c.topicClient(ctx, ru.bot, ru.productionTarget)
	if !ok {
		return nil
	}
	lines, err := cl.Lines(ctx, remote)
	if err != nil {
		log.Printf("读不到 Hermes 里这一轮的记录：%v", err)
	}
	return lines
}

// leg 是一轮回答里的一段：asks 是答这一段之前中途说的几句。
type leg struct {
	store.Message
	asks []store.Queued
}

func (l *leg) has(id string) bool {
	return slices.ContainsFunc(l.asks, func(q store.Queued) bool { return q.ID == id })
}

// unfold 照着 Hermes 的会话，把结束的一轮分成先后几段，至少一段，最后一段是怎么结束的跟着 v。
//
// “现在就说”的话，它在用工具就做完那一步时看到，回答还是一段；它已经在写答案、不再用工具时，会先把这句答完，
// 再把你说的当成新的一句接着答。这几段在 Hermes 那边算同一轮，中间没有事件，定稿也只有最后一段。
func unfold(lines []hermes.Line, queue []store.Queued, v RunView) []leg {
	var out []leg
	var now leg
	used, took := 0, int64(0) // 前面几段用过的工具、用掉的时间
	done, text := 0, ""       // 到现在做完的工具、上一次说完的话
	rest := v.Text
	for i, l := range lines {
		switch {
		case i == 0: // 发起这一轮的那句
		case l.Role == "tool":
			done++
		case l.Role == "assistant" && !l.Calls:
			text = l.Text
		case l.Role == "user":
			said := split(queue, l.Text)
			if said == nil {
				continue // 不是从这里说的
			}
			queue = slices.DeleteFunc(slices.Clone(queue), func(q store.Queued) bool {
				return slices.ContainsFunc(said, func(x store.Queued) bool { return x.ID == q.ID })
			})
			if l.Mid {
				now.asks = append(now.asks, said...)
				continue
			}
			n := min(done, len(v.Tools))
			now.Message = store.Message{Role: "assistant", State: "completed", Text: text, Tools: v.Tools[used:n]}
			now.Took = min(max(int64((l.At-lines[0].At)*1000)-took, 0), v.Elapsed-took)
			if _, after, ok := strings.Cut(rest, text); ok && text != "" {
				rest = strings.TrimSpace(after)
			}
			out, used, took = append(out, now), n, took+now.Took
			now, text = leg{asks: said}, ""
		}
	}
	if v.final != "" {
		rest = v.final
	}
	now.Message = store.Message{Role: "assistant", State: v.State, Error: v.Error, Text: rest, Tools: v.Tools[used:], Took: v.Elapsed - took}
	return append(out, now)
}

var errSteerLate = errors.New("它现在接不了话")

func steerLate(w http.ResponseWriter) {
	writeErr(w, http.StatusConflict, "steer_late", "它这会儿接不了话：可能刚好答完，也可能在等你同意。这一条还排着，答完就发。")
}

// steer 问 Hermes 收不收，收了就记下来。这段时间里这一轮收不了尾（wrapUp 也要 ru.tell）：
// 要先知道这一句说没说出去，才知道答完以后还发不发。
func (c *chat) steer(ru *run, ch store.Chat, q store.Queued) error {
	ru.tell.Lock()
	defer ru.tell.Unlock()
	remote := ru.where()
	cl, ok := c.topicClient(context.Background(), ch.Bot, ru.productionTarget)
	if ru.done() || remote == "" || !ok {
		return errSteerLate
	}
	ru.mu.Lock()
	ru.spoke = true // 回应没送到的时候，它也可能收下了
	ru.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), steerTimeout)
	defer cancel()
	if err := cl.Steer(ctx, remote, q.Text); err != nil {
		return err
	}
	ru.toldNow(q.ID)
	_, err := c.o.Chats.Edit(ch.ID, func(ch *store.Chat) error {
		for i := range ch.Queue {
			if ch.Queue[i].ID == q.ID {
				ch.Queue[i].Told = true
			}
		}
		return nil
	})
	return err
}
