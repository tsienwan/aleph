package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/store"
	"github.com/tsienwan/aleph/internal/webpush"
)

// 推送通知（Web Push）：手机或电脑上的浏览器订阅之后，Aleph 在有事要你处理时直接推过去，页面没开着也收得到。
// 推什么：铃铛里新出现的事（Hostower 待批准、Agent 等你确认、下载失败或完成、追的有更新、主机告警、新的登录），以及跑得久的 Agent 回答完了。
// 推送内容用浏览器给的公钥加密，推送服务（Google、Mozilla、Apple、Microsoft）看不到；推送地址只认这几家。

const (
	maxPushSubs     = 20
	pushEvery       = 15 * time.Second // 多久看一次铃铛里有没有新的事
	pushDoneAfter   = 30 * time.Second // 回答跑了多久以上，回答完了才推（短的你多半正看着）
	pushSendTimeout = 15 * time.Second
	pushSeenKeep    = 48 * time.Hour
)

var pushEvents = []string{"approval", "agent", "agent_done", "update", "download", "download_done", "host", "login"}

// pushClient 发通知用（测试里换成假的推送服务）。
var pushClient = &http.Client{Timeout: pushSendTimeout}

// pushText 是通知的标题，按订阅时界面的语言写。服务端没有词典，这几句直接写在这里。
var pushText = map[string]map[string]string{
	"zh":    {"proactive": "收到了主动消息", "approval": "Hostower 有请求等你批准", "agent": "Agent 在等你确认", "agent_done": "Agent 回答完了", "agent_failed": "Agent 这一轮没答完", "download": "下载失败", "update": "追的有更新", "download_done": "下载完成", "test": "Aleph 的通知已经开好了", "test_body": "以后有事要你处理时会这样提醒你。", "host_offline": "主机离线了", "host_disk": "磁盘快满了", "host_mem": "内存一直很高", "host_traffic": "流量快用完了", "login": "有新设备登录了 Aleph", "login_failed": "有人在试着登录 Aleph"},
	"zh-TW": {"proactive": "收到主動訊息", "approval": "Hostower 有請求等你核准", "agent": "Agent 在等你確認", "agent_done": "Agent 回答完了", "agent_failed": "Agent 這一輪沒答完", "download": "下載失敗", "update": "追的有更新", "download_done": "下載完成", "test": "Aleph 的通知已經開好了", "test_body": "以後有事要你處理時會這樣提醒你。", "host_offline": "主機離線了", "host_disk": "磁碟快滿了", "host_mem": "記憶體一直很高", "host_traffic": "流量快用完了", "login": "有新裝置登入了 Aleph", "login_failed": "有人在試著登入 Aleph"},
	"en":    {"proactive": "New message", "approval": "A Hostower request needs your approval", "agent": "The Agent is waiting for you", "agent_done": "The Agent has replied", "agent_failed": "The Agent didn't finish", "download": "Download failed", "update": "Something you follow has a new part", "download_done": "Download finished", "test": "Aleph notifications are on", "test_body": "You'll get a notification like this when something needs you.", "host_offline": "Host is offline", "host_disk": "Disk is almost full", "host_mem": "Memory has stayed high", "host_traffic": "Traffic quota is almost used up", "login": "New sign-in to Aleph", "login_failed": "Someone is trying to sign in to Aleph"},
	"ja":    {"proactive": "新しいメッセージがあります", "approval": "Hostower のリクエストが承認待ちです", "agent": "Agent が確認を待っています", "agent_done": "Agent が回答しました", "agent_failed": "Agent の回答が途中で終わりました", "download": "ダウンロードに失敗しました", "update": "追っている作品が更新されました", "download_done": "ダウンロードが完了しました", "test": "Aleph の通知がオンになりました", "test_body": "対応が必要なことがあると、このようにお知らせします。", "host_offline": "ホストがオフラインです", "host_disk": "ディスクの空きが残りわずかです", "host_mem": "メモリ使用率が高い状態が続いています", "host_traffic": "通信量の上限に近づいています", "login": "Aleph に新しいログインがありました", "login_failed": "Aleph へのログインが繰り返し失敗しています"},
	"ko":    {"proactive": "새 메시지가 있어요", "approval": "Hostower 요청이 승인을 기다리고 있어요", "agent": "Agent가 확인을 기다리고 있어요", "agent_done": "Agent가 답변했어요", "agent_failed": "Agent가 이번 답변을 끝내지 못했어요", "download": "다운로드 실패", "update": "보고 있는 작품이 업데이트됐어요", "download_done": "다운로드 완료", "test": "Aleph 알림이 켜졌어요", "test_body": "처리할 일이 생기면 이렇게 알려 드려요.", "host_offline": "호스트가 오프라인이에요", "host_disk": "디스크가 거의 찼어요", "host_mem": "메모리 사용률이 계속 높아요", "host_traffic": "트래픽 한도가 거의 찼어요", "login": "Aleph에 새 기기가 로그인했어요", "login_failed": "누군가 Aleph 로그인을 시도하고 있어요"},
	"fr":    {"proactive": "Nouveau message", "approval": "Une demande Hostower attend votre approbation", "agent": "L'Agent attend votre confirmation", "agent_done": "L'Agent a répondu", "agent_failed": "L'Agent n'a pas terminé", "download": "Échec du téléchargement", "update": "Du nouveau dans ce que vous suivez", "download_done": "Téléchargement terminé", "test": "Les notifications Aleph sont activées", "test_body": "Vous recevrez une notification comme celle-ci quand quelque chose vous attend.", "host_offline": "Hôte hors ligne", "host_disk": "Disque presque plein", "host_mem": "Mémoire élevée en continu", "host_traffic": "Quota de trafic presque épuisé", "login": "Nouvelle connexion à Aleph", "login_failed": "Quelqu'un essaie de se connecter à Aleph"},
	"de":    {"proactive": "Neue Nachricht", "approval": "Eine Hostower-Anfrage wartet auf deine Freigabe", "agent": "Der Agent wartet auf dich", "agent_done": "Der Agent hat geantwortet", "agent_failed": "Der Agent ist nicht fertig geworden", "download": "Download fehlgeschlagen", "update": "Neues bei etwas, dem du folgst", "download_done": "Download abgeschlossen", "test": "Aleph-Benachrichtigungen sind an", "test_body": "So wirst du benachrichtigt, wenn etwas auf dich wartet.", "host_offline": "Host ist offline", "host_disk": "Festplatte fast voll", "host_mem": "Speicherauslastung dauerhaft hoch", "host_traffic": "Datenvolumen fast aufgebraucht", "login": "Neue Anmeldung bei Aleph", "login_failed": "Jemand versucht, sich bei Aleph anzumelden"},
}

func pushWord(lang, key string) string {
	if m, ok := pushText[lang]; ok {
		return m[key]
	}
	if strings.HasPrefix(lang, "zh") {
		return pushText["zh"][key]
	}
	return pushText["en"][key]
}

// pushMsg 是推给浏览器的内容，service worker 照着显示。
type pushMsg struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`
}

type pusher struct {
	o     Options
	items func(context.Context) ([]InboxItem, []string) // 铃铛里现在有哪些事、哪些服务连不上（测试里换成假的）
	hc    *http.Client

	mu    sync.Mutex
	seen  map[string]time.Time // 推过（或开始时已经在）的铃铛条目
	ready map[string]bool      // 哪些来源已经成功看过一次。每个来源第一次只记下已有的，不推
}

func newPusher(o Options, ib *inbox) *pusher {
	p := &pusher{o: o, hc: pushClient, seen: map[string]time.Time{}, ready: map[string]bool{}}
	if ib != nil {
		p.items = ib.collect
	}
	return p
}

func (p *pusher) conf() store.Push { return p.o.Store.Get().Push }

// key 返回 VAPID 私钥，还没有就生成一个存下。
func (p *pusher) key() (string, error) {
	if k := p.conf().Key; k != "" {
		return k, nil
	}
	k, err := webpush.NewKey()
	if err != nil {
		return "", err
	}
	err = p.o.Store.Update(func(st *store.State) {
		if st.Push.Key == "" {
			st.Push.Key = k
		}
	})
	return p.conf().Key, err
}

// subject 是 VAPID 里的联系方式：有对外地址就用它，没有就用一个保留域名的邮箱。
func (p *pusher) subject() string {
	if p.o.PublicURL != nil && p.o.PublicURL.Scheme == "https" {
		return p.o.PublicURL.String()
	}
	return "mailto:aleph@example.com"
}

type pushSubView struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Added int64  `json:"added"`
	// Endpoint 只给页面认出“这台设备”用
	Endpoint string `json:"endpoint"`
}

func (p *pusher) get(w http.ResponseWriter, r *http.Request) {
	k, err := p.key()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "push_key_failed", "生成推送密钥失败："+err.Error())
		return
	}
	pub, _ := webpush.PublicKey(k)
	c := p.conf()
	subs := []pushSubView{}
	for _, s := range c.Subs {
		subs = append(subs, pushSubView{ID: s.ID, Name: s.Name, Added: s.Added, Endpoint: s.Endpoint})
	}
	writeJSON(w, http.StatusOK, map[string]any{"key": pub, "events": c.Events, "subs": subs})
}

func (p *pusher) subscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
		Lang string `json:"lang"`
		Name string `json:"name"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !webpush.AllowedEndpoint(in.Endpoint) {
		writeErr(w, http.StatusBadRequest, "push_endpoint", "这个浏览器的推送服务不在支持的范围里。")
		return
	}
	if len(in.Keys.P256dh) > 200 || len(in.Keys.Auth) > 60 || in.Keys.P256dh == "" || in.Keys.Auth == "" {
		writeErr(w, http.StatusBadRequest, "bad_subscription", "订阅信息不完整。")
		return
	}
	if len(in.Lang) > 16 {
		in.Lang = ""
	}
	// 设备名和登录记录里一样，从 User-Agent 归纳，不信页面自己报的
	in.Name = deviceOf(r.UserAgent())
	if utf8.RuneCountInString(in.Name) > 60 {
		in.Name = string([]rune(in.Name)[:60])
	}
	if _, err := p.key(); err != nil {
		writeErr(w, http.StatusInternalServerError, "push_key_failed", "生成推送密钥失败："+err.Error())
		return
	}
	sub := store.PushSub{ID: store.NewID(), Endpoint: in.Endpoint, P256dh: in.Keys.P256dh, Auth: in.Keys.Auth, Lang: in.Lang, Name: in.Name, Added: time.Now().Unix()}
	hash, full, out := sessionHash(r), false, false
	err := p.o.Store.Update(func(st *store.State) {
		// 在同一次修改里找它的登录：正好这时被退出的设备，不能又把自己加回来
		i := slices.IndexFunc(st.Auth.Sessions, func(s store.Session) bool { return s.Hash == hash })
		if out = i < 0; out {
			return
		}
		sub.Session = st.Auth.Sessions[i].ID
		// 同一个推送地址重新订阅：换掉旧的
		st.Push.Subs = slices.DeleteFunc(st.Push.Subs, func(x store.PushSub) bool { return x.Endpoint == in.Endpoint })
		if len(st.Push.Subs) >= maxPushSubs {
			full = true
			return
		}
		st.Push.Subs = append(st.Push.Subs, sub)
	})
	if out {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "请先登录。")
		return
	}
	if full {
		writeErr(w, http.StatusConflict, "push_full", "订阅通知的设备太多了，先在设置里去掉几台。")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": sub.ID})
}

// renew 在页面打开时把这台设备的订阅记到现在的登录名下：登录到期以后重新登录，编号变了、订阅没变，
// 不改过来的话，之后让这个登录退出时会漏掉它，“退出其他设备”反而会把正在用的这台去掉。
// 只改已经有的，不新建：去掉了的设备不能靠它回来。
func (p *pusher) renew(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	session, ok := p.o.Store.SessionID(sessionHash(r))
	stale := func(x store.PushSub) bool { return x.Endpoint == in.Endpoint && x.Session != session }
	if ok && slices.ContainsFunc(p.conf().Subs, stale) { // 每次打开页面都会来，没变就不写盘
		if err := p.o.Store.Update(func(st *store.State) {
			for i := range st.Push.Subs {
				if stale(st.Push.Subs[i]) {
					st.Push.Subs[i].Session = session
				}
			}
		}); err != nil {
			writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// unsubscribe 按编号或推送地址去掉一台设备。
func (p *pusher) unsubscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID       string `json:"id"`
		Endpoint string `json:"endpoint"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	err := p.o.Store.Update(func(st *store.State) {
		st.Push.Subs = slices.DeleteFunc(st.Push.Subs, func(x store.PushSub) bool {
			return (in.ID != "" && x.ID == in.ID) || (in.Endpoint != "" && x.Endpoint == in.Endpoint)
		})
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (p *pusher) setEvents(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Events []string `json:"events"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	list := []string{}
	for _, e := range pushEvents {
		if slices.Contains(in.Events, e) {
			list = append(list, e)
		}
	}
	if err := p.o.Store.Update(func(st *store.State) { st.Push.Events = list }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": list})
}

// test 给所有设备（或者只给 endpoint 这一台）发一条试试，回报每台成功没有。
func (p *pusher) test(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var subs []store.PushSub
	for _, s := range p.conf().Subs {
		if in.Endpoint == "" || s.Endpoint == in.Endpoint {
			subs = append(subs, s)
		}
	}
	if len(subs) == 0 {
		writeErr(w, http.StatusNotFound, "push_no_device", "还没有设备订阅通知。")
		return
	}
	results := p.send(r.Context(), subs, func(lang string) pushMsg {
		return pushMsg{Kind: "test", Title: pushWord(lang, "test"), Body: pushWord(lang, "test_body"), URL: "/settings/notify", Tag: "test"}
	})
	type result struct {
		Name  string `json:"name"`
		OK    bool   `json:"ok"`
		Error string `json:"error,omitempty"`
	}
	out := []result{}
	for i, s := range subs {
		res := result{Name: s.Name, OK: results[i] == nil}
		if results[i] != nil {
			res.Error = results[i].Error()
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": out})
}

// send 并发发给这些设备；失效的订阅顺手删掉。返回每台的结果。
func (p *pusher) send(ctx context.Context, subs []store.PushSub, msg func(lang string) pushMsg) []error {
	k, err := p.key()
	errs := make([]error, len(subs))
	if err != nil {
		for i := range errs {
			errs[i] = err
		}
		return errs
	}
	var wg sync.WaitGroup
	for i, s := range subs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m := msg(s.Lang)
			body, _ := json.Marshal(m)
			urgency := "normal"
			if m.Kind == "approval" || m.Kind == "agent" {
				urgency = "high"
			}
			c, cancel := context.WithTimeout(context.WithoutCancel(ctx), pushSendTimeout)
			defer cancel()
			errs[i] = webpush.Send(c, p.hc, webpush.Subscription{Endpoint: s.Endpoint, P256dh: s.P256dh, Auth: s.Auth}, body,
				webpush.Options{Key: k, Subject: p.subject(), Urgency: urgency, Topic: topic(m.Tag)})
		}()
	}
	wg.Wait()
	var gone []string
	for i, err := range errs {
		if errors.Is(err, webpush.ErrGone) {
			gone = append(gone, subs[i].ID)
		} else if err != nil {
			log.Printf("推送到 %s 失败：%v", subs[i].Name, err)
		}
	}
	if len(gone) > 0 {
		p.o.Store.Update(func(st *store.State) {
			st.Push.Subs = slices.DeleteFunc(st.Push.Subs, func(x store.PushSub) bool { return slices.Contains(gone, x.ID) })
		})
	}
	return errs
}

// topic 是推送服务认的 Topic：只能是 32 个以内的 URL 安全字符。
func topic(tag string) string {
	var b strings.Builder
	for _, r := range tag {
		if b.Len() >= 32 {
			break
		}
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// notify 按设置推一类事。
func (p *pusher) notify(kind string, msg func(lang string) pushMsg) {
	c := p.conf()
	if len(c.Subs) == 0 || !slices.Contains(c.Events, kind) {
		return
	}
	p.send(context.Background(), c.Subs, msg)
}

// agentDone 是一轮回答结束：跑得久的才推。
func (p *pusher) agentDone(ch store.Chat, v RunView, took time.Duration) {
	if took < pushDoneAfter || v.State == "cancelled" {
		return
	}
	key := "agent_done"
	if v.State == "failed" {
		key = "agent_failed"
	}
	body := clip(strings.Join(strings.Fields(v.Text), " "), 120)
	if v.State == "failed" {
		body = clip(v.Error, 120)
	}
	p.notify("agent_done", func(lang string) pushMsg {
		return pushMsg{Kind: "agent_done", Title: pushWord(lang, key) + " · " + ch.Title, Body: body, URL: "/agent?c=" + ch.ID, Tag: "done-" + ch.ID}
	})
}

// watch 定时看铃铛，新出现的事推出去。没有设备订阅时什么也不做（不去访问 Hostower 和 Lumibox）。
func (p *pusher) watch(ctx context.Context) {
	t := time.NewTicker(pushEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if len(p.conf().Subs) == 0 {
			continue
		}
		p.check(ctx)
	}
}

// inboxSource 说一类事是从哪个服务问来的；Aleph 自己知道的返回空。
func inboxSource(kind string) string {
	switch kind {
	case "approval":
		return "hostower"
	case "download", "download_done":
		return "lumibox"
	}
	return ""
}

func (p *pusher) check(ctx context.Context) {
	items, unreachable := p.items(ctx)
	st := p.o.Store.Get()
	// 没接上的服务不算看过：以后接上时，它那边早就有的事也只记下、不推
	off := map[string]bool{"hostower": p.o.Store.Watched().URL == "", "lumibox": st.Lumibox.URL == ""}
	for _, s := range unreachable {
		off[s] = true
	}
	now := time.Now()
	p.mu.Lock()
	var fresh []InboxItem
	for _, it := range items {
		id := it.ID
		if it.Kind == "host" { // 同一台好了又出事，要再说一次
			id += "@" + strconv.FormatInt(it.At, 10)
		}
		if _, ok := p.seen[id]; !ok && p.ready[inboxSource(it.Kind)] {
			fresh = append(fresh, it)
		}
		p.seen[id] = now
	}
	for id, at := range p.seen {
		if now.Sub(at) > pushSeenKeep {
			delete(p.seen, id)
		}
	}
	for _, s := range []string{"", "hostower", "lumibox"} {
		p.ready[s] = p.ready[s] || !off[s]
	}
	p.mu.Unlock()
	for _, it := range fresh {
		link := it.Link // Hostower 待批准的是它网页上这个请求的地址：批准只能在那里做
		p.notify(it.Kind, func(lang string) pushMsg {
			body := it.Title
			if it.Detail != "" {
				body += " · " + it.Detail
			}
			if it.Value > 0 {
				body += " · " + strconv.Itoa(it.Value) + "%"
			}
			word := it.Kind
			if it.What != "" {
				word += "_" + it.What
			}
			return pushMsg{Kind: it.Kind, Title: pushWord(lang, word), Body: clip(body, 160), URL: link, Tag: it.ID}
		})
	}
}
