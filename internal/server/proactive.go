package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

// 只按服务器核对过的连接和助手身份投递。显示名、头像和主机别名都不是凭据。
type proactive struct {
	c      *chat
	hw     *ho
	now    func() time.Time
	notify func(string, string)
	salt   string
}

type recipient struct{ host, profile string }
type destination struct {
	id     string
	direct hermes.CheckIn
	remote string
}

var remoteID = regexp.MustCompile("^[0-9a-f]{64}$")

func digestFields(fields ...string) string {
	h := sha256.New()
	for _, s := range fields {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func ownerOf(v store.Proactive) recipient { return recipient{v.Host, v.Profile} }
func (r recipient) find(st store.State) (int, store.Proactive) {
	for i, v := range st.Proactive {
		if ownerOf(v) == r {
			return i, v
		}
	}
	return -1, store.Proactive{Host: r.host, Profile: r.profile, Contact: store.Contact{Interval: 360, DailyLimit: 1, QuietStart: "22:00", QuietEnd: "08:00", Followup: true, Recommend: true, Chat: true}}
}
func (r recipient) ready(st store.State) bool {
	if r.host == "" {
		return st.Hermes.URL != "" && st.Hermes.Key != ""
	}
	return st.Hosts && st.Hostower.URL != "" && st.Hostower.ChatToken != "" && st.Hermes.Host != r.host
}
func (r recipient) unchanged(before, after store.State) bool {
	if !r.ready(after) {
		return false
	}
	if r.host == "" {
		return before.Hermes == after.Hermes && before.HermesBinding == after.HermesBinding
	}
	return before.Hostower.URL == after.Hostower.URL && before.Hostower.ChatToken == after.Hostower.ChatToken
}

func (c *chat) contactTarget(ctx context.Context, r recipient, st store.State) destination {
	if !r.ready(st) {
		return destination{}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if r.host != "" {
		h := st.Hostower
		list, err := hostower.New(h.URL, "", h.ChatToken).ProactiveAgents(ctx, r.host, r.profile)
		if err != nil {
			return destination{}
		}
		var d destination
		for _, a := range list {
			if a.Kind != "hermes" || a.Host != r.host || a.Profile != r.profile {
				continue
			}
			if d.id != "" || !a.Online || !a.Container || !remoteID.MatchString(a.ProactiveID) {
				return destination{}
			}
			d = destination{remote: a.ProactiveID, id: digestFields("hostower", h.URL, r.host, r.profile, a.ProactiveID)}
		}
		return d
	}
	h, b := st.Hermes, st.HermesBinding
	endpoint := b.Endpoint
	if b.ID == "" && c.o.PublicURL != nil {
		endpoint = strings.TrimSuffix(c.o.PublicURL.String(), "/") + "/agent-resources"
	}
	if endpoint == "" {
		return destination{}
	}
	d, err := hermes.New(h.URL, h.Key).LinkProfiles(ctx)
	if err != nil || !d.Proactive || d.URL != endpoint || d.Binding != b.ID || b.Instance != "" && b.Instance != d.Instance {
		return destination{}
	}
	for _, a := range d.Targets {
		if a.Profile == r.profile && a.Online && a.Identity != "" {
			return destination{id: digestFields("direct", h.URL, endpoint, d.Instance, d.Binding, a.Profile, a.Identity),
				direct: hermes.CheckIn{Version: 1, Instance: d.Instance, Identity: a.Identity, Profile: a.Profile, URL: endpoint}}
		}
	}
	return destination{}
}

// 没记过原连接的话题只作为待核对的候选。已有标记不匹配时，不能尝试在新实例上查同名会话。
func contactTopic(h store.Hermes, ch store.Chat) bool {
	if ch.ProductionTarget != "" {
		return false
	}
	target := hermesChatTarget(h, ch)
	return target != "" && (ch.HermesTarget == "" || ch.HermesTarget == target)
}

// 第二个返回值是还需要在已绑定实例上核对的根会话。
func (p *proactive) who(req *http.Request, st store.State) (recipient, string, bool) {
	q := req.URL.Query()
	for _, v := range q {
		if len(v) != 1 {
			return recipient{}, "", false
		}
	}
	switch {
	case len(q) == 1 && q.Has("chat"):
		if p.c.o.Chats == nil {
			return recipient{}, "", false
		}
		ch, ok := p.c.o.Chats.Get(q.Get("chat"))
		if !ok || !contactTopic(st.Hermes, ch) {
			return recipient{}, "", false
		}
		r := recipient{profile: ch.Bot.ID()}
		if ch.HermesTarget == "" {
			return r, ch.Session, true
		}
		return r, "", true
	case len(q) == 1 && q.Has("bot"):
		b := q.Get("bot")
		return recipient{profile: b}, "", b == "" || store.OkProfile(b)
	default:
		a := peerOf(q)
		return recipient{a.Host, a.Profile}, "", len(q) <= 3 && !q.Has("bot") && !q.Has("chat") && okPeer(a) && a.Kind == "hermes" && !strings.ContainsRune(a.Host, 0)
	}
}

func topics(c store.Contact) []string {
	var t []string
	if c.Followup {
		t = append(t, "followup")
	}
	if c.Recommend {
		t = append(t, "recommend")
	}
	if c.Chat {
		t = append(t, "chat")
	}
	return t
}
func validContact(c store.Contact) bool {
	return contactLocation(c) != nil
}

// 校验时取得时区，整轮检查和投递共用它，不在持锁写入期间再次读取时区文件。
func contactLocation(c store.Contact) *time.Location {
	if !slices.Contains([]int{60, 180, 360, 720, 1440}, c.Interval) || c.DailyLimit < 1 || c.DailyLimit > 5 || len(topics(c)) == 0 ||
		c.Timezone == "" || len(c.Timezone) > 80 || c.Timezone == "Local" {
		return nil
	}
	if c.QuietStart != "" || c.QuietEnd != "" {
		if c.QuietStart == c.QuietEnd {
			return nil
		}
		for _, v := range []string{c.QuietStart, c.QuietEnd} {
			if _, err := time.Parse("15:04", v); len(v) != 5 || err != nil {
				return nil
			}
		}
	}
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return nil
	}
	return loc
}
func quiet(c store.Contact, local time.Time) bool {
	a, b := c.QuietStart, c.QuietEnd
	if a == "" {
		return false
	}
	s := local.Format("15:04")
	if a < b {
		return a <= s && s < b
	}
	return s >= a || s < b
}

type contactView struct {
	store.Contact
	Binding        string `json:"binding"`
	Available      bool   `json:"available"`
	NextAt         string `json:"nextAt,omitempty"`
	SessionMissing bool   `json:"sessionMissing,omitempty"`
}

// 页面拿到的是一次设置的校验值，不包含连接凭据或内部身份。
func (p *proactive) view(st store.State, v store.Proactive, d destination) contactView {
	key := st.Hermes.Key
	if v.Host != "" {
		key = st.Hostower.ChatToken
	}
	x := contactView{Contact: v.Contact, Available: d.id != "", Binding: digestFields(p.salt, key, v.Host, v.Profile, v.Revision, d.id)}
	if v.Target != d.id && d.id != "" {
		x.Enabled = false
	}
	if loc := contactLocation(v.Contact); x.Enabled && x.Available && loc != nil {
		at := time.Unix(max(v.Next, p.now().Unix()), 0).In(loc)
		// 在实际时间线上推进，兼容夏令时切换时不存在或重复的本地时刻。
		for range 3 * 24 * 60 {
			if !quiet(v.Contact, at) && (v.Day != at.Format(time.DateOnly) || v.Sent < v.DailyLimit) {
				x.NextAt = at.Format(time.RFC3339)
				break
			}
			at = at.Truncate(time.Minute).Add(time.Minute)
		}
	}
	return x
}

var errContactChanged = errors.New("主动沟通对象已改变")
var errContactFull = errors.New("主动沟通助手已达上限")

func (p *proactive) settings(w http.ResponseWriter, req *http.Request) {
	s := p.c.o.Store
	st := s.Get()
	r, session, ok := p.who(req, st)
	unverified := func() {
		writeErr(w, 409, "proactive_session", "无法核对这个话题。请连回原来的 Hermes，或与这位智能体新建话题，聊一句后再设置。")
	}
	if !ok && req.URL.Query().Has("chat") {
		unverified()
		return
	}
	changed := func() {
		writeErr(w, 409, "proactive_changed", "智能体或连接已变更，请重新打开设置。")
	}
	if !ok || !r.ready(st) {
		changed()
		return
	}
	var in contactView
	if req.Method == http.MethodPut && !readJSON(w, req, &in) {
		return
	}
	_, v := r.find(st)
	d := p.c.contactTarget(req.Context(), r, st)
	x := p.view(st, v, d)
	// 只向核对过双向绑定和智能体身份的实例查询，不改写原话题的连接标记。
	if session != "" && d.id != "" && (req.Method == http.MethodGet || in.Enabled) {
		ctx, cancel := context.WithTimeout(req.Context(), 8*time.Second)
		defer cancel()
		h := st.Hermes
		if hermes.NewBot(h.URL, h.Key, r.profile).VerifySession(ctx, session) != nil {
			// 助手仍绑定在这个实例时，即使原话题被删也必须能关闭主动沟通。
			if req.Method != http.MethodGet || !x.Enabled {
				unverified()
				return
			}
			x.Available, x.SessionMissing, x.NextAt = false, true, ""
		}
	}
	if req.Method == http.MethodGet {
		if !r.unchanged(st, s.Get()) {
			changed()
			return
		}
		writeJSON(w, 200, x)
		return
	}
	if in.Binding != x.Binding || in.Enabled && !x.Available {
		changed()
		return
	}
	if in.Enabled && !validContact(in.Contact) {
		writeErr(w, 400, "proactive_invalid", "主动沟通设置不正确，请检查频率和免打扰时段。")
		return
	}
	err := s.UpdateChecked(func(next *store.State) error {
		i, cur := r.find(*next)
		if !r.unchanged(st, *next) || cur.Revision != v.Revision {
			return errContactChanged
		}
		// 从未开启的助手无需新增一行，返回的校验值也必须仍对应未保存的默认状态。
		if i < 0 && !in.Enabled {
			return nil
		}
		if !in.Enabled {
			cur.Enabled = false
			cur.Next = 0
		} else {
			if cur.Target != d.id {
				cur.Day, cur.Sent, cur.Last = "", 0, ""
			}
			cur.Target, cur.Contact = d.id, in.Contact
			cur.Next = p.now().Add(time.Duration(cur.Interval) * time.Minute).Unix()
		}
		cur.Revision = store.NewID()
		if i >= 0 {
			next.Proactive[i] = cur
		} else {
			if len(next.Proactive) >= 128 {
				j := slices.IndexFunc(next.Proactive, func(x store.Proactive) bool { return !x.Enabled })
				if j < 0 {
					return errContactFull
				}
				next.Proactive = slices.Delete(next.Proactive, j, j+1)
			}
			next.Proactive = append(next.Proactive, cur)
		}
		v = cur
		return nil
	})
	switch err {
	case nil:
		writeJSON(w, 200, p.view(st, v, d))
	case errContactChanged:
		changed()
	case errContactFull:
		writeErr(w, 409, "proactive_full", "已达到可设置主动沟通的智能体数量上限。")
	default:
		writeErr(w, 500, "save_failed", "保存主动沟通设置失败。")
	}
}
