package server

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

// 主机告警：每分钟看一次 Hostower 的指标（只读，不留审计），离线、磁盘快满、内存一直很高、流量快用完就放进铃铛、推一条通知。
// 恢复正常后自己消失；降到线下面一点才算恢复，免得在线上来回跳时一遍遍提醒。

const (
	alertEvery = time.Minute
	alertDown  = 2 // 连着几次看不到才算离线：重启、网络抖一下不提醒
	alertMem   = 5 // 内存连着几次超过才提醒
	alertSlack = 3 // 降到线下面几个百分点才算恢复
)

type alarm struct {
	host, what string // host 是真名：认是不是同一个告警只看它，改了别名不会再提醒一次
	value      int    // 百分比；离线时是 0
	hits       int
	since      int64 // 0 表示还没到该提醒的时候
}

type alarms struct {
	o  Options
	hw *ho
	mu sync.Mutex
	m  map[string]*alarm
	// shown 是上次看的时候各台主机给人看的名字（有别名就是别名），按真名查
	shown map[string]string
	// calm 在一个告警恢复时叫一声，去掉“知道了”的标记，下次再出事照样提醒
	calm func(key string)
}

func newAlarms(o Options, hw *ho) *alarms {
	return &alarms{o: o, hw: hw, m: map[string]*alarm{}}
}

func (m *alarms) loop(ctx context.Context) {
	t := time.NewTicker(alertEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		st := m.o.Store.Get()
		if m.o.Store.Watched().MetricsToken == "" || st.Alerts == (store.Alerts{}) {
			m.mu.Lock()
			clear(m.m)
			m.mu.Unlock()
			continue
		}
		if hosts, _, err := m.hw.metrics(ctx); err == nil { // 读不到时不知道情况，保持原样
			m.look(hosts, st.Alerts, time.Now())
		}
	}
}

// look 按现在的指标更新告警。
func (m *alarms) look(hosts []hostower.Host, c store.Alerts, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.shown = map[string]string{}
	keep := map[string]bool{}
	fine := func(host, what string) {
		if m.calm != nil {
			m.calm("host:" + host + ":" + what)
		}
	}
	see := func(host, what string, value float64, limit, need int) {
		key := host + "\x00" + what
		a := m.m[key]
		over := limit > 0 && value >= float64(limit)
		if a != nil && a.since > 0 && limit > 0 && value >= float64(limit-alertSlack) {
			over = true
		}
		if !over {
			fine(host, what)
			return
		}
		if a == nil {
			a = &alarm{host: host, what: what}
			m.m[key] = a
		}
		keep[key] = true
		a.hits++
		a.value = int(math.Floor(value))
		if a.since == 0 && a.hits >= need {
			a.since = now.Unix()
		}
	}
	for _, h := range hosts {
		m.shown[h.Name] = h.Shown()
		if !h.Up {
			if c.Offline {
				see(h.Name, "offline", 100, 1, alertDown)
			}
			// 离线时别的指标是旧的：原来有的告警留着，等它回来再看
			for key := range m.m {
				if strings.HasPrefix(key, h.Name+"\x00") && !strings.HasSuffix(key, "\x00offline") {
					keep[key] = true
				}
			}
			continue
		}
		fine(h.Name, "offline")
		if !h.Known {
			continue
		}
		disk := 0.0
		for _, d := range h.Disks {
			disk = max(disk, d.Used)
		}
		see(h.Name, "disk", disk, c.Disk, 1)
		see(h.Name, "mem", h.Mem, c.Mem, alertMem)
		if h.TrafficLimit > 0 {
			see(h.Name, "traffic", h.TrafficUsed/h.TrafficLimit*100, c.Traffic, 1)
		}
	}
	for key, a := range m.m {
		if !keep[key] {
			delete(m.m, key)
			fine(a.host, a.what)
		}
	}
}

func (m *alarms) items() []InboxItem {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []InboxItem{}
	for _, a := range m.m {
		if a.since > 0 {
			out = append(out, InboxItem{ID: "host:" + a.host + ":" + a.what, Kind: "host", Title: m.shown[a.host], What: a.what, Value: a.value, At: a.since, Link: "/hosts"})
		}
	}
	slices.SortFunc(out, func(x, y InboxItem) int { return strings.Compare(x.ID, y.ID) })
	return out
}

func (m *alarms) get(w http.ResponseWriter, r *http.Request) {
	st := m.o.Store.Get()
	writeJSON(w, http.StatusOK, map[string]any{"alerts": st.Alerts, "ready": st.Hostower.URL != "" && st.Hostower.MetricsToken != "" || m.hw.demo()})
}

func (m *alarms) set(w http.ResponseWriter, r *http.Request) {
	var in store.Alerts
	if !readJSON(w, r, &in) {
		return
	}
	ok := func(n int) bool { return n == 0 || n >= 50 && n <= 99 }
	if !ok(in.Disk) || !ok(in.Mem) || !ok(in.Traffic) {
		writeErr(w, http.StatusBadRequest, "bad_request", "提醒的线要在 50% 到 99% 之间。")
		return
	}
	if err := m.o.Store.Update(func(s *store.State) { s.Alerts = in }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	m.get(w, r)
}
