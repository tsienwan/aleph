// Package memory 是小葵的记忆：她和你之间的点点滴滴。
//
// 几条规矩：
//   - 发生过什么由程序记（一起看过哪部、看完没有），模型只负责从你说的话里挑候选，挑出来的要对得上你的原话；
//   - 会淡忘：不重要的过几天就模糊、再过一阵就没了；只有你再次提到才会加深，她自己念叨不算；
//   - 珍藏是一个标记，只有你说“记住”、你手动标的、和极少数“第一次”才有，永远留着；
//   - 说法变了就把旧的标成“以前”，不当成现在；
//   - 作品里聊过的话带着“哪一集、放到哪”，没看到那里之前绝不给她，免得剧透；
//   - 不记密码、密钥、地址、电话这些，不管是谁说的。
package memory

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Kind 是一条记忆的类别。
const (
	Name    = "name"    // 怎么称呼你
	Like    = "like"    // 喜欢
	Dislike = "dislike" // 不喜欢
	Recent  = "recent"  // 最近在忙的事
	Habit   = "habit"   // 习惯、相处方式（比如“看片时安静点”）
	Diary   = "diary"   // 那天聊了什么
	Thought = "thought" // 对某部作品说过的话
	Moment  = "moment"  // 值得记住的时刻
)

var kinds = []string{Name, Like, Dislike, Recent, Habit, Diary, Thought, Moment}

// 每个重要度多少天淡一半；5 不会淡
var half = [6]float64{0, 3, 14, 60, 365, math.Inf(1)}

const (
	maxItems = 1200
	maxWorks = 400
	maxText  = 120
	day      = 24 * time.Hour
)

// Item 是一条记忆。
type Item struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"`
	Text     string  `json:"text"`
	Code     string  `json:"code,omitempty"`   // 程序记的时刻：first_met、first_done；界面按它写文字
	Source   string  `json:"source"`           // said（你说“记住”）、auto（从聊天里整理的）、hand（你在设置里写的）、event（程序记的）
	Weight   int     `json:"weight"`           // 重要度 1–5
	Pinned   bool    `json:"pinned,omitempty"` // 珍藏
	Quiet    bool    `json:"quiet,omitempty"`  // 记着，但别主动提
	Strength float64 `json:"strength"`         // Touched 那一刻有多清楚
	Created  int64   `json:"created"`
	Touched  int64   `json:"touched"`         // 你上次提到它
	Until    int64   `json:"until,omitempty"` // 从这时起不再是现状（以前是这样）
	Work     string  `json:"work,omitempty"`  // 属于哪部作品
	Title    string  `json:"title,omitempty"`
	Part     string  `json:"part,omitempty"`
	Pos      float64 `json:"pos,omitempty"`
}

// Work 是一起看过的一部作品。只在她陪着的时候、确实看了一会儿才记。
type Work struct {
	Key   string  `json:"key"`
	Kind  string  `json:"kind"`
	Title string  `json:"title"`
	First int64   `json:"first"`
	Last  int64   `json:"last"`
	Secs  float64 `json:"secs"`           // 一起看了多久
	Part  string  `json:"part,omitempty"` // 上次看到哪
	Done  []int64 `json:"done,omitempty"` // 每次看完的时间
}

// State 是全部记忆。
type State struct {
	Version int    `json:"version"`
	Paused  bool   `json:"paused"`
	Met     int64  `json:"met"`  // 第一次聊天
	Last    int64  `json:"last"` // 上次聊天
	Days    int    `json:"days"` // 有多少天说过话
	LastDay string `json:"last_day"`
	Items   []Item `json:"items"`
	Works   []Work `json:"works"`
}

var migrations = []func(raw map[string]any){}

// Version 是现在的格式版本。
var Version = len(migrations) + 1

// Book 是打开的记忆。可以并发使用。save 把内容写到盘上（加密由外面做）。
type Book struct {
	mu    sync.Mutex
	s     State
	save  func([]byte) error
	now   func() time.Time
	seen  map[string]*seen // 正在看的作品，算一起看了多久
	dirty bool
	wrote time.Time
}

type seen struct {
	part string
	pos  float64
	at   time.Time
	secs float64 // 这一集里真正看过的
}

// Open 用读出来的内容打开；b 是空的表示还没有。
func Open(b []byte, save func([]byte) error) (*Book, error) {
	k := &Book{s: State{Version: Version}, save: save, now: time.Now, seen: map[string]*seen{}}
	if len(b) > 0 {
		s, err := parse(b)
		if err != nil {
			return nil, err
		}
		k.s = s
	}
	return k, nil
}

func parse(b []byte) (s State, err error) {
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return s, err
	}
	v, _ := raw["version"].(float64)
	if int(v) < 1 || int(v) > Version {
		return s, errVersion
	}
	for i := int(v); i < Version; i++ {
		migrations[i-1](raw)
	}
	raw["version"] = Version
	b, _ = json.Marshal(raw)
	return s, json.Unmarshal(b, &s)
}

// Check 看看备份里的记忆读不读得懂。
func Check(b []byte) error {
	_, err := parse(b)
	return err
}

// Replace 换成备份里的记忆。
func (k *Book) Replace(b []byte) error {
	s, err := parse(b)
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.change(func() error {
		k.s = s
		return nil
	})
}

type strErr string

func (e strErr) Error() string { return string(e) }

const (
	errVersion = strErr("记忆文件的版本这个程序不认识")
	ErrSecret  = strErr("这里面像是有密码、密钥或者联系方式，不记")
	ErrNone    = strErr("没有这条记忆")
	ErrEmpty   = strErr("记忆不能为空，也不能太长")
)

func (k *Book) flush() error {
	b, err := json.Marshal(k.s)
	if err == nil {
		err = k.save(b)
	}
	if err == nil {
		k.dirty, k.wrote = false, k.now()
	}
	return err
}

// change 改一下并写盘；写不下去就当没改过。
func (k *Book) change(fn func() error) error {
	old := clone(k.s)
	if err := fn(); err != nil {
		k.s = old
		return err
	}
	if err := k.flush(); err != nil {
		k.s = old
		return err
	}
	return nil
}

func clone(s State) State {
	s.Items = slices.Clone(s.Items)
	s.Works = slices.Clone(s.Works)
	for i := range s.Works {
		s.Works[i].Done = slices.Clone(s.Works[i].Done)
	}
	return s
}

func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// ---------- 淡忘 ----------

// clear 是现在还记得多清楚：1 是刚记下，越来越小。
func (it Item) clear(now time.Time) float64 {
	if it.Pinned || it.Weight >= 5 {
		return 1
	}
	d := now.Sub(time.Unix(it.Touched, 0)).Hours() / 24
	return it.Strength * math.Pow(2, -math.Max(0, d)/half[max(1, it.Weight)])
}

// Hazy 报告是不是已经有点模糊了。
func (it Item) Hazy(now time.Time) bool { return it.clear(now) < 0.5 }

// sweep 清掉早就忘了的。珍藏和你亲口说“记住”、亲手写的不会自己消失。
func (k *Book) sweep() {
	now := k.now()
	k.s.Items = slices.DeleteFunc(k.s.Items, func(it Item) bool {
		return !it.Pinned && it.Source == "auto" && it.clear(now) < 0.05
	})
	for len(k.s.Items) > maxItems {
		worst, at := 2.0, -1
		for i, it := range k.s.Items {
			if c := it.clear(now); !it.Pinned && it.Source == "auto" && c < worst {
				worst, at = c, i
			}
		}
		if at < 0 {
			return
		}
		k.s.Items = slices.Delete(k.s.Items, at, at+1)
	}
}

// ---------- 记 ----------

// 这些不记，不管是谁说的
var secret = regexp.MustCompile(`(?i)密码|口令|密钥|验证码|身份证|银行卡|门牌|password|passwd|secret|api[ _-]?key|token|bearer |sk-[a-z0-9]|ghp_|https?://|\b\d{1,3}(\.\d{1,3}){3}\b|[\w.+-]+@[\w-]+\.\w|\d{7,}|[A-Za-z0-9+/_-]{24,}`)

func tidy(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)), " ")
	return strings.Trim(s, " 　。，,.;；!！~～\"“”")
}

// put 把一条放进去：和已有的差不多就并在一起、记得更牢；说法反过来了就把旧的标成以前。
func (k *Book) put(it Item) (Item, error) {
	it.Text = tidy(it.Text)
	if it.Text == "" || len([]rune(it.Text)) > maxText || !slices.Contains(kinds, it.Kind) {
		return it, ErrEmpty
	}
	if secret.MatchString(it.Text) {
		return it, ErrSecret
	}
	now := k.now()
	for i := range k.s.Items {
		o := &k.s.Items[i]
		if o.Until > 0 || o.Code != "" || o.Work != it.Work || o.Part != it.Part {
			continue
		}
		sim := like(o.Text, it.Text)
		switch {
		case o.Kind == it.Kind && (sim >= 0.6 || (it.Kind == Name && o.Text == it.Text)):
			// 又说了一次：一天最多加深一次；你亲手改过的文字不动
			if now.Sub(time.Unix(o.Touched, 0)) > day {
				o.Strength = math.Min(1.5, o.clear(now)+0.5)
				o.Touched = now.Unix()
			}
			o.Weight = max(o.Weight, it.Weight)
			o.Pinned = o.Pinned || it.Pinned
			if o.Source == "auto" {
				o.Text, o.Source = it.Text, it.Source
			}
			return *o, nil
		case it.Kind == Name && o.Kind == Name,
			(it.Kind == Like && o.Kind == Dislike || it.Kind == Dislike && o.Kind == Like) && sim >= 0.5:
			if o.Source != "hand" || it.Source != "auto" {
				o.Until = now.Unix()
			}
		}
	}
	it.ID, it.Strength, it.Created, it.Touched = newID(), 1, now.Unix(), now.Unix()
	k.s.Items = append(k.s.Items, it)
	k.sweep()
	return it, nil
}

// Add 记一条（你说“记住”、你在设置里写的、整理出来的）。
func (k *Book) Add(it Item) (out Item, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	err = k.change(func() error { out, err = k.put(it); return err })
	return out, err
}

// Edit 改一条：nil 的不动。
func (k *Book) Edit(id string, text *string, pinned, quiet, past *bool) (out Item, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	err = k.change(func() error {
		i := slices.IndexFunc(k.s.Items, func(it Item) bool { return it.ID == id })
		if i < 0 {
			return ErrNone
		}
		it := &k.s.Items[i]
		if text != nil {
			t := tidy(*text)
			if t == "" || len([]rune(t)) > maxText {
				return ErrEmpty
			}
			if secret.MatchString(t) {
				return ErrSecret
			}
			it.Text, it.Source, it.Touched, it.Strength = t, "hand", k.now().Unix(), 1
		}
		if pinned != nil {
			it.Pinned = *pinned
			it.Touched, it.Strength = k.now().Unix(), 1 // 取消珍藏后从今天开始淡
		}
		if quiet != nil {
			it.Quiet = *quiet
		}
		if past != nil {
			it.Until = 0
			if *past {
				it.Until = k.now().Unix()
			}
		}
		out = *it
		return nil
	})
	return out, err
}

// Forget 忘掉一条记忆或者一部作品（连同在那部作品里聊过的）。
func (k *Book) Forget(id string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.change(func() error {
		n := len(k.s.Items) + len(k.s.Works)
		k.s.Items = slices.DeleteFunc(k.s.Items, func(it Item) bool { return it.ID == id || it.Work != "" && it.Work == id })
		k.s.Works = slices.DeleteFunc(k.s.Works, func(w Work) bool { return w.Key == id })
		delete(k.seen, id)
		if len(k.s.Items)+len(k.s.Works) == n {
			return ErrNone
		}
		return nil
	})
}

// Moved 是一部作品改了名、编号从 Work 变成 ToWork；Part 不空的是它里面的一集（或者装着几集的文件夹）改了名，作品没变。
type Moved struct{ Work, ToWork, Part, ToPart string }

// Removed 清除一起看过的作品记录，保留用户的个人记忆及其防剧透范围。
// 只删单集时保留整部作品的累计时长，但不再指向已删的那一集。
func (k *Book) Removed(moves []Moved) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	gone := map[string][]string{}
	for _, m := range moves {
		gone[m.Work] = append(gone[m.Work], m.Part)
	}
	match := func(work, part string) bool {
		for _, p := range gone[work] {
			if p == "" || part == p || strings.HasPrefix(part, p+"/") {
				return true
			}
		}
		return false
	}
	for key, s := range k.seen {
		if match(key, s.part) {
			delete(k.seen, key)
		}
	}
	if !slices.ContainsFunc(k.s.Works, func(w Work) bool { return match(w.Key, w.Part) }) {
		return nil
	}
	return k.change(func() error {
		k.s.Works = slices.DeleteFunc(k.s.Works, func(w Work) bool { return match(w.Key, "") })
		for i := range k.s.Works {
			w := &k.s.Works[i]
			if match(w.Key, w.Part) {
				w.Part = ""
			}
		}
		return nil
	})
}

// Renamed 在作品或者里面的集改名以后，把一起看过的和聊过的话换到新编号上，不然她就不认得这部了。
func (k *Book) Renamed(moves []Moved) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	hit := false
	fix := func(work, part *string) {
		for _, m := range moves {
			switch {
			case *work == "" || *work != m.Work:
			case m.Part == "":
				*work, hit = m.ToWork, true
			case *part == m.Part || strings.HasPrefix(*part, m.Part+"/"):
				*part, hit = m.ToPart+(*part)[len(m.Part):], true
			}
		}
	}
	old, seen := clone(k.s), map[string]*seen{}
	for key, s := range k.seen {
		fix(&key, &s.part)
		seen[key] = s
	}
	k.seen, hit = seen, false // 正在看的只在内存里，不用为它写盘
	for i := range k.s.Items {
		fix(&k.s.Items[i].Work, &k.s.Items[i].Part)
	}
	at := map[string]int{} // 换到了新编号上的
	for i := range k.s.Works {
		if w := &k.s.Works[i]; w.Key != "" {
			was := w.Key
			if fix(&w.Key, &w.Part); w.Key != was {
				at[w.Key] = i
			}
		}
	}
	works := k.s.Works[:0]
	for i, w := range k.s.Works {
		if n, ok := at[w.Key]; !ok || n == i { // 新名字上早就删掉的那部让开，不然一个编号有两条
			works = append(works, w)
		}
	}
	k.s.Works = works
	if !hit {
		return nil
	}
	if err := k.flush(); err != nil {
		k.s = old
		return err
	}
	return nil
}

// Clear 全部忘掉，从头认识。暂停的设置留着。
func (k *Book) Clear() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.change(func() error {
		k.s = State{Version: Version, Paused: k.s.Paused}
		k.seen = map[string]*seen{}
		return nil
	})
}

// Pause 暂停：不记新的，也不拿旧的出来用。
func (k *Book) Pause(v bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.change(func() error { k.s.Paused = v; return nil })
}

// Paused 报告是不是暂停着。
func (k *Book) Paused() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.s.Paused
}

// View 返回一份副本，新的在前；早就忘了的不在里面。
func (k *Book) View() State {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.sweep()
	s := clone(k.s)
	slices.SortStableFunc(s.Items, func(a, b Item) int { return cmp.Compare(b.Created, a.Created) })
	slices.SortStableFunc(s.Works, func(a, b Work) int { return cmp.Compare(b.Last, a.Last) })
	return s
}

// Talk 记下“今天说过话”。第一次说话就是认识的那天。
func (k *Book) Talk() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.s.Paused {
		return
	}
	now := k.now()
	d := now.Format("2006-01-02")
	k.change(func() error {
		if k.s.Met == 0 {
			k.s.Met = now.Unix()
			k.s.Items = append(k.s.Items, Item{ID: newID(), Kind: Moment, Code: "first_met", Text: "第一次聊天", Source: "event", Weight: 5, Pinned: true, Strength: 1, Created: now.Unix(), Touched: now.Unix()})
		}
		if d != k.s.LastDay {
			k.s.LastDay = d
			k.s.Days++
		}
		k.s.Last = now.Unix()
		return nil
	})
}

// Watch 看进度：她陪着的时候，每次记进度都告诉她。拖动、跳过的不算看过；看够一会儿才算一起看过。
// whole 是看完这一集就算看完整部（单独一个文件，或者最后一集）。
func (k *Book) Watch(kind, key, title, part string, pos, total float64, whole bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.s.Paused || title == "" {
		return
	}
	now := k.now()
	s := k.seen[key]
	if s == nil || s.part != part {
		s = &seen{part: part, pos: pos, at: now}
		k.seen[key] = s
		return
	}
	dt, dp := now.Sub(s.at).Seconds(), pos-s.pos
	add := 0.0
	if kind == "video" {
		if dp > 0 && dp <= dt*2.5+3 { // 最多两倍半速；再快就是拖过去的
			add = dp
		}
	} else if dp > 0 && dt < 600 {
		add = math.Min(dt, 180)
	}
	s.pos, s.at = pos, now
	if add == 0 {
		return
	}
	s.secs += add
	i := slices.IndexFunc(k.s.Works, func(w Work) bool { return w.Key == key })
	if i < 0 {
		if s.secs < 60 {
			return
		}
		k.s.Works = append(k.s.Works, Work{Key: key, Kind: kind, Title: title, First: now.Unix()})
		i = len(k.s.Works) - 1
		add = s.secs
		k.dirty, k.wrote = true, time.Time{}
	}
	w := &k.s.Works[i]
	w.Title, w.Part, w.Last = title, part, now.Unix()
	w.Secs += add
	k.dirty = true
	enough := kind != "video" || s.secs >= total*0.6
	end := total * 0.97
	if kind == "comic" {
		end = total // 和续读一样，翻到末页才记作一起读完
	}
	if whole && total > 0 && pos >= end && enough && (len(w.Done) == 0 || now.Sub(time.Unix(w.Done[len(w.Done)-1], 0)) > day/4) {
		w.Done = append(w.Done, now.Unix())
		s.secs = 0
		k.wrote = time.Time{}
		if !slices.ContainsFunc(k.s.Items, func(it Item) bool { return it.Code == "first_done" }) {
			k.s.Items = append(k.s.Items, Item{ID: newID(), Kind: Moment, Code: "first_done", Text: "一起看完的第一部：《" + title + "》", Title: title, Source: "event", Weight: 5, Pinned: true, Strength: 1, Created: now.Unix(), Touched: now.Unix()})
		}
	}
	if len(k.s.Works) > maxWorks {
		slices.SortStableFunc(k.s.Works, func(a, b Work) int { return cmp.Compare(b.Last, a.Last) })
		k.s.Works = k.s.Works[:maxWorks]
	}
	// 看片时每十秒报一次进度：攒着，五分钟写一次盘；第一次和看完时马上写
	if now.Sub(k.wrote) > 5*time.Minute {
		k.flush()
	}
}

// ---------- 想起来 ----------

// grams 把一句话拆成可以比对的小块：中文日文按相邻两个字，别的按词。
func grams(s string) map[string]float64 {
	out := map[string]float64{}
	var word, cjk []rune
	flush := func() {
		if len(word) > 1 {
			if w := strings.ToLower(string(word)); !stop[w] {
				out[w]++
			}
		}
		for i := 0; i+1 < len(cjk); i++ {
			if g := string(cjk[i : i+2]); !stop[g] {
				out[g]++
			}
		}
		word, cjk = word[:0], cjk[:0]
	}
	for _, r := range s {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			if len(word) > 0 {
				flush()
			}
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if len(cjk) > 0 {
				flush()
			}
			word = append(word, r)
		default:
			flush()
		}
	}
	flush()
	return out
}

// 到处都有、说明不了什么的小块
var stop = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("什么 怎么 觉得 这个 那个 我们 你们 他们 一个 一下 就是 不是 可以 没有 知道 还是 现在 今天 时候 有点 喜欢 不喜 我喜 我不 我是 the and you for that this with are was not but what like about have just really") {
		m[w] = true
	}
	return m
}()

// like 是两句话有多像（0 到 1）。
func like(a, b string) float64 {
	x, y := grams(a), grams(b)
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	n := 0.0
	for g := range x {
		if y[g] > 0 {
			n++
		}
	}
	return n / float64(min(len(x), len(y)))
}

// Where 是现在正和你看着什么（在别的页面就是空的）。
type Where struct {
	Work string
	Part string
	Pos  float64
}

// allowed 会不会剧透：这部作品里聊过的话，只有同一集、而且已经看到那儿了才行。
func (it Item) allowed(at Where) bool {
	if it.Work == "" || it.Work != at.Work {
		return true
	}
	return it.Part == at.Part && it.Pos <= at.Pos
}

type hit struct {
	it    Item
	score float64
}

// find 按相关、清楚、重要、新近给每条打分（BM25 加权求和），从高到低。
func (k *Book) find(q string, at Where, floor float64) []hit {
	now := k.now()
	query := grams(q)
	docs := make([]map[string]float64, len(k.s.Items))
	df := map[string]float64{}
	avg := 0.0
	for i, it := range k.s.Items {
		docs[i] = grams(it.Text + " " + it.Title)
		avg += float64(len(docs[i]))
		for g := range docs[i] {
			df[g]++
		}
	}
	n := float64(len(docs))
	avg = math.Max(1, avg/math.Max(1, n))
	var out []hit
	for i, it := range k.s.Items {
		if !it.allowed(at) {
			continue
		}
		bm := 0.0
		for g := range query {
			if f := docs[i][g]; f > 0 {
				idf := math.Log(1 + (n-df[g]+0.5)/(df[g]+0.5))
				bm += idf * f * 2.2 / (f + 1.2*(0.25+0.75*float64(len(docs[i]))/avg))
			}
		}
		r := bm / (bm + 3)
		here := 0.0
		if it.Work != "" && it.Work == at.Work {
			here = 1
		}
		if r < floor && here == 0 {
			continue
		}
		c := math.Min(1, it.clear(now))
		if c < 0.2 && r < 0.4 {
			continue // 已经很淡了：你明确问起才想得起来
		}
		days := now.Sub(time.Unix(it.Created, 0)).Hours() / 24
		out = append(out, hit{it, 0.45*r + 0.2*here + 0.15*c + 0.1*float64(it.Weight)/5 + 0.1*math.Pow(2, -days/30)})
	}
	slices.SortStableFunc(out, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	return out
}

// Match 找出你说的“忘掉……”最可能是哪一条。
func (k *Book) Match(q string) (Item, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	h := k.find(q, Where{}, 0.05)
	h = slices.DeleteFunc(h, func(x hit) bool { return like(x.it.Text, q) < 0.34 })
	if len(h) == 0 {
		return Item{}, false
	}
	return h[0].it, true
}

func ago(sec int64, now time.Time) string {
	d := int(now.Sub(time.Unix(sec, 0)).Hours() / 24)
	switch {
	case d < 1:
		return "今天"
	case d < 2:
		return "昨天"
	case d < 14:
		return itoa(d) + "天前"
	case d < 60:
		return itoa(d/7) + "周前"
	case d < 365:
		return itoa(d/30) + "个月前"
	}
	return itoa(d/365) + "年多前"
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// Recall 想起和这句话有关的事，写成给她看的几行；没有合适的就是空的。auto 是她自己开口，不提你让她别主动提的。
func (k *Book) Recall(q string, at Where, auto bool) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.s.Paused || k.s.Met == 0 {
		return ""
	}
	now := k.now()
	var b strings.Builder
	line := func(s string) {
		if len([]rune(b.String()))+len([]rune(s)) < 420 {
			b.WriteString(s + "\n")
		}
	}
	// 认识多久、上次什么时候说话，只给个大概；整月整年的那天提醒她一下
	days := int(now.Sub(time.Unix(k.s.Met, 0)).Hours() / 24)
	switch days {
	case 30, 100, 365, 730, 1095:
		line("今天是你们认识的第 " + itoa(days) + " 天，合适的话可以自然地提一句。")
	}
	if gap := now.Sub(time.Unix(k.s.Last, 0)); gap > 5*day {
		line("你们有一阵子没说话了。别问为什么这么久没来。")
	}
	used := map[string]bool{}
	for _, it := range k.s.Items {
		if it.Kind == Name && it.Until == 0 {
			line("称呼：" + it.Text)
			used[it.ID] = true
		}
	}
	for _, w := range k.s.Works {
		if w.Key != at.Work || at.Work == "" {
			continue
		}
		if len(w.Done) > 0 {
			line("这部你们以前一起看完过（" + ago(w.Done[len(w.Done)-1], now) + "），你认得它，但后面的情节一个字也不能提。")
		} else if now.Sub(time.Unix(w.First, 0)) > 2*day {
			line("这部是你们" + ago(w.First, now) + "开始一起看的。")
		}
	}
	// 问起一起看过什么
	for _, w := range slices.Backward(k.s.Works) {
		if w.Key != at.Work && like(w.Title, q) >= 0.5 {
			s := "你们" + ago(w.Last, now) + "一起看过《" + w.Title + "》"
			if len(w.Done) > 0 {
				s += "，看完了"
			}
			line(s + "。")
		}
	}
	if asksWatched.MatchString(q) {
		ws := slices.Clone(k.s.Works)
		slices.SortStableFunc(ws, func(a, b Work) int { return cmp.Compare(b.Last, a.Last) })
		for i, w := range ws {
			if i < 5 && w.Key != at.Work {
				line("一起看过：《" + w.Title + "》（" + ago(w.Last, now) + "）")
			}
		}
	}
	floor := 0.12
	if auto {
		floor = 0.2
	}
	n := 0
	for _, h := range k.find(q, at, floor) {
		it := h.it
		if n >= 5 || used[it.ID] || auto && it.Quiet {
			continue
		}
		n++
		tag := ago(it.Created, now)
		if it.Hazy(now) {
			tag += "，记不太清了"
		}
		what := it.Text
		switch it.Kind {
		case Like:
			what = "对方喜欢：" + it.Text
		case Dislike:
			what = "对方不喜欢：" + it.Text
		case Thought:
			what = "看《" + it.Title + "》时对方说：" + it.Text
		case Moment:
			if it.Source == "said" || it.Source == "hand" {
				what = "对方让你记住：“" + it.Text + "”（话里的“我”是对方）"
			}
		}
		if it.Until > 0 {
			what = "以前（现在不是了）" + what
		}
		line("（" + tag + "）" + what)
	}
	return strings.TrimSpace(b.String())
}

var asksWatched = regexp.MustCompile(`看过(什么|哪|啥)|一起看|看了(什么|哪|啥)|(?i)watched|seen together`)

// Tone 是相处久了说话方式的变化。只看有多少天说过话，不显示给任何人，也不会倒退。
func (k *Book) Tone() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	switch d := k.s.Days; {
	case k.s.Paused || d < 5:
		return "你们刚认识不久：好奇一点，先不要太熟络。"
	case d < 30:
		return "你们已经熟了：放松些，可以开玩笑，接以前的梗。"
	}
	return "你们是老朋友了：话可以更短，有默契，不用客气。"
}

// Lookup 给别的 Agent 查：只有几条短句，不带她说话的口气。q 空着就给个概要（称呼、喜好、最近一起看过的）。
// 你让她别主动提的不给；暂停了什么都不给。
func (k *Book) Lookup(q string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.s.Paused {
		return ""
	}
	now := k.now()
	var b strings.Builder
	line := func(s string) {
		if len([]rune(b.String()))+len([]rune(s)) < 600 {
			b.WriteString("- " + s + "\n")
		}
	}
	say := func(it Item) {
		what := map[string]string{Name: "用户希望被叫作：", Like: "用户喜欢：", Dislike: "用户不喜欢：", Recent: "用户近况：", Habit: "用户的习惯：", Thought: "用户看《" + it.Title + "》时说：", Moment: "用户让她记住的："}[it.Kind] + it.Text
		if it.Until > 0 {
			what = "以前（现在不是了）" + what
		}
		line(what + "（" + ago(it.Created, now) + "）")
	}
	works := slices.Clone(k.s.Works)
	slices.SortStableFunc(works, func(a, b Work) int { return cmp.Compare(b.Last, a.Last) })
	watched := func(w Work) {
		s := "一起看过《" + w.Title + "》（" + ago(w.Last, now) + "，"
		if len(w.Done) > 0 {
			line(s + "看完了）")
		} else {
			line(s + "还没看完）")
		}
	}
	if strings.TrimSpace(q) == "" {
		n := 0
		for _, it := range slices.Backward(k.s.Items) {
			if n < 8 && it.Until == 0 && !it.Quiet && (it.Kind == Name || it.Kind == Like || it.Kind == Dislike || it.Kind == Habit) {
				say(it)
				n++
			}
		}
		for i, w := range works {
			if i < 4 {
				watched(w)
			}
		}
		return strings.TrimSpace(b.String())
	}
	asked, n := asksWatched.MatchString(q), 0
	for _, w := range works {
		if n < 5 && (asked || like(w.Title, q) >= 0.5) {
			watched(w)
			n++
		}
	}
	n = 0
	for _, h := range k.find(q, Where{}, 0.12) {
		if n < 6 && !h.it.Quiet {
			say(h.it)
			n++
		}
	}
	return strings.TrimSpace(b.String())
}
