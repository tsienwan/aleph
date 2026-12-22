package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/httpx"
	"github.com/tsienwan/aleph/internal/store"
)

// 小葵知道的天气。地方由所有者在设置里选，天气从 Open-Meteo 查（不要密钥），只发送选的地名和两位小数的坐标。
// 没选地方就不查。查不到时她只是不知道天气，别的都照常。

const (
	weatherKeep  = 30 * time.Minute // 查一次用多久
	weatherStale = 3 * time.Hour    // 一直查不到时，旧的最多再用多久
	weatherRetry = 5 * time.Minute  // 查不到时隔多久再试
)

// 查天气和查地名的接口（测试里换成假的）。
var (
	weatherAPI  = "https://api.open-meteo.com/v1/forecast"
	geocodeAPI  = "https://geocoding-api.open-meteo.com/v1/search"
	weatherHTTP = httpx.Client(10 * time.Second)
)

// Sky 是此刻的天气。Kind 是归好的几类：clear、cloudy、fog、rain、snow、thunder。
type Sky struct {
	Kind string  `json:"kind"`
	Day  bool    `json:"day"`
	Temp float64 `json:"temp"`
	Low  float64 `json:"low"`
	High float64 `json:"high"`
	Wind float64 `json:"wind"` // 公里每小时
	Rain int     `json:"rain"` // 今天下雨的可能，百分比
}

type weather struct {
	o    Options
	mu   sync.Mutex
	at   store.Weather // 下面这份是哪里的
	sky  Sky
	got  time.Time // 查到的时间
	next time.Time // 最早什么时候再查
	busy bool
}

func skyKind(code int) string {
	switch {
	case code >= 95:
		return "thunder"
	case code >= 85 && code <= 86, code >= 71 && code <= 77:
		return "snow"
	case code >= 51:
		return "rain"
	case code == 45 || code == 48:
		return "fog"
	case code >= 2:
		return "cloudy"
	}
	return "clear"
}

func openMeteo(ctx context.Context, api string, q url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	res, err := weatherHTTP.Do(req)
	if err != nil {
		return errors.New("连不上 Open-Meteo")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Open-Meteo 返回了 %d", res.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out) != nil {
		return errors.New("Open-Meteo 的回应读不懂")
	}
	return nil
}

func fetchSky(ctx context.Context, at store.Weather) (Sky, error) {
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	var out struct {
		Current *struct {
			Temp float64 `json:"temperature_2m"`
			Code int     `json:"weather_code"`
			Day  int     `json:"is_day"`
			Wind float64 `json:"wind_speed_10m"`
		} `json:"current"`
		Daily struct {
			High []float64 `json:"temperature_2m_max"`
			Low  []float64 `json:"temperature_2m_min"`
			Rain []int     `json:"precipitation_probability_max"`
		} `json:"daily"`
	}
	err := openMeteo(ctx, weatherAPI, url.Values{"latitude": {f(at.Lat)}, "longitude": {f(at.Lon)}, "current": {"temperature_2m,weather_code,is_day,wind_speed_10m"},
		"daily": {"temperature_2m_max,temperature_2m_min,precipitation_probability_max"}, "timezone": {"auto"}, "forecast_days": {"1"}}, &out)
	if err != nil {
		return Sky{}, err
	}
	if out.Current == nil || len(out.Daily.High) == 0 || len(out.Daily.Low) == 0 {
		return Sky{}, errors.New("Open-Meteo 没有给出这里的天气")
	}
	s := Sky{Kind: skyKind(out.Current.Code), Day: out.Current.Day == 1, Temp: out.Current.Temp, Wind: out.Current.Wind, High: out.Daily.High[0], Low: out.Daily.Low[0]}
	if len(out.Daily.Rain) > 0 {
		s.Rain = out.Daily.Rain[0]
	}
	return s, nil
}

// now 返回现在的天气。该更新时去查一次：wait 为真就等结果，否则在后台查、先用手上的。
func (s *weather) now(ctx context.Context, wait bool) (Sky, bool) {
	at := s.o.Store.Get().Weather
	if at.Place == "" {
		return Sky{}, false
	}
	s.mu.Lock()
	if s.at != at {
		s.at, s.got, s.next, s.busy = at, time.Time{}, time.Time{}, false
	}
	due := !s.busy && time.Now().After(s.next)
	if due {
		s.busy = true
	}
	s.mu.Unlock()
	if due {
		load := func(ctx context.Context) {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			sky, err := fetchSky(ctx, at)
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.at != at {
				return // 查的时候换了地方
			}
			s.busy = false
			if err != nil {
				log.Printf("查天气：%v", err)
				s.next = time.Now().Add(weatherRetry)
				return
			}
			s.sky, s.got, s.next = sky, time.Now(), time.Now().Add(weatherKeep)
		}
		if wait {
			load(context.WithoutCancel(ctx))
		} else {
			go load(context.WithoutCancel(ctx))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sky, s.at == at && !s.got.IsZero() && time.Since(s.got) < weatherStale
}

func (s *weather) get(w http.ResponseWriter, r *http.Request) {
	place := s.o.Store.Get().Weather.Place
	if place == "" {
		writeJSON(w, http.StatusOK, map[string]any{"state": "off"})
		return
	}
	sky, ok := s.now(r.Context(), true)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"state": "unknown", "place": place})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"state": "ok", "place": place, "sky": sky})
}

// places 按名字找地方，给设置页挑。
func (s *weather) places(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || utf8.RuneCountInString(q) > 100 {
		writeErr(w, http.StatusBadRequest, "bad_query", "搜索词不能为空，也不能超过 100 个字。")
		return
	}
	lang := r.URL.Query().Get("lang")
	if !langRe.MatchString(lang) {
		lang = "en"
	}
	lang, _, _ = strings.Cut(lang, "-")
	var out struct {
		Results []struct {
			Name    string  `json:"name"`
			Admin   string  `json:"admin1"`
			Country string  `json:"country"`
			Lat     float64 `json:"latitude"`
			Lon     float64 `json:"longitude"`
		} `json:"results"`
	}
	if err := openMeteo(r.Context(), geocodeAPI, url.Values{"name": {q}, "count": {"8"}, "language": {strings.ToLower(lang)}, "format": {"json"}}, &out); err != nil {
		writeErr(w, http.StatusBadGateway, "weather_unreachable", err.Error()+"。")
		return
	}
	type place struct {
		Name string  `json:"name"`
		Area string  `json:"area"`
		Lat  float64 `json:"lat"`
		Lon  float64 `json:"lon"`
	}
	list := []place{}
	for _, x := range out.Results {
		area := x.Country
		if x.Admin != "" && x.Admin != x.Name {
			area = x.Admin + " · " + x.Country
		}
		list = append(list, place{clip(x.Name, 60), clip(area, 80), x.Lat, x.Lon})
	}
	writeJSON(w, http.StatusOK, map[string]any{"places": list})
}

// set 保存看哪里的天气；地名为空就是不看了。
func (s *weather) set(w http.ResponseWriter, r *http.Request) {
	var in store.Weather
	if !readJSON(w, r, &in) {
		return
	}
	in.Place = clean(in.Place, 60)
	if in.Place == "" {
		in = store.Weather{}
	}
	if !(math.Abs(in.Lat) <= 90) || !(math.Abs(in.Lon) <= 180) {
		writeErr(w, http.StatusBadRequest, "bad_request", "没有这一项。")
		return
	}
	in.Lat, in.Lon = math.Round(in.Lat*100)/100, math.Round(in.Lon*100)/100
	if err := s.o.Store.Update(func(st *store.State) { st.Weather = in }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	s.get(w, r)
}

// words 是写给小葵看的一句天气。不写地名：她用的模型不需要知道你在哪。
func (s Sky) words() string {
	kind := map[string]string{"clear": "是晴天", "cloudy": "多云", "fog": "有雾", "rain": "在下雨", "snow": "在下雪", "thunder": "在打雷下雨"}[s.Kind]
	if s.Kind == "clear" && !s.Day {
		kind = "天很晴，看得见夜空"
	}
	out := fmt.Sprintf("外面%s，%.0f 度，今天 %.0f 到 %.0f 度", kind, s.Temp, s.Low, s.High)
	if s.Kind != "rain" && s.Kind != "thunder" && s.Kind != "snow" && s.Rain >= 60 {
		out += "，晚些时候多半会下雨"
	}
	if s.Wind >= 39 {
		out += "，风很大"
	}
	return out + "。天气是你从窗外看到的，聊到相关的再提，别特意报。"
}
