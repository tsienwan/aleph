package server

import (
	"context"
	"errors"
	"log"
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
	from  store.Indexer // 从哪个索引搜到的；设置换过以后不再有效
	exp   time.Time
	agent bool // 是 Agent 搜到的，不是在网页上搜到的
}

type resources struct {
	a  *lb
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
	return map[string]any{"connected": c.URL != "", "url": c.URL, "kind": c.Kind,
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
	conf := s.a.o.Store.Get().Indexer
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
		if f.agent == agent {
			n++
		}
	}
	if n > resourceMax { // 只清自己这一边的：Agent 搜得再多，也不会让网页上的结果失效
		maps.DeleteFunc(s.m, func(_ string, f found) bool { return f.agent == agent })
	}
	for _, it := range items {
		id := store.NewID()
		s.m[id] = found{it, conf, now.Add(resourceTTL), agent}
		out = append(out, resourceView{id, clip(it.Title, 300), it.Size, it.Seeders, clip(it.Source, 60), it.At, names.Parse(it.Title, it.Cats)})
	}
	return out, nil
}

// download 让 Lumibox 离线下载搜到的一条。
func (s *resources) download(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dst string `json:"dst"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	c := s.a.client(w)
	if c == nil {
		return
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
	magnet, torrent, err := f.fetch(ctx)
	if err != nil {
		indexerFail(w, err)
		return
	}
	ids, err := s.hand(ctx, c, f, magnet, torrent, dst)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": ids})
}

// valid 报告搜到的一条还能不能用：没过期，资源索引的设置也没换过。
func (s *resources) valid(f found, now time.Time) bool {
	return !now.After(f.exp) && f.from == s.a.o.Store.Get().Indexer
}

func (f found) fetch(ctx context.Context) (magnet string, torrent []byte, err error) {
	return indexer.New(f.from.URL, f.from.Key, f.from.Kind).Fetch(ctx, f.Link)
}

// hand 把一条交给 Lumibox 下到 dst，记下它叫什么、是不是 Agent 交的。
func (s *resources) hand(ctx context.Context, c *lumibox.Client, f found, magnet string, torrent []byte, dst string) ([]int64, error) {
	ids, err := submit(ctx, c, magnet, torrent, f.Title, dst)
	if err == nil && s.a.news != nil {
		if err := s.a.news.NameTasks(ids, clip(f.Title, 300), f.agent); err != nil {
			log.Printf("记下载任务的名字：%v", err)
		}
	}
	return ids, err
}

func submit(ctx context.Context, c *lumibox.Client, magnet string, torrent []byte, title, dst string) ([]int64, error) {
	if magnet != "" {
		return c.Offline(ctx, []string{magnet}, dst)
	}
	// 名字只用来显示，去掉路径分隔符
	name := strings.NewReplacer("/", "_", "\\", "_").Replace(clip(title, 120)) + ".torrent"
	id, err := c.OfflineTorrent(ctx, torrent, name, dst)
	return []int64{id}, err
}
