package memory

import (
	"strings"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func open(t *testing.T) (*Book, *clock, *[]byte, *int) {
	t.Helper()
	var disk []byte
	n := 0
	k, err := Open(nil, func(b []byte) error { disk = b; n++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{time.Date(2026, 1, 1, 20, 0, 0, 0, time.Local)}
	k.now = func() time.Time { return c.t }
	k.Talk()
	return k, c, &disk, &n
}

func add(t *testing.T, k *Book, it Item) Item {
	t.Helper()
	if it.Source == "" {
		it.Source = "auto"
	}
	out, err := k.Add(it)
	if err != nil {
		t.Fatalf("%q 记不下来：%v", it.Text, err)
	}
	return out
}

// 会淡忘：小事先模糊再消失，珍藏和你亲口说的留着；只有你再提到才加深。
func TestFade(t *testing.T) {
	k, c, disk, _ := open(t)
	add(t, k, Item{Kind: Diary, Text: "晚上吃了番茄面", Weight: 1})
	add(t, k, Item{Kind: Like, Text: "慢一点的电影", Weight: 4})
	add(t, k, Item{Kind: Moment, Text: "一起等到了片尾曲", Weight: 2, Pinned: true, Source: "said"})
	c.t = c.t.Add(4 * day)
	if got := k.Recall("番茄面好吃吗", Where{}, false); !strings.Contains(got, "记不太清了") {
		t.Fatalf("四天后小事应该有点模糊：%q", got)
	}
	add(t, k, Item{Kind: Diary, Text: "昨晚吃了番茄面", Weight: 1})
	if got := k.Recall("番茄面好吃吗", Where{}, false); strings.Contains(got, "记不太清了") {
		t.Fatalf("你再次提到以后应该又清楚了：%q", got)
	}
	c.t = c.t.Add(40 * day)
	v := k.View()
	if len(v.Items) != 3 {
		t.Fatalf("四十多天后小事该忘了，剩下第一次聊天、喜好和珍藏：%+v", v.Items)
	}
	c.t = c.t.Add(3000 * day)
	if got := k.Recall("片尾曲", Where{}, false); !strings.Contains(got, "片尾曲") {
		t.Fatalf("珍藏永远记得：%q", got)
	}
	if again, err := Open(*disk, func([]byte) error { return nil }); err != nil || again.s.Met != k.s.Met {
		t.Fatalf("写下去的读不回来：%v", err)
	}
}

// 说法变了：旧的变成“以前”，称呼只留最新的；你亲手写的不会被自动整理改掉。
func TestChange(t *testing.T) {
	k, _, _, _ := open(t)
	add(t, k, Item{Kind: Like, Text: "冰美式咖啡", Weight: 4})
	add(t, k, Item{Kind: Dislike, Text: "冰美式咖啡", Weight: 4})
	got := k.Recall("要不要来杯冰美式咖啡", Where{}, false)
	if !strings.Contains(got, "以前（现在不是了）对方喜欢") || !strings.Contains(got, "对方不喜欢：冰美式咖啡") {
		t.Fatalf("改主意以后旧的应该标成以前：%q", got)
	}
	add(t, k, Item{Kind: Name, Text: "阿川", Source: "said", Weight: 5})
	add(t, k, Item{Kind: Name, Text: "小万", Source: "said", Weight: 5})
	if got := k.Recall("随便聊聊", Where{}, false); !strings.Contains(got, "称呼：小万") || strings.Contains(got, "阿川") {
		t.Fatalf("称呼只用最新的：%q", got)
	}
	it := add(t, k, Item{Kind: Dislike, Text: "恐怖片", Source: "hand", Weight: 5})
	add(t, k, Item{Kind: Like, Text: "恐怖片", Weight: 4})
	for _, x := range k.View().Items {
		if x.ID == it.ID && x.Until != 0 {
			t.Fatal("你亲手写的不能被自动整理改成以前")
		}
	}
}

// 不剧透：作品里聊过的，没看到那里之前绝不给；倒回去、换到前面一集也不给。
func TestSpoiler(t *testing.T) {
	k, _, _, _ := open(t)
	add(t, k, Item{Kind: Thought, Text: "原来信是姐姐寄的", Weight: 3, Work: "w1", Title: "海边的信", Part: "8", Pos: 900})
	add(t, k, Item{Kind: Moment, Text: "记住结局是姐姐离开了", Weight: 5, Pinned: true, Source: "said", Work: "w1", Title: "海边的信", Part: "12", Pos: 1300})
	for _, at := range []Where{{"w1", "1", 9999}, {"w1", "8", 899}, {"w1", "", 0}} {
		if got := k.Recall("姐姐寄信的结局是什么", at, false); strings.Contains(got, "姐姐") {
			t.Fatalf("在 %+v 剧透了：%q", at, got)
		}
	}
	if got := k.Recall("姐姐寄的信", Where{"w1", "8", 901}, false); !strings.Contains(got, "姐姐寄的") || strings.Contains(got, "离开") {
		t.Fatalf("看到那里就可以接上，但不能给第 12 集的：%q", got)
	}
	if got := k.Recall("那封信是姐姐寄的吧", Where{}, false); !strings.Contains(got, "海边的信") {
		t.Fatalf("没在看这部的时候可以聊：%q", got)
	}
}

// 一起看过：拖过去的不算，看够一分钟才记，同一次看完只算一次，写盘不能太勤。
func TestWatch(t *testing.T) {
	k, c, _, writes := open(t)
	report := func(pos float64) {
		k.Watch("video", "w", "山那边", "", pos, 1000, true)
		c.t = c.t.Add(10 * time.Second)
	}
	report(0)
	report(990) // 直接拖到最后
	report(1000)
	if w := k.View().Works; len(w) != 0 {
		t.Fatalf("拖过去的不算一起看过：%+v", w)
	}
	k.seen = map[string]*seen{}
	before := *writes
	for p := 0.0; p <= 1000; p += 10 {
		report(p)
	}
	report(1000)
	report(1000)
	v := k.View()
	if len(v.Works) != 1 || len(v.Works[0].Done) != 1 {
		t.Fatalf("看完应该只算一次：%+v", v.Works)
	}
	if v.Items[0].Code != "first_done" && v.Items[1].Code != "first_done" {
		t.Fatalf("第一次一起看完应该珍藏：%+v", v.Items)
	}
	if n := *writes - before; n > 7 {
		t.Fatalf("十七分钟写了 %d 次盘，太勤了", n)
	}
	c.t = c.t.Add(60 * day)
	got := k.Recall("开始吧", Where{Work: "w"}, false)
	if !strings.Contains(got, "以前一起看完过") {
		t.Fatalf("重看时应该认得：%q", got)
	}
	if got := k.Recall("我们一起看过什么", Where{}, false); !strings.Contains(got, "《山那边》（2个月前）") {
		t.Fatalf("问起时应该说得出：%q", got)
	}
}

func TestWatchComicLastPage(t *testing.T) {
	k, c, _, _ := open(t)
	for _, page := range []float64{1551, 1552, 1599, 1600} {
		k.Watch("comic", "w", "星海", "", page, 1600, true)
		c.t = c.t.Add(time.Minute)
		if page > 1551 {
			if w := k.View().Works; len(w) != 1 || (len(w[0].Done) > 0) != (page == 1600) {
				t.Fatalf("第 %.0f 页读完记录不正确：%+v", page, w)
			}
		}
	}
}

func TestSecretPauseForget(t *testing.T) {
	k, _, _, _ := open(t)
	for _, s := range []string{"邮箱密码是 abc", "sk-abcdefg", "服务器在 192.0.2.7", "电话 13800000000", "a@example.com", "https://example.com/x"} {
		if _, err := k.Add(Item{Kind: Moment, Text: s, Weight: 5, Source: "said"}); err != ErrSecret {
			t.Fatalf("%q 不该记：%v", s, err)
		}
	}
	it := add(t, k, Item{Kind: Recent, Text: "在学吉他", Weight: 2})
	if m, ok := k.Match("学吉他"); !ok || m.ID != it.ID {
		t.Fatal("应该找得到要忘的那条")
	}
	quiet := true
	k.Edit(it.ID, nil, nil, &quiet, nil)
	if got := k.Recall("吉他练得怎么样", Where{}, true); strings.Contains(got, "吉他") {
		t.Fatalf("说了别主动提，她自己开口时不能提：%q", got)
	}
	k.Pause(true)
	if got := k.Recall("吉他", Where{}, false); got != "" {
		t.Fatalf("暂停时不能用记忆：%q", got)
	}
	k.Pause(false)
	if err := k.Forget(it.ID); err != nil || strings.Contains(k.Recall("吉他", Where{}, false), "吉他") {
		t.Fatal("忘掉以后不能再想起来")
	}
	k.Clear()
	if v := k.View(); len(v.Items) != 0 || v.Met != 0 {
		t.Fatal("全部忘掉以后应该是空的")
	}
}

// 作品改名以后还认得：一起看过的、聊过的话都换到新编号上，只写一次盘；新编号上早就删掉的那部让开。
func TestRenamed(t *testing.T) {
	k, _, _, n := open(t)
	k.s.Works = []Work{{Key: "新", Title: "早就删掉的"}, {Key: "旧", Title: "雾港", Part: "Season 01/a.mkv"}, {Key: "别的", Part: "Season 01/a.mkv"}}
	k.s.Items = []Item{{ID: "1", Work: "旧", Part: "Season 01/a.mkv"}, {ID: "2", Work: "别的", Part: "Season 01/a.mkv"}, {ID: "3"}}
	k.seen["旧"] = &seen{part: "Season 01/a.mkv"}
	*n = 0
	if err := k.Renamed([]Moved{{Work: "旧", Part: "Season 01/a.mkv", ToPart: "Season 01/b.mkv"}, {Work: "旧", Part: "Season 01", ToPart: "S1"}, {Work: "旧", ToWork: "新"}}); err != nil {
		t.Fatal(err)
	}
	if *n != 1 || len(k.s.Works) != 2 || k.s.Works[0].Title != "雾港" || k.s.Works[0].Key != "新" || k.s.Works[0].Part != "S1/b.mkv" || k.s.Works[1].Part != "Season 01/a.mkv" {
		t.Fatalf("写了 %d 次：%+v", *n, k.s.Works)
	}
	if k.s.Items[0].Work != "新" || k.s.Items[0].Part != "S1/b.mkv" || k.s.Items[1].Work != "别的" || k.seen["新"] == nil || k.seen["新"].part != "S1/b.mkv" {
		t.Fatalf("聊过的话没跟上：%+v", k.s.Items)
	}
	if err := k.Renamed([]Moved{{Work: "没有的", ToWork: "x"}}); err != nil || *n != 1 {
		t.Fatalf("不相干的不写盘：%v %d", err, *n)
	}
}
