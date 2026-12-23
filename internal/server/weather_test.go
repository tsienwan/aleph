package server

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

// fakeBrain 是假的模型接口：带图的请求回 seen，别的回“好呀”；记下每次请求。
func fakeBrain(t *testing.T, seen *atomic.Value) (string, func() []string) {
	var mu sync.Mutex
	var bodies []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Messages []json.RawMessage
		}
		json.NewDecoder(r.Body).Decode(&in)
		all, _ := json.Marshal(in.Messages)
		mu.Lock()
		bodies = append(bodies, string(all))
		mu.Unlock()
		text := "好呀"
		if strings.Contains(string(all), "image_url") {
			text = seen.Load().(string)
		}
		b, _ := json.Marshal(text)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: {\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n", b)
	}))
	t.Cleanup(s.Close)
	return s.URL + "/v1", func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, bodies...) }
}

func TestWeather(t *testing.T) {
	h := newHarness(t)
	var hits atomic.Int32
	bad := atomic.Bool{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/geo" {
			w.Write([]byte(`{"results":[{"name":"示例市","admin1":"示例省","country":"某国","latitude":12.3456,"longitude":65.4321}]}`))
			return
		}
		hits.Add(1)
		if bad.Load() || r.URL.Query().Get("latitude") != "12.35" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Write([]byte(`{"current":{"temperature_2m":23.4,"weather_code":61,"is_day":1,"wind_speed_10m":12},"daily":{"temperature_2m_max":[25.6],"temperature_2m_min":[18.2],"precipitation_probability_max":[80]}}`))
	}))
	defer s.Close()
	oldW, oldG := weatherAPI, geocodeAPI
	weatherAPI, geocodeAPI = s.URL+"/w", s.URL+"/geo"
	defer func() { weatherAPI, geocodeAPI = oldW, oldG }()

	if got := h.do("GET", "/api/v1/weather", "").Body.String(); !strings.Contains(got, `"off"`) || hits.Load() != 0 {
		t.Fatalf("没选地方就不该查：%s", got)
	}
	if got := h.do("GET", "/api/v1/weather/places?q=示例&lang=zh-CN", "").Body.String(); !strings.Contains(got, "示例省 · 某国") {
		t.Fatalf("找地方：%s", got)
	}
	if got := h.do("PUT", "/api/v1/settings/weather", `{"place":"x","lat":95,"lon":0}`); got.Code != http.StatusBadRequest {
		t.Fatalf("坐标不对应该拒绝：%s", got.Body)
	}
	if got := h.do("PUT", "/api/v1/settings/weather", `{"place":"示例市","lat":12.3456,"lon":65.4321}`).Body.String(); !strings.Contains(got, `"kind":"rain"`) {
		t.Fatalf("选好就该有天气：%s", got)
	}
	bad.Store(true)
	if got := h.do("GET", "/api/v1/weather", "").Body.String(); !strings.Contains(got, `"rain"`) || hits.Load() != 1 {
		t.Fatalf("半小时内用查过的：%s，查了 %d 次", got, hits.Load())
	}

	// 她聊天时知道天气，但不知道你在哪；时间按你那边的时区
	var seen atomic.Value
	seen.Store("")
	base, bodies := fakeBrain(t, &seen)
	h.st.SetSunny(store.Sunny{URL: base, Key: "k", Model: "m", Daily: 1})
	h.do("POST", "/api/v1/sunny/chat", `{"text":"你好","tz":480}`)
	if b := bodies(); len(b) != 1 || !strings.Contains(b[0], "在下雨，23 度，今天 18 到 26 度") || strings.Contains(b[0], "示例市") {
		t.Fatalf("说明里的天气不对：%v", b)
	}
	if got := h.do("PUT", "/api/v1/settings/weather", `{"place":""}`).Body.String(); !strings.Contains(got, `"off"`) {
		t.Fatalf("关掉：%s", got)
	}
}

func TestSunnyEye(t *testing.T) {
	h := newHarness(t)
	var seen atomic.Value
	seen.Store("不知道")
	base, bodies := fakeBrain(t, &seen)
	if got := h.do("PUT", "/api/v1/settings/sunny/eye", `{"same":true,"model":"v"}`).Body.String(); !strings.Contains(got, "sunny_off") {
		t.Fatalf("还没接聊天模型：%s", got)
	}
	h.st.SetSunny(store.Sunny{URL: base, Key: testSunnyKey, Model: "m", Daily: 1})
	if got := h.do("PUT", "/api/v1/settings/sunny/eye", `{"same":true,"model":"v"}`).Body.String(); !strings.Contains(got, "sunny_blind") {
		t.Fatalf("看不了图的应该说清楚：%s", got)
	}
	seen.Store("红")
	if got := h.do("PUT", "/api/v1/settings/sunny/eye", `{"same":true,"model":"v"}`).Body.String(); !strings.Contains(got, `"model":"v"`) || strings.Contains(got, testSunnyKey) {
		t.Fatalf("接上看图的模型：%s", got)
	}
	if got := h.do("GET", "/api/v1/boot", "").Body.String(); !strings.Contains(got, `"sunny_eye":true`) {
		t.Fatalf("启动信息：%s", got)
	}

	// 假的一话漫画：三页大图
	var png1 strings.Builder
	png.Encode(&png1, image.NewRGBA(image.Rect(0, 0, 1600, 900)))
	var asked []int
	h.su.page = func(_ context.Context, dir, name, part string, n int) ([]byte, string, error) {
		if dir != "/漫画" || name != "星港" || part != "1.cbz" {
			t.Errorf("取错了：%s %s %s", dir, name, part)
		}
		asked = append(asked, n)
		return []byte(png1.String()), "image/png", nil
	}
	say := func(body string) string { return h.do("POST", "/api/v1/sunny/chat", body).Body.String() }
	scene := func(pos int) string {
		return fmt.Sprintf(`"scene":{"kind":"comic","title":"星港","dir":"/漫画","name":"星港","file":"1.cbz","pos":%d,"excerpt":"页面自己编的"}`, pos)
	}
	n := len(bodies())
	seen.Store("戴帽子的人在\n码头挥手。")
	say(`{"text":"他在干嘛",` + scene(1) + `}`)
	b := bodies()[n:]
	if len(b) != 2 || !strings.Contains(b[0], "data:image/jpeg;base64,") || !strings.Contains(b[1], "戴帽子的人在 码头挥手。") || strings.Contains(b[1], "页面自己编的") || strings.Contains(b[1], "image_url") {
		t.Fatalf("应该先看图再聊：%d 次 %.300s", len(b), b)
	}
	seen.Store("船开走了。")
	say(`{"auto":true,` + scene(2) + `}`)
	b = bodies()[n+2:]
	if len(b) != 2 || !strings.Contains(b[1], "上一页：戴帽子") || !strings.Contains(b[1], "这一页：船开走了") {
		t.Fatalf("第二页要带上前一页：%v", b)
	}
	say(`{"text":"再说一次",` + scene(1) + `}`)
	if fmt.Sprint(asked) != "[0 1]" || strings.Contains(bodies()[n+4], "船开走了。\\n</材料") {
		t.Fatalf("看过的页不再看，后面的页不能带上：%v", asked)
	}

	// 断开看图：主动开口时没画面就不问模型
	h.do("DELETE", "/api/v1/settings/sunny/eye", "")
	n = len(bodies())
	if got := say(`{"auto":true,` + scene(3) + `}`); !strings.Contains(got, `"done":true`) || len(bodies()) != n {
		t.Fatalf("看不到画面就不该开口：%s", got)
	}
}

func TestShrink(t *testing.T) {
	var b strings.Builder
	png.Encode(&b, image.NewGray(image.Rect(0, 0, 1500, 9000)))
	out, mime, err := shrink(context.Background(), []byte(b.String()), "image/png", "", eyeSpec)
	if err != nil || mime != "image/jpeg" {
		t.Fatal(mime, err)
	}
	c, _, _ := image.DecodeConfig(strings.NewReader(string(out)))
	if c.Width != 768 || c.Height != 2304 {
		t.Fatalf("条漫只看开头一段：%dx%d", c.Width, c.Height)
	}
	if _, _, err := shrink(context.Background(), []byte("坏的"), "image/avif", "", eyeSpec); err == nil {
		t.Fatal("看不了的格式应该报错")
	}
	// 文件头写 10×10、第一帧却是 0×0 的 GIF：解得开，但没有内容可缩
	empty := "GIF89a\x0a\x00\x0a\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff\x2c\x00\x00\x00\x00\x00\x00\x00\x00\x00\x02\x01\x2c\x00\x3b"
	if _, _, err := shrink(context.Background(), []byte(empty), "image/gif", "", coverSpec); err == nil {
		t.Fatal("空的第一帧应该报错")
	}
}
