package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

func TestAlarms(t *testing.T) {
	calm := map[string]int{}
	m := newAlarms(Options{}, nil)
	m.calm = func(k string) { calm[k]++ }
	conf := store.Alerts{Offline: true, Disk: 90, Mem: 95, Traffic: 90}
	now := time.Unix(1700000000, 0)
	host := func(up bool, disk, mem, used float64) []hostower.Host {
		return []hostower.Host{{Name: "web-1", Up: up, Known: up, Mem: mem, TrafficUsed: used, TrafficLimit: 100, Disks: []hostower.Disk{{Mount: "/", Used: 20}, {Mount: "/data", Used: disk}}}}
	}
	ids := func() string {
		s := []string{}
		for _, it := range m.items() {
			s = append(s, it.What)
		}
		return strings.Join(s, ",")
	}
	step := func(h []hostower.Host, want string) {
		t.Helper()
		m.look(h, conf, now)
		if got := ids(); got != want {
			t.Fatalf("告警应该是 %q，得到 %q", want, got)
		}
	}
	step(host(true, 50, 50, 10), "")
	step(host(true, 91, 50, 10), "disk") // 磁盘一次就提醒
	if it := m.items()[0]; it.Title != "web-1" || it.Value != 91 || it.Link != "/hosts" {
		t.Fatalf("内容不对：%+v", it)
	}
	step(host(true, 88, 50, 10), "disk") // 刚降到线下面一点，还不算好
	step(host(false, 0, 0, 0), "disk")   // 一次看不到不算离线；磁盘的先留着
	step(host(false, 0, 0, 0), "disk,offline")
	step(host(true, 80, 50, 95), "traffic")
	if calm["host:web-1:disk"] == 0 || calm["host:web-1:offline"] == 0 {
		t.Fatalf("恢复了要说一声：%v", calm)
	}
	for range 4 {
		step(host(true, 80, 97, 10), "") // 内存要连着高一阵
	}
	step(host(true, 80, 97, 10), "mem")
	conf.Mem = 0
	step(host(true, 80, 97, 10), "") // 关掉就没了

	// 有别名的写别名；改别名不换编号、不改时间，所以不会再提醒一次，离线时也跟着变
	named := func(h []hostower.Host, alias string) []hostower.Host {
		h[0].Alias = alias
		return h
	}
	step(named(host(true, 91, 50, 10), "官网"), "disk")
	was := m.items()[0]
	if was.Title != "官网" || was.ID != "host:web-1:disk" {
		t.Fatalf("告警里要写别名、按真名认：%+v", was)
	}
	now = now.Add(time.Minute)
	step(named(host(false, 0, 0, 0), "主站"), "disk")
	if it := m.items()[0]; it.Title != "主站" || it.ID != was.ID || it.At != was.At {
		t.Fatalf("改了别名：%+v，原来是 %+v", it, was)
	}
	step(host(true, 91, 50, 10), "disk")
	if it := m.items()[0]; it.Title != "web-1" || it.At != was.At {
		t.Fatalf("去掉别名要回到真名：%+v", it)
	}
}

func TestAlertSettings(t *testing.T) {
	h := newHarness(t)
	if got := h.do("GET", "/api/v1/settings/alerts", "").Body.String(); !strings.Contains(got, `"disk":90`) || !strings.Contains(got, `"ready":false`) {
		t.Fatalf("默认的告警设置不对：%s", got)
	}
	if rec := h.do("PUT", "/api/v1/settings/alerts", `{"offline":true,"disk":20}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("太低的线应该被拒绝，得到 %d", rec.Code)
	}
	if rec := h.do("PUT", "/api/v1/settings/alerts", `{"offline":false,"disk":80,"mem":0,"traffic":0}`); rec.Code != http.StatusOK || h.st.Get().Alerts.Disk != 80 {
		t.Fatalf("保存告警设置：%d %s", rec.Code, rec.Body)
	}
}

func TestDismiss(t *testing.T) {
	h := newHarness(t)
	for _, id := range []string{"approval:1", "agent:1", "login:1", "", "x"} {
		b, _ := json.Marshal(map[string]string{"what": "one", "id": id})
		if rec := h.do("POST", "/api/v1/inbox/read", string(b)); rec.Code != http.StatusBadRequest {
			t.Errorf("%q 不能当没看见，得到 %d", id, rec.Code)
		}
	}
	if rec := h.do("POST", "/api/v1/inbox/read", `{"what":"one","id":"host:web-1:disk"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("知道了：%d %s", rec.Code, rec.Body)
	}
	n, err := store.OpenNews(h.dir)
	if err != nil || !n.Dismissed("host:web-1:disk") {
		t.Fatalf("要记下来：%v", err)
	}
	n.Recall("host:web-1:disk")
	if n.Dismissed("host:web-1:disk") {
		t.Fatal("好了以后要收回")
	}
}

func TestHistory(t *testing.T) {
	dir := t.TempDir()
	hs, err := store.OpenHistory(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := &footprints{h: hs, last: map[string]footstep{}}
	now := time.Now()
	day := now.Format("2006-01-02")
	at := func(kind string, sec int, pos float64, done bool) {
		f.step(kind, "/a", "甲", "p", day, pos, done, now.Add(time.Duration(sec)*time.Second))
	}
	at("video", 0, 0, false)
	at("video", 10, 10, false)
	at("video", 20, 10, false)    // 没动：暂停着
	at("video", 30, 20, false)    // 又动了
	at("video", 300, 500, false)  // 隔太久，不算
	at("video", 310, 510, true)   // 看完了
	at("novel", 0, 0.1, false)    // 看书
	at("novel", 200, 0.2, false)  // 一页看三分多钟也算
	at("novel", 1000, 0.3, false) // 放下了
	days, works, _ := hs.View()
	if days[day].Video != 30 || days[day].Novel != 200 {
		t.Fatalf("时长不对：%+v", days[day])
	}
	if len(works) != 2 || works[1].Kind != "video" || works[1].Done == 0 || works[1].Secs != 30 {
		t.Fatalf("作品不对：%+v", works)
	}
	if err := hs.Pause(true); err != nil {
		t.Fatal(err)
	}
	at("novel", 1100, 0.4, false)
	again, err := store.OpenHistory(dir)
	if err != nil {
		t.Fatal(err)
	}
	days, _, paused := again.View()
	if !paused || days[day].Novel != 200 {
		t.Fatalf("停下以后不能再记：%v %+v", paused, days)
	}
	again.Forget("video", "/a", "甲")
	if _, w, _ := again.View(); len(w) != 1 {
		t.Fatalf("去掉一部：%+v", w)
	}
	for in, want := range map[string]string{day: day, "2001-01-01": day, "../../x": day, "": day} {
		if got := viewerDay(in, now); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
}

func TestHistoryAPI(t *testing.T) {
	h, _, _ := showHarness(t)
	for _, p := range []string{"10", "20"} {
		if rec := h.do("PUT", "/api/v1/progress", `{"kind":"video","dir":"/视频","name":"深海","part":"第10集.mp4","pos":`+p+`,"total":20,"whole":true,"day":"`+time.Now().Format("2006-01-02")+`"}`); rec.Code != 200 {
			t.Fatalf("保存进度：%d %s", rec.Code, rec.Body)
		}
	}
	got := h.do("GET", "/api/v1/history", "").Body.String()
	if !strings.Contains(got, `"title":"深海"`) || !strings.Contains(got, `"done":1`) || !strings.Contains(got, `"cover":"/api/v1/cover?`) {
		t.Fatalf("足迹不对：%s", got)
	}
	if rec := h.do("POST", "/api/v1/history", `{"do":"nope"}`); rec.Code != 400 {
		t.Fatalf("不认识的操作：%d", rec.Code)
	}
	if got := h.do("POST", "/api/v1/history", `{"do":"clear"}`).Body.String(); !strings.Contains(got, `"works":[]`) {
		t.Fatalf("清空：%s", got)
	}
}

func TestJumpAndRandom(t *testing.T) {
	h, _, _ := showHarness(t)
	h.st.Update(func(st *store.State) {}) // 只是确认能写
	got := h.do("GET", "/api/v1/jump?q=%E6%B7%B1", "").Body.String()
	if !strings.Contains(got, `"title":"深海"`) || strings.Contains(got, "单行本") {
		t.Fatalf("快速打开不对：%s", got)
	}
	if got := h.do("GET", "/api/v1/jump?q=", "").Body.String(); !strings.Contains(got, `"items":[]`) {
		t.Fatalf("空的不找：%s", got)
	}
	type pick struct {
		Item  *Item
		Fresh bool
	}
	ask := func(q string) (p pick) {
		json.Unmarshal(h.do("GET", "/api/v1/random"+q, "").Body.Bytes(), &p)
		return p
	}
	if p := ask("?kind=video"); p.Item == nil || p.Item.Title != "深海" || !p.Fresh {
		t.Fatalf("随便挑一部：%+v", p)
	}
	if p := ask("?not=video/%E6%B7%B1%E6%B5%B7"); p.Item == nil || p.Item.Title != "单行本" {
		t.Fatalf("换一个：%+v", p.Item)
	}
	h.do("PUT", "/api/v1/progress", `{"kind":"video","dir":"/视频","name":"深海","part":"第1集.mp4","pos":5,"total":20}`)
	for range 8 {
		if p := ask(""); p.Item.Title != "单行本" {
			t.Fatalf("看过的不该先挑：%+v", p.Item)
		}
	}
	if p := ask("?not=novel/%E5%8D%95%E8%A1%8C%E6%9C%AC.txt&not=comic/%E5%8D%95%E8%A1%8C%E6%9C%AC.cbz"); p.Item != nil && !p.Fresh {
		t.Fatalf("没看过的挑完一轮，不该改挑看过的：%+v", p)
	}
	if p := ask("?kind=video"); p.Item == nil || p.Fresh {
		t.Fatalf("都看过了也要给一部，并说明白：%+v", p)
	}
	if rec := h.do("GET", "/api/v1/random?kind=x", ""); rec.Code != 400 {
		t.Fatalf("类型不对：%d", rec.Code)
	}
}

func TestRankAndAround(t *testing.T) {
	list := best([]string{"abcd web", "web-1", "my-web", "nope", "xweb"}, "web", func(s string) string { return s })
	if strings.Join(list, "|") != "web-1|abcd web|my-web|xweb" {
		t.Fatalf("排序不对：%v", list)
	}
	long := strings.Repeat("前", 60) + "重启 Nginx\n以后" + strings.Repeat("后", 60)
	if s := around(long, "nginx"); !strings.HasPrefix(s, "…") || !strings.HasSuffix(s, "…") || !strings.Contains(s, "重启 Nginx 以后") {
		t.Fatalf("摘的不对：%s", s)
	}
	if around("abc", "z") != "" || around("abc", "abcd") != "" {
		t.Fatal("没有就是空")
	}
}

func TestChatSearch(t *testing.T) {
	h := newHarness(t)
	c := mustChats(t, h.dir)
	ch := store.Chat{ID: "c_1", Agent: "hermes", Title: "清理日志", Updated: 6, Messages: []store.Message{
		{Role: "user", Text: "把 /var/log 里的旧日志删掉", At: 5}, {Role: "assistant", Text: "删了 3 个旧日志", At: 6}}}
	if err := c.Put(ch); err != nil {
		t.Fatal(err)
	}
	x := newChat(Options{Store: h.st, Chats: c})
	ask := func(q string) string {
		rec := httptest.NewRecorder()
		x.find(rec, httptest.NewRequest("GET", "/api/v1/chats/search?q="+q, nil))
		return rec.Body.String()
	}
	if got := ask("%E6%97%A7%E6%97%A5%E5%BF%97"); !strings.Contains(got, `"n":2`) || !strings.Contains(got, `"role":"assistant"`) {
		t.Fatalf("会话搜索不对：%s", got)
	}
	if got := ask("%E6%B8%85%E7%90%86"); !strings.Contains(got, `"n":0`) || !strings.Contains(got, ch.ID) {
		t.Fatalf("标题对上也要列出来：%s", got)
	}
	if got := ask("zzz"); !strings.Contains(got, `"chats":[]`) {
		t.Fatalf("没有就是空：%s", got)
	}
}

func TestClearStore(t *testing.T) {
	h := newHarness(t)
	covers := filepath.Join(h.dir, "covers")
	os.MkdirAll(covers, 0o700)
	os.WriteFile(filepath.Join(covers, "a.jpg"), make([]byte, 100), 0o600)
	if got := h.do("POST", "/api/v1/storage/clear", `{"what":"covers"}`).Body.String(); !strings.Contains(got, `"freed":100`) {
		t.Fatalf("清封面：%s", got)
	}
	if rec := h.do("POST", "/api/v1/storage/clear", `{"what":"config"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("别的不能清，得到 %d", rec.Code)
	}
	dir := t.TempDir()
	rx := newRemuxer(RemuxOptions{Dir: dir})
	for _, n := range []string{"aaaa.mp4", "bbbb.mp4", "bbbb.mp4.part", "cccc.jpg"} {
		os.WriteFile(filepath.Join(dir, n), make([]byte, 10), 0o600)
	}
	rx.jobs["bbbb"] = &remuxJob{ID: "bbbb", State: "running"}
	rx.jobs["aaaa"] = &remuxJob{ID: "aaaa", State: "done"}
	if n := rx.clear(); n != 20 || rx.jobs["aaaa"] != nil || rx.jobs["bbbb"] == nil {
		t.Fatalf("正在转的不能动：%d %v", n, rx.jobs)
	}
	if _, err := os.Stat(filepath.Join(dir, "bbbb.mp4.part")); err != nil {
		t.Fatal("正在转的不能动")
	}
}

func TestManifest(t *testing.T) {
	for in, want := range map[string]string{"de-DE,de;q=0.9,en;q=0.5": "de", "zh-HK": "zh-TW", "zh-Hant-TW": "zh-TW", "zh-CN,zh": "zh", "pt-BR, ja;q=0.8": "ja", "": "en", "xx": "en"} {
		if got := headerLang(in); got != want {
			t.Errorf("%q → %q，应该是 %q", in, got, want)
		}
	}
	for lang, words := range shortcutText {
		for _, w := range words {
			if w == "" {
				t.Errorf("%s 少了一个快捷入口的名字", lang)
			}
		}
	}
	root := fstest.MapFS{"manifest.webmanifest": {Data: []byte(`{"name":"Aleph"}`)}, "坏的": {Data: []byte("x")}}
	req := httptest.NewRequest("GET", "/manifest.webmanifest", nil)
	req.Header.Set("Accept-Language", "fr")
	rec := httptest.NewRecorder()
	if !manifest(rec, req, root, "manifest.webmanifest", true) || !strings.Contains(rec.Body.String(), `"name":"Aleph"`) || !strings.Contains(rec.Body.String(), "Rechercher") {
		t.Fatalf("清单不对：%s", rec.Body)
	}
	if rec = httptest.NewRecorder(); !strings.Contains(manifestText(rec, req, root, true), `"/hosts"`) || strings.Contains(manifestText(httptest.NewRecorder(), req, root, false), `"/hosts"`) {
		t.Fatal("主机收起来时快捷入口里不该有它")
	}
	if manifest(httptest.NewRecorder(), req, root, "坏的", true) || manifest(httptest.NewRecorder(), req, root, "没有", true) {
		t.Fatal("读不出来时应该原样发送")
	}
}

// 没网时看的进度，连上以后带着当时的时间补报：不能盖掉之后在别的设备上看的。
func TestLateProgress(t *testing.T) {
	h, _, _ := showHarness(t)
	now := time.Now().Unix()
	put := func(pos int, at int64) {
		t.Helper()
		if rec := h.do("PUT", "/api/v1/progress", fmt.Sprintf(`{"kind":"video","dir":"/视频","name":"深海","part":"第10集.mp4","pos":%d,"total":100,"at":%d}`, pos, at)); rec.Code != 200 {
			t.Fatalf("保存进度：%d %s", rec.Code, rec.Body)
		}
	}
	want := func(pos float64, updated int64) {
		t.Helper()
		p := h.st.Get().Progress
		if len(p) != 1 || p[0].Pos != pos || (updated > 0 && p[0].Updated != updated) {
			t.Fatalf("应该停在 %v（%d）：%+v", pos, updated, p)
		}
	}
	put(10, now-600)
	want(10, now-600)
	put(5, now-900) // 更早看的，不算
	want(10, now-600)
	put(20, now-300)
	want(20, now-300)
	put(30, 0)
	put(40, now-60)
	want(30, 0)
	put(50, now+9000) // 时钟不准，当成现在
	if p := h.st.Get().Progress[0]; p.Pos != 50 || p.Updated > time.Now().Unix() {
		t.Fatalf("不该记成将来：%+v", p)
	}
}

func TestLateProgressOrder(t *testing.T) {
	h, _, _ := showHarness(t)
	now := time.Now().Unix()
	put := func(name string, at int64) {
		t.Helper()
		if rec := h.do("PUT", "/api/v1/progress", fmt.Sprintf(`{"kind":"video","dir":"/视频","name":%q,"pos":10,"total":100,"at":%d}`, name, at)); rec.Code != 200 {
			t.Fatalf("保存进度：%d %s", rec.Code, rec.Body)
		}
	}
	put("甲", now-3600)
	put("乙", 0)
	put("丙", now-3*86400) // 三天前断网时看的，不能排到今天看的前面
	put("丁", now-1800)
	got := ""
	for _, p := range h.st.Get().Progress {
		got += p.Name
	}
	if got != "乙丁甲丙" {
		t.Fatalf("应该按看的时间排：%s", got)
	}
	var v struct{ Works []struct{ Title string } }
	json.Unmarshal(h.do("GET", "/api/v1/history", "").Body.Bytes(), &v)
	got = ""
	for _, x := range v.Works {
		got += x.Title
	}
	if got != "乙丁甲丙" {
		t.Fatalf("足迹也按看的时间排：%s", got)
	}
}

// Hostower 不回应的时候，快速打开不能跟着等。
func TestJumpNotBlockedByHostower(t *testing.T) {
	h, _, _ := showHarness(t)
	asked, free := make(chan struct{}, 9), make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-free
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(free) })
	h.st.Update(func(st *store.State) { st.Hosts, st.Hostower = true, store.Hostower{URL: slow.URL, MetricsToken: "x"} })
	go h.do("GET", "/api/v1/hosts", "")
	<-asked
	done := make(chan int, 1)
	go func() { done <- h.do("GET", "/api/v1/jump?q=%E6%B7%B1", "").Code }()
	select {
	case code := <-done:
		if code != 200 {
			t.Fatalf("快速打开：%d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("快速打开在等 Hostower")
	}
}

// 主机收起来：连接还留着，但启动信息、快捷入口、快速打开里都没有它，后台也不再去问 Hostower；放出来又和原来一样。
func TestHostsHidden(t *testing.T) {
	h := newHarness(t)
	shown := func() bool {
		return strings.Contains(h.do("GET", "/api/v1/boot", "").Body.String(), `"hosts":true`)
	}
	if shown() {
		t.Fatal("新装的、没连 Hostower 的默认不显示主机")
	}
	var calls atomic.Int32
	chat := `{"id":"ch-1","title":"重启","waiting":[{"id":"r1","level":"L1"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/metrics" {
			io.WriteString(w, "hostower_host_up{host=\"web-1\"} 1\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/chatlink/v1/chats/ch-1" {
			io.WriteString(w, chat)
			return
		}
		io.WriteString(w, `{"chats":[{"id":"ch-1","title":"重启","waiting":true}]}`)
	}))
	t.Cleanup(srv.Close)
	verifyNow(h)
	if rec := h.do("PUT", "/api/v1/settings/hostower", `{"url":"`+srv.URL+`","metrics_token":"m","chat_token":"p"}`); rec.Code != http.StatusOK {
		t.Fatalf("连接 Hostower：%d %s", rec.Code, rec.Body)
	}
	if !shown() {
		t.Fatal("连上以后要显示主机")
	}
	h.do("GET", "/api/v1/hosts", "")
	names := func() string { return h.do("GET", "/api/v1/jump?q=web", "").Body.String() }
	inbox := func() string { return h.do("GET", "/api/v1/inbox", "").Body.String() }
	if !strings.Contains(names(), "web-1") || !strings.Contains(inbox(), `"approval"`) {
		t.Fatalf("显示的时候都该有：%s %s", names(), inbox())
	}

	if rec := h.do("PUT", "/api/v1/settings/hosts", `{"on":false}`); rec.Code != http.StatusOK || shown() {
		t.Fatalf("收不起来：%d %s", rec.Code, rec.Body)
	}
	before := calls.Load()
	if strings.Contains(names(), "web-1") || strings.Contains(inbox(), `"approval"`) || h.st.Watched().URL != "" {
		t.Fatalf("收起来以后不该再提：%s %s", names(), inbox())
	}
	h.do("GET", "/api/v1/diagnostics", "")
	if calls.Load() != before {
		t.Fatal("收起来以后还在问 Hostower")
	}
	if h.st.Hostower().ChatToken != "p" {
		t.Fatal("连接要留着")
	}
	h.do("PUT", "/api/v1/settings/hosts", `{"on":true}`)
	if !strings.Contains(names(), "web-1") || !strings.Contains(inbox(), `"approval"`) {
		t.Fatal("放出来以后要和原来一样")
	}
}

// 部署时用 -no-hosts 禁用：开关打不开、填对的令牌也连不上、恢复带着令牌的备份也带不进来，一次都不去问 Hostower。
func TestHostsDisabled(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, "hostower_host_up{host=\"web-1\"} 1\n")
	}))
	t.Cleanup(srv.Close)
	conn := `{"url":"` + srv.URL + `","metrics_token":"m"}`

	// 另一个连着 Hostower 的 Aleph 导出的备份
	full := newHarness(t)
	verifyNow(full)
	if rec := full.do("PUT", "/api/v1/settings/hostower", conn); rec.Code != http.StatusOK {
		t.Fatalf("连接 Hostower：%d %s", rec.Code, rec.Body)
	}
	full.st.SetHermes(store.Hermes{URL: "https://hermes.example.com", Key: "k", Host: "web-1"})
	file := full.do("POST", "/api/v1/backup/export", `{"password":"`+backupPw+`"}`).Body.Bytes()

	h := newHarness(t)
	verifyNow(h)
	h.st.Update(func(st *store.State) { // 禁用之前就连着的也一样不能用
		st.Hosts, st.Hostower = true, store.Hostower{URL: srv.URL, MetricsToken: "mine", ChatToken: "p"}
	})
	h.st.DisableHosts()
	before := calls.Load()
	for _, x := range [][2]string{{"/api/v1/settings/hosts", `{"on":true}`}, {"/api/v1/settings/hostower", conn}} {
		if rec := h.do("PUT", x[0], x[1]); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "hosts_disabled") {
			t.Fatalf("%s 应该被拒绝：%d %s", x[0], rec.Code, rec.Body)
		}
	}
	var in struct{ ID string }
	json.Unmarshal(h.postForm("/api/v1/backup/inspect", map[string]string{"password": backupPw}, file).Body.Bytes(), &in)
	if rec := h.do("POST", "/api/v1/backup/restore", `{"id":"`+in.ID+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("恢复：%d %s", rec.Code, rec.Body)
	}
	if c := h.st.Hermes(); c.URL == "" || c.Host != "" {
		t.Fatalf("Hermes 的连接要带进来，在哪台主机上不带：%+v", c)
	}
	boot := h.do("GET", "/api/v1/boot", "").Body.String()
	if !strings.Contains(boot, `"hosts":false`) || !strings.Contains(boot, `"no_hosts":true`) || !strings.Contains(boot, `"hostower":false`) {
		t.Fatalf("启动信息不对：%s", boot)
	}
	for _, p := range []string{"/api/v1/hosts", "/api/v1/hosts/tasks", "/api/v1/inbox", "/api/v1/diagnostics", "/api/v1/settings/hostower", "/api/v1/jump?q=web"} {
		if got := h.do("GET", p, "").Body.String(); strings.Contains(got, "web-1") || strings.Contains(got, srv.URL) {
			t.Errorf("%s 里不该有主机的东西：%s", p, got)
		}
	}
	if calls.Load() != before {
		t.Fatalf("禁用以后还去问了 Hostower %d 次", calls.Load()-before)
	}
	again, err := store.Open(h.dir, "") // 去掉参数再启动：原来的连接还在，备份里的没有带进来
	if err != nil || again.Hostower().MetricsToken != "mine" || !again.Get().Hosts {
		t.Fatalf("原来的连接应该留着：%v", err)
	}
}

func manifestText(rec *httptest.ResponseRecorder, req *http.Request, root fstest.MapFS, hosts bool) string {
	manifest(rec, req, root, "manifest.webmanifest", hosts)
	return rec.Body.String()
}
