package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// site 是假的资料网站：TMDB、Bangumi、Open Library 和它们的图片都在一个地址上，记着每个路径被要过几次。
// 地址在整个测试程序里只设一次、一直不变，每个测试换里面的内容：后台还在取图的时候换地址会撞车。
type site struct {
	*http.ServeMux
	URL string

	mu   sync.Mutex
	hits []string // 方法之外的路径和参数，按先后
}

var fakeSite struct {
	once sync.Once
	srv  *httptest.Server
	mu   sync.RWMutex
	now  *site
}

func newSite(t *testing.T) *site {
	t.Helper()
	fakeSite.once.Do(func() {
		fakeSite.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fakeSite.mu.RLock()
			s := fakeSite.now
			fakeSite.mu.RUnlock()
			s.mu.Lock()
			s.hits = append(s.hits, r.URL.RequestURI())
			s.mu.Unlock()
			s.ServeHTTP(w, r)
		}))
		u := fakeSite.srv.URL
		tmdbAPI, tmdbImage, bgmAPI, olAPI, olCovers, imageHosts, testMeta = u+"/3", u+"/t/p/", u, u, u, []string{"127.0.0.1"}, true
	})
	s := &site{ServeMux: http.NewServeMux(), URL: fakeSite.srv.URL}
	fakeSite.mu.Lock()
	fakeSite.now = s
	fakeSite.mu.Unlock()
	return s
}

// body 让一个路径回固定的内容。
func (s *site) body(path, body string) {
	s.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) })
}

// count 是以 prefix 开头的地址被要过几次。
func (s *site) count(prefix string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, h := range s.hits {
		if strings.HasPrefix(h, prefix) {
			n++
		}
	}
	return n
}
