package server

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/indexer"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 找外部资源：在所有者自己接的资源索引里按名字找，看中哪条就让 Lumibox 离线下载。
// 下载链接里可能带着索引的密钥，所以只留在这里，给页面的是一个随机编号。
// Agent 也从这里找（见 agentres.go）：记在同一处、同样的有效期，但网页和 Agent 搜到的编号互不通用。

const (
	resourceTTL = time.Hour // 搜到的结果多久内可以点下载
	resourceMax = 1000      // 网页和 Agent 各最多记住多少条，超过就从头来
)

type found struct {
	indexer.Item
	webScope        string        // 网页候选只在搜索时的网盘和索引下有效
	follow          *followToken  // 订阅取回的候选还要核对原来的订阅范围
	from            store.Indexer // 从哪个索引搜到的；设置换过以后不再有效
	exp             time.Time
	grant, revision string
	agent           bool            // 是 Agent 搜到的，不是在网页上搜到的
	chat            *candidateRoute // 只在确认过本轮来源时设置，随原候选过期和淘汰
}

type resources struct {
	a  *lb
	su *sunny // 认不出片名时借它的模型和每天的上限，见 naming_ai.go；nil 是不问
	mu sync.Mutex
	m  map[string]found
}

var errNoIndexer = errors.New("还没有接资源搜索")

func indexerFail(w http.ResponseWriter, err error) {
	var e *indexer.Error
	code := "indexer_unreachable"
	if errors.As(err, &e) {
		switch e.Status {
		case 0:
		case http.StatusUnauthorized:
			code = "indexer_unauthorized"
		case http.StatusNotFound:
			code = "indexer_not_found"
		default:
			code = "indexer_error"
		}
	}
	writeErr(w, http.StatusBadGateway, code, err.Error()+"。")
}

func indexerView(st store.State) map[string]any {
	c := st.Indexer
	type grantView struct {
		store.ResourceGrant
		Stamp        string `json:"stamp"`
		TargetHidden bool   `json:"target_hidden,omitempty"`
	}
	grants := make([]grantView, 0, len(st.AgentRes.Grants)+1)
	for _, g := range st.AgentRes.Active() {
		stamp := grantStamp(g)
		g.Hash, g.Revision = "", ""
		hidden := g.Target.Kind == "" && g.Target != (store.ResourceTarget{}) && (!st.Hosts || st.Hostower.ChatToken == "" || st.Hostower.URL != g.Target.URL)
		if hidden {
			g.Target = store.ResourceTarget{}
		}
		grants = append(grants, grantView{ResourceGrant: g, Stamp: stamp, TargetHidden: hidden})
	}
	return map[string]any{"grants": grants, "connected": c.URL != "", "url": c.URL, "kind": c.Kind,
		"agent": map[string]any{"on": st.AgentRes.Hash != "", "dirs": agentDirs(st)}}
}

func (s *resources) get(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, indexerView(s.a.o.Store.Get()))
}

// connect 保存资源索引的地址和密钥。先认出是哪种接口，顺便确认密钥能用。
func (s *resources) connect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL string `json:"url"`
		Key string `json:"key"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	base, err := indexer.CleanURL(in.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "indexer_bad_url", err.Error()+"。")
		return
	}
	cur, key := s.a.o.Store.Get().Indexer, strings.TrimSpace(in.Key)
	if key == "" {
		if cur.URL != base {
			writeErr(w, http.StatusBadRequest, "indexer_key_required", "要填密钥；地址变了也要重新填。")
			return
		}
		key = cur.Key
	}
	if len(key) > 512 || strings.ContainsAny(key, " \r\n\t") {
		writeErr(w, http.StatusBadRequest, "bad_token", "密钥的格式不对。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	full, kind, err := indexer.Detect(ctx, base, key)
	if err != nil {
		indexerFail(w, err)
		return
	}
	s.save(w, store.Indexer{URL: full, Key: key, Kind: kind})
}

// disconnect 断开资源索引。让 Agent 找资源的也一起关掉，密钥作废。
func (s *resources) disconnect(w http.ResponseWriter, r *http.Request) { s.save(w, store.Indexer{}) }

func (s *resources) save(w http.ResponseWriter, c store.Indexer) {
	if err := s.a.o.Store.Update(func(st *store.State) {
		if st.Indexer = c; c.URL == "" {
			st.AgentRes = store.AgentRes{}
		}
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, indexerView(s.a.o.Store.Get()))
}

// resourceView 是给页面的一条结果。
type resourceView struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Size    int64  `json:"size"`
	Seeders int    `json:"seeders"`
	Source  string `json:"source"`
	At      int64  `json:"at"`
	// Guess 是从名字里认出来的：什么类型、片名、第几季第几集。只看名字，不联网
	Guess names.Guess `json:"guess"`
	// 仅网页搜索返回媒体库的建议。助手只能从自己的授权内推荐。
	Recommended string `json:"recommended,omitempty"`
	// 只用于展示建议，不参与授权、命名或下载。
	saveKind string
	advice   string
	ref      string // 仅本轮助手回执的展示行标，不用于提交或网页搜索
}

func resourceResult(id string, it indexer.Item, recommendations map[string]string) resourceView {
	guess := names.Parse(it.Title, it.Cats)
	kind := saveKind(guess, it.Title, it.Cats)
	return resourceView{ID: id, Title: clip(it.Title, 300), Size: it.Size, Seeders: it.Seeders,
		Source: clip(it.Source, 60), At: it.At, Guess: guess, saveKind: kind, Recommended: recommendations[kind]}
}

func (s *resources) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || utf8.RuneCountInString(q) > 100 {
		writeErr(w, http.StatusBadRequest, "bad_query", "搜索词不能为空，也不能超过 100 个字。")
		return
	}
	if s.demo() {
		s.demoSearch(w, q)
		return
	}
	tidy := make(chan string, 1) // 和搜索一起问，不多等
	go func() { tidy <- s.a.canPlace(context.WithoutCancel(r.Context())) }()
	out, err := s.look(r.Context(), q, false)
	switch {
	case err == errNoIndexer:
		writeJSON(w, http.StatusOK, map[string]any{"state": "off", "items": []resourceView{}})
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"state": "ok", "tidy": <-tidy, "items": out})
	case r.Context().Err() == nil:
		indexerFail(w, err)
	}
}

// look 按名字找，记下找到的，返回不带链接的结果。agent 说是谁在找：Agent 只给、只记前 agentShown 条。
func (s *resources) look(ctx context.Context, q string, agent bool) ([]resourceView, error) {
	return s.lookFor(ctx, q, agent, store.ResourceGrant{})
}
func (s *resources) lookFor(ctx context.Context, q string, agent bool, g store.ResourceGrant) ([]resourceView, error) {
	start := s.a.o.Store.Get()
	return s.lookIn(ctx, q, agent, g, &start)
}

// 用同一份设置发起查询和标注搜索来源，避免查询中途换了索引时标错。
func (s *resources) lookIn(ctx context.Context, q string, agent bool, g store.ResourceGrant, start *store.State) ([]resourceView, error) {
	conf := start.Indexer
	if conf.URL == "" {
		return nil, errNoIndexer
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	items, err := indexer.New(conf.URL, conf.Key, conf.Kind).Search(ctx, q)
	if err != nil {
		return nil, err
	}
	if agent && len(items) > agentShown {
		items = items[:agentShown]
	}
	out := make([]resourceView, 0, len(items))
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]found{}
	}
	maps.DeleteFunc(s.m, func(_ string, f found) bool { return now.After(f.exp) })
	n := len(items)
	for _, f := range s.m {
		if f.agent == agent && f.grant == g.ID {
			n++
		}
	}
	if n > resourceMax { // 只清自己这一边的：Agent 搜得再多，也不会让网页上的结果失效
		maps.DeleteFunc(s.m, func(_ string, f found) bool { return f.agent == agent && f.grant == g.ID })
	}
	lb := s.a.o.Store.Lumibox()
	webScope := ""
	if !agent {
		webScope = webResourceScope(*start)
	}
	var recommendations map[string]string
	if !agent && lb.URL != "" && !lb.ReadOnly && lb.Connection == start.Lumibox.Connection {
		recommendations = libraryRecommendations(lb.Libraries)
	}
	for _, it := range items {
		it.Title = resourceText(it.Title, 300, conf.Key, lb.Token)
		it.Source = resourceText(it.Source, 60, conf.Key, lb.Token)
		id := store.NewID()
		if g.Mode != "search" {
			s.m[id] = found{Item: it, from: conf, exp: now.Add(resourceTTL), agent: agent, grant: g.ID, revision: g.Revision, webScope: webScope}
		}
		out = append(out, resourceResult(id, it, recommendations))
	}
	return out, nil
}

// download 让 Lumibox 离线下载搜到的一条。
func (s *resources) download(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dst  string  `json:"dst"`
		Save *saveAs `json:"save"` // 要存成什么；没有就原样存
	}
	if !readJSON(w, r, &in) {
		return
	}
	var c *lumibox.Client
	var connection string
	if !s.demo() {
		if connection, c = s.a.connection(w); c == nil {
			return
		}
	}
	dst := cleanDir(in.Dst)
	if dst == "" {
		writeErr(w, http.StatusBadRequest, "bad_path", "目录要写成以 / 开头的路径。")
		return
	}
	f, ok := s.pickUp(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusGone, "resource_gone", "这条结果过期了，重新搜一次。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	p := parcel{title: f.Title, deal: deal{dst: dst}}
	if f.follow != nil || f.webScope != "" {
		p.valid = func() bool { return s.valid(f, time.Now()) }
	}
	if in.Save != nil {
		if p.deal, ok = s.a.agree(ctx, w, c, *in.Save, f.Title, f.Cats, dst); !ok {
			return
		}
	}
	if s.demo() {
		demoHand(w, p)
		return
	}
	if err := f.fetch(ctx, &p); err != nil {
		indexerFail(w, err)
		return
	}
	ids, err := s.a.hand(ctx, c, connection, p)
	if err != nil {
		handFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": ids})
}

// valid 报告搜到的一条还能不能用：没过期，资源索引的设置也没换过。
func (s *resources) valid(f found, now time.Time) bool {
	st := s.a.o.Store.Get()
	return f.validFor(st.Indexer, now) && f.follow.active(st) && (f.webScope == "" || f.webScope == webResourceScope(st))
}

func webResourceScope(st store.State) string {
	return st.ResourceEpoch + "/" + namingScope(st.Lumibox)
}

func (f found) validFor(indexer store.Indexer, now time.Time) bool {
	return !now.After(f.exp) && f.from == indexer
}

// fetch 取回磁力链或者种子文件，放进 p。
func (f found) fetch(ctx context.Context, p *parcel) error {
	magnet, torrent, err := indexer.New(f.from.URL, f.from.Key, f.from.Kind).Fetch(ctx, f.Link)
	if magnet != "" {
		p.links = []string{magnet}
	}
	p.torrent = torrent
	return err
}
