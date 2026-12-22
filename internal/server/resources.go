package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/indexer"
	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 找外部资源：在所有者自己接的资源索引里按名字找，看中哪条就让 Lumibox 离线下载。
// 下载链接里可能带着索引的密钥，所以只留在这里，给页面的是一个随机编号。

const (
	resourceTTL = time.Hour // 搜到的结果多久内可以点下载
	resourceMax = 1000      // 最多记住多少条，超过就从头来
)

type found struct {
	indexer.Item
	from store.Indexer // 从哪个索引搜到的；设置换过以后不再有效
	exp  time.Time
}

type resources struct {
	a  *lb
	mu sync.Mutex
	m  map[string]found
}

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

func indexerView(c store.Indexer) map[string]any {
	return map[string]any{"connected": c.URL != "", "url": c.URL, "kind": c.Kind}
}

func (s *resources) get(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, indexerView(s.a.o.Store.Get().Indexer))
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

func (s *resources) disconnect(w http.ResponseWriter, r *http.Request) { s.save(w, store.Indexer{}) }

func (s *resources) save(w http.ResponseWriter, c store.Indexer) {
	if err := s.a.o.Store.Update(func(st *store.State) { st.Indexer = c }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, indexerView(c))
}

// resourceView 是给页面的一条结果。
type resourceView struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Size    int64  `json:"size"`
	Seeders int    `json:"seeders"`
	Source  string `json:"source"`
	At      int64  `json:"at"`
}

func (s *resources) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || utf8.RuneCountInString(q) > 100 {
		writeErr(w, http.StatusBadRequest, "bad_query", "搜索词不能为空，也不能超过 100 个字。")
		return
	}
	conf := s.a.o.Store.Get().Indexer
	if conf.URL == "" {
		writeJSON(w, http.StatusOK, map[string]any{"state": "off", "items": []resourceView{}})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	items, err := indexer.New(conf.URL, conf.Key, conf.Kind).Search(ctx, q)
	if err != nil {
		if r.Context().Err() == nil {
			indexerFail(w, err)
		}
		return
	}
	out := make([]resourceView, 0, len(items))
	now := time.Now()
	s.mu.Lock()
	for id, f := range s.m {
		if now.After(f.exp) {
			delete(s.m, id)
		}
	}
	if s.m == nil || len(s.m)+len(items) > resourceMax {
		s.m = map[string]found{}
	}
	for _, it := range items {
		id := store.NewID()
		s.m[id] = found{it, conf, now.Add(resourceTTL)}
		out = append(out, resourceView{id, clip(it.Title, 300), it.Size, it.Seeders, clip(it.Source, 60), it.At})
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"state": "ok", "items": out})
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
	s.mu.Lock()
	f, ok := s.m[r.PathValue("id")]
	s.mu.Unlock()
	if !ok || time.Now().After(f.exp) || f.from != s.a.o.Store.Get().Indexer {
		writeErr(w, http.StatusGone, "resource_gone", "这条结果过期了，重新搜一次。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	magnet, torrent, err := indexer.New(f.from.URL, f.from.Key, f.from.Kind).Fetch(ctx, f.Link)
	if err != nil {
		indexerFail(w, err)
		return
	}
	ids, err := submit(ctx, c, magnet, torrent, f.Title, dst)
	if err != nil {
		fail(w, err)
		return
	}
	if s.a.news != nil {
		if err := s.a.news.NameTasks(ids, clip(f.Title, 300)); err != nil {
			log.Printf("记下载任务的名字：%v", err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": ids})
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
