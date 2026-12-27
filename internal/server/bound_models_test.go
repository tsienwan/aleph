package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

// 只有面板没读到清单、目录和插件前后两次认出同一助手时，才可用直连型号补全。
func TestBoundModels(t *testing.T) {
	h := newHarness(t)
	token, key := store.NewID(), store.NewID()
	id := func() string { return store.NewID() + store.NewID() }
	b := store.HermesBinding{ID: id(), Instance: id(), Endpoint: "https://media.example.com/agent-resources"}
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(b.ID)))
	base, trip := id(), id()
	var mode atomic.Value
	var reads atomic.Int32
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("面板只能用会话令牌读取")
		}
		switch r.URL.Path {
		case "/chatlink/v1/models":
			if mode.Load() == "limited" {
				fmt.Fprint(w, `{"caps":{"model":"fixed","follow":[],"providers":[]},"efforts":["low","high"]}`)
				return
			}
			fmt.Fprint(w, `{"caps":null,"efforts":["low","high"]}`)
		case "/chatlink/v1/agents":
			if r.URL.Query().Get("resources") != "1" {
				t.Error("不能用普通聊天名单推断归属")
			}
			extra := ""
			if mode.Load() == "duplicate" {
				extra = `,{"host":"web-1","instance":"second","profile":"trip","online":true}`
			}
			fmt.Fprintf(w, `{"resourceTargets":[
				{"host":"web-1","instance":"first","profile":"","binding":%q,"online":true},
				{"host":"web-1","instance":"first","profile":"trip","binding":%q,"online":true},
				{"host":"web-2","instance":"first","profile":"trip","online":true}%s]}`, sum, sum, extra)
		default:
			t.Error("面板请求路径不对")
		}
	}))
	defer panel.Close()
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("直连只用 Hermes 密钥")
		}
		switch r.URL.Path {
		case "/plugins/aleph-link/targets":
			instance, who := b.Instance, trip
			if mode.Load() == "mismatch" {
				instance = id()
			}
			if mode.Load() == "replaced" && reads.Load() != 0 {
				who = id()
			}
			fmt.Fprintf(w, `{"version":1,"instance":%q,"binding":%q,"url":%q,"targets":[
				{"profile":"","identity":%q,"online":true,"state":"empty"},
				{"profile":"trip","identity":%q,"online":true,"state":"empty"}]}`, instance, b.ID, b.Endpoint, base, who)
		case "/p/trip/api/model/options", "/api/model/options":
			reads.Add(1)
			model := "base-model"
			if strings.HasPrefix(r.URL.Path, "/p/") {
				model = "trip-model"
			}
			fmt.Fprintf(w, `{"providers":[{"slug":"demo","models":[%q,"locked"],"unavailable_models":["locked"]},{"slug":"hidden","models":["secret"]}]}`, model)
		default:
			t.Error("直连请求路径不对")
		}
	}))
	defer direct.Close()
	b.Base = direct.URL
	if err := h.st.Update(func(s *store.State) {
		s.Hosts, s.Hostower = true, store.Hostower{URL: panel.URL, ChatToken: token}
		s.Hermes, s.HermesBinding = store.Hermes{URL: direct.URL, Key: key}, b
		s.Providers = map[string]bool{"hidden": false}
	}); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/hostower/models?kind=hermes&host="
	for _, tc := range []struct{ mode, query, want string }{
		{"profile", "web-1&profile=trip", "trip-model"},
		{"home", "web-1", "base-model"},
		{"limited", "web-1&profile=trip", "fixed"},
		{"host", "web-2&profile=trip", ""},
		{"duplicate", "web-1&profile=trip", ""},
		{"mismatch", "web-1&profile=trip", ""},
		{"replaced", "web-1&profile=trip", ""},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			mode.Store(tc.mode)
			reads.Store(0)
			r := h.do("GET", path+tc.query, "")
			var got hostower.ChatModels
			if r.Code != 200 || r.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(r.Body.Bytes(), &got) != nil ||
				!slices.Equal(got.Efforts, []string{"low", "high"}) {
				t.Fatal("读取失败或丢了可用的通用档位")
			}
			for _, secret := range []string{key, token, sum, trip, b.ID, b.Instance, b.Endpoint, "hidden", "locked"} {
				if strings.Contains(r.Body.String(), secret) {
					t.Fatal("不能返回凭据、绑定标识或隐藏的模型")
				}
			}
			c := got.Caps
			switch tc.want {
			case "":
				if c != nil || tc.mode != "replaced" && reads.Load() != 0 {
					t.Fatal("未核实归属或已变化的实例不得补全")
				}
			case "fixed":
				if c == nil || c.Model != "fixed" || len(c.Follow)+len(c.Providers) != 0 || reads.Load() != 0 {
					t.Fatal("已有明确限制时不应读取或合并直连模型")
				}
			default:
				if c == nil || c.Model != "" || !slices.Equal(c.Follow, got.Efforts) || len(c.Providers) != 1 || len(c.Providers[0].Models) != 1 ||
					c.Providers[0].Models[0].ID != tc.want || c.Providers[0].Models[0].Efforts != nil || reads.Load() != 1 {
					t.Fatal("只能补当前智能体的型号，不能推测默认值和专用档位")
				}
			}
		})
	}
}

func TestHermesModelCache(t *testing.T) {
	h := newHarness(t)
	first, next := store.NewID(), store.NewID()
	var calls atomic.Int32
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		case 2:
			fmt.Fprint(w, `{"providers":[]}`)
			return
		case 5:
			if err := h.st.Update(func(st *store.State) { st.Hermes.Key = store.NewID() }); err != nil {
				t.Error(err)
			}
		}
		model := "first-model"
		if r.Header.Get("Authorization") == "Bearer "+next {
			model = "next-model"
		}
		fmt.Fprintf(w, `{"providers":[{"slug":"demo","models":[%q]}]}`, model)
	}))
	defer direct.Close()
	connect := func(key string) {
		if err := h.st.SetHermes(store.Hermes{URL: direct.URL, Key: key}); err != nil {
			t.Fatal(err)
		}
	}
	const path = "/api/v1/chats/models?agent=hermes&bot=trip"
	connect(first)
	for _, want := range []string{`"providers":[]`, `"providers":[]`, "first-model", "first-model"} {
		r := h.do("GET", path, "")
		if r.Code != 200 || !strings.Contains(r.Body.String(), want) {
			t.Fatal("失败或空清单不缓存，可用清单才缓存")
		}
	}
	connect(next)
	if r := h.do("GET", path, ""); r.Code != 200 || !strings.Contains(r.Body.String(), "next-model") || calls.Load() != 4 {
		t.Fatal("同一地址换密钥后不能再读到旧清单")
	}
	if r := h.do("GET", path+"&refresh=1", ""); r.Code != 409 || strings.Contains(r.Body.String(), "next-model") {
		t.Fatal("读取期间连接变更须丢弃旧清单")
	}
}
