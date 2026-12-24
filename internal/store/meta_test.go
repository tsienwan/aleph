package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// oldInfos 按 v0.12.0 的格式写一份资料：一部电影、一部漫画，封面和照片都是 <键>.img、<键>-p<n>.img。
func oldInfos(t *testing.T) (data string, pics map[string]string) {
	t.Helper()
	data = t.TempDir()
	dir := filepath.Join(data, "meta")
	os.MkdirAll(dir, 0o700)
	movie, comic := infoKey("video", "/影视", "雾港来信 (2021)"), infoKey("comic", "/漫画", "星港漫游")
	index := `{"version":1,"items":[
		{"kind":"video","dir":"/影视","name":"雾港来信 (2021)","source":"tmdb","source_id":"movie:900001","title":"雾港来信","year":"2021","overview":"一封信。","cover":"image/jpeg","updated":1766000000123,
		 "genres":["剧情"],"rating":8.1,"tagline":"等一封信","people":[{"name":"周砚秋","job":"director","photo":"image/jpeg"},{"name":"林见川","role":"沈渡","photo":"image/png"},{"name":"没有照片的人","role":"路人"}]},
		{"kind":"comic","dir":"/漫画","name":"星港漫游","source":"bangumi","source_id":"42","title":"星港漫游","year":"","overview":"","cover":"","updated":1,"people":[{"name":"沈渡","job":"character","photo":"image/jpeg"}]}]}`
	pics = map[string]string{movie + ".img": "封面", movie + "-p0.img": "周", movie + "-p1.img": "林", comic + "-p0.img": "角色"}
	for name, s := range pics {
		os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600)
	}
	os.WriteFile(filepath.Join(dir, "index.json"), []byte(index), 0o600)
	return data, pics
}

func openInfos(t *testing.T, data string) *Infos {
	t.Helper()
	s, err := OpenInfos(data)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// checkOld 看升级以后封面、照片一张不少，文件名没变。
func checkOld(t *testing.T, s *Infos, pics map[string]string) {
	t.Helper()
	it, ok := s.Get("video", "/影视", "雾港来信 (2021)")
	if !ok || it.Updated != 1766000000123 || it.Rating != 8.1 || it.Overview != "一封信。" || it.Cover != "" || it.Filled != 0 {
		t.Fatalf("资料变了：%+v", it)
	}
	shown := []string{it.CoverFile()}
	for _, it := range s.m {
		cast, lost := s.Cast(it)
		if lost || len(cast) != len(it.People) {
			t.Fatalf("少了人：%+v", cast)
		}
		for _, p := range cast {
			if _, old := pics[p.File]; old {
				shown = append(shown, p.File)
			}
		}
	}
	if len(shown) != len(pics) {
		t.Fatalf("应该有 %d 张图，得到 %v", len(pics), shown)
	}
	for _, f := range shown {
		b, err := s.ReadImage(f)
		if _, used := s.Image(f); err != nil || string(b) != pics[f] || !used {
			t.Fatalf("%s 读不到了：%v %q", f, err, b)
		}
	}
	if c, _ := s.Cast(it); c[0].Name != "周砚秋" || c[0].Job != "director" || c[1].Role != "沈渡" || c[2].File != "" {
		t.Fatalf("演职人员变了：%+v", c)
	}
}

// 从 v0.12.0 升级：只换一次 index.json；写到一半断电、写完断电，再打开都是完整的；以后不再重复升级。
func TestUpgradeInfos(t *testing.T) {
	data, pics := oldInfos(t)
	index := filepath.Join(data, "meta", "index.json")
	before, _ := os.ReadFile(index)

	// 写新索引的临时文件写到一半就断电：index.json 还是旧的
	os.WriteFile(index+".tmp", []byte(`{"version":2,"ite`), 0o600)
	checkOld(t, openInfos(t, data), pics)
	after, _ := os.ReadFile(index)
	if bytes.Equal(before, after) || !strings.HasPrefix(string(after), `{"version":2`) {
		t.Fatalf("没有升级：%s", after)
	}
	list, _ := os.ReadDir(filepath.Join(data, "meta"))
	if len(list) != len(pics)+1 {
		t.Fatalf("除了索引不该多出别的文件：%v", list)
	}
	// 再打开两次：一个字节都不变
	for range 2 {
		checkOld(t, openInfos(t, data), pics)
		if now, _ := os.ReadFile(index); !bytes.Equal(now, after) {
			t.Fatal("升级过的不该再写一遍")
		}
	}
	os.WriteFile(index, []byte(`{"version":9,"items":[]}`), 0o600)
	if _, err := OpenInfos(data); err == nil {
		t.Fatal("更新的版本写的不该打开")
	}
}

func work(name string, people ...Credit) Info {
	return Info{Kind: "video", Dir: "/影视", Name: name, Source: "tmdb", SourceID: "movie:" + name, Title: name, People: people}
}

const lin, zhou = "tmdb:900101", "tmdb:900102"

// 人只存一份：两部作品提到同一个编号，人物库里是一个人；同名、编号不同的是两个人；TMDB 和 Bangumi 的不并。
func TestPeople(t *testing.T) {
	data := t.TempDir()
	s := openInfos(t, data)
	photo := "https://image.tmdb.org/t/p/w185/a.jpg"
	if err := s.Put(work("甲", Credit{Ref: lin, Role: "沈渡"}, Credit{Ref: zhou, Job: "director"}), Person{Ref: lin, Name: "林见川", Photo: photo}, Person{Ref: zhou, Name: "林见川"}); err != nil {
		t.Fatal(err)
	}
	s.Learn(lin, func(p *Person) { p.Bios, p.Read = map[string]string{"en": "Bio"}, 7 })
	// 第二部：没带照片、名字换了写法。照片留着，生平不动
	s.Put(work("乙", Credit{Ref: lin, Job: "director"}, Credit{Ref: "bangumi:900101"}), Person{Ref: lin, Name: "林见川（演员）"}, Person{Ref: "bangumi:900101", Name: "林见川"})
	for range 2 {
		if p, ok := s.Person(lin); !ok || p.Name != "林见川（演员）" || p.Photo != photo || p.Bios["en"] != "Bio" || p.Read != 7 || len(s.people) != 3 {
			t.Fatalf("人物库不对：%+v", s.people)
		}
		if w := s.WorksOf(lin); len(w) != 2 {
			t.Fatalf("应该在两部里：%+v", w)
		}
		a, _ := s.Get("video", "/影视", "甲")
		if c, lost := s.Cast(a); lost || len(c) != 2 || c[0].File != ImageFile(photo) || c[1].File != "" || c[1].Name != "林见川" {
			t.Fatalf("甲的演职人员不对：%+v", c)
		}
		s = openInfos(t, data)
	}
	if raw, _ := os.ReadFile(filepath.Join(data, "meta", "index.json")); strings.Contains(string(raw), "林见川") {
		t.Fatalf("作品里不该再写名字：%s", raw)
	}
	// 没人用的图不算用着
	s.Delete("video", "/影视", "甲")
	s.Delete("video", "/影视", "乙")
	if _, ok := s.Image(ImageFile(photo)); ok || len(s.WorksOf(lin)) != 0 {
		t.Fatal("作品都删了，照片不该还算用着")
	}
	if _, ok := s.Person(lin); !ok {
		t.Fatal("人留给每天的清理，不当场删")
	}
}

// 很多部作品同时存，里面有同一个人，也有各自的人：谁都不丢，磁盘上和内存里一样。带 -race 跑。
func TestPeopleTogether(t *testing.T) {
	data := t.TempDir()
	s := openInfos(t, data)
	var wg sync.WaitGroup
	const n = 24
	for i := range n {
		wg.Go(func() {
			own := fmt.Sprintf("tmdb:%d", i+1)
			s.Put(work(fmt.Sprint("作品", i), Credit{Ref: lin}, Credit{Ref: own}), Person{Ref: lin, Name: "林见川"}, Person{Ref: own, Name: own})
			s.Learn(own, func(p *Person) { p.Read = int64(i + 1) })
			s.WorksOf(lin)
			s.Image("x")
		})
	}
	wg.Wait()
	for _, s := range []*Infos{s, openInfos(t, data)} {
		if len(s.m) != n || len(s.people) != n+1 || len(s.WorksOf(lin)) != n {
			t.Fatalf("少了：%d 部、%d 人", len(s.m), len(s.people))
		}
		for i := range n {
			if p, _ := s.Person(fmt.Sprintf("tmdb:%d", i+1)); p.Read != int64(i+1) {
				t.Fatalf("生平没记下：%+v", p)
			}
		}
	}
}

// Change：后来的看得到前一个存好的，说不存就什么都不变。
func TestChangeInfo(t *testing.T) {
	s := openInfos(t, t.TempDir())
	s.Put(work("甲"))
	saved, err := s.Change("video", "/影视", "甲", func(it *Info, had bool) ([]Person, bool) {
		it.Title = "不该存下"
		return []Person{{Ref: lin}}, !had
	})
	if it, _ := s.Get("video", "/影视", "甲"); saved || err != nil || it.Title != "甲" || len(s.people) != 0 {
		t.Fatalf("不该存：%v %v %+v", saved, err, it)
	}
	s.Retitle("video", "/影视", "甲", "乙", "", "")
	s.Retitle("video", "/影视", "没有这部", "乙", "2020", "")
	if it, _ := s.Get("video", "/影视", "甲"); it.Title != "乙" || it.SourceID != "movie:甲" || len(s.m) != 1 {
		t.Fatalf("标题没换：%+v", it)
	}
}

// 给以前存的人补编号：名字对得上的旧照片直接用；对不上又带着照片的留下；改完名、写索引之前断电，照片还在。
func TestCarry(t *testing.T) {
	data, pics := oldInfos(t)
	s := openInfos(t, data)
	now, _ := s.Get("video", "/影视", "雾港来信 (2021)")
	url := func(n string) string { return "https://image.tmdb.org/t/p/w185/" + n + ".jpg" }
	people := []Person{{Ref: zhou, Name: "周砚秋"}, {Ref: lin, Name: "林见川", Photo: url("lin")}, {Ref: "tmdb:3", Name: "新来的", Photo: url("new")}}
	next := []Credit{{Ref: zhou, Job: "director"}, {Ref: lin, Role: "沈渡"}, {Ref: "tmdb:3"}}
	fill := func(s *Infos, commit bool) {
		s.Change("video", "/影视", now.Name, func(it *Info, _ bool) ([]Person, bool) {
			it.People = s.Carry(it.People, slices.Clone(next), people)
			return people, commit
		})
	}
	fill(s, false) // 图片改了名，索引没写下去
	s = openInfos(t, data)
	fill(s, true)
	s = openInfos(t, data)
	it, _ := s.Get("video", "/影视", now.Name)
	cast, lost := s.Cast(it)
	if lost || len(cast) != 3 {
		t.Fatalf("人不对：%+v", cast)
	}
	read := func(f string) string { b, _ := s.ReadImage(f); return string(b) }
	if cast[0].Ref != zhou || read(cast[0].File) != "周" || cast[1].File != ImageFile(url("lin")) || read(cast[1].File) != "林" || s.HasImage(cast[2].File) {
		t.Fatalf("旧照片没接上：%+v", cast)
	}
	if read(it.CoverFile()) != pics[it.CoverFile()] {
		t.Fatal("封面不该动")
	}
	// 对不上名字：没照片的不留，有照片的留在后面
	left := s.Carry([]Credit{{Name: "甲", PhotoOld: it.CoverOld}, {Name: "乙"}}, []Credit{{Ref: lin}}, people)
	if len(left) != 2 || left[1].Name != "甲" {
		t.Fatalf("对不上的没留好：%+v", left)
	}
	// 两位同名同职务的，说不准照片是谁的，都不给
	twins := s.Carry([]Credit{{Name: "林见川", Job: "director", PhotoOld: it.CoverOld}}, []Credit{{Ref: "tmdb:7", Job: "director"}, {Ref: "tmdb:8", Job: "director"}}, []Person{{Ref: "tmdb:7", Name: "林见川"}, {Ref: "tmdb:8", Name: "林见川"}})
	if len(twins) != 2 || twins[0].PhotoOld != "" || twins[1].PhotoOld != "" {
		t.Fatalf("同名的不该乱给照片：%+v", twins)
	}
}

// 改名只改索引：封面、人物都在；记着的放进网盘的文件名跟着换。
func TestRenameInfo(t *testing.T) {
	s := openInfos(t, t.TempDir())
	it := work("旧名", Credit{Ref: lin})
	it.Cover, it.Wrote = "https://image.tmdb.org/t/p/w500/c.jpg", []Wrote{{"旧名/poster.jpg", "a"}, {"旧名/movie.nfo", "b"}}
	s.Put(it, Person{Ref: lin, Name: "林见川"})
	one := work("片.mkv")
	one.Wrote = []Wrote{{"片.nfo", "c"}}
	s.Put(one)
	s.Put(work("新名"))
	s.Renamed("/影视", "旧名", "新名")
	s.Renamed("/影视", "片.nfo", "短片.nfo")
	s.Renamed("/影视", "片.mkv", "短片.mkv")
	s.Renamed("/影视", "没有的", "x")
	got, ok := s.Get("video", "/影视", "新名")
	if !ok || got.SourceID != "movie:旧名" || got.CoverFile() != it.CoverFile() || got.Wrote[0].Name != "新名/poster.jpg" || got.Wrote[1].Name != "新名/movie.nfo" || len(s.m) != 2 {
		t.Fatalf("改名没跟上：%+v", got)
	}
	if got, _ := s.Get("video", "/影视", "短片.mkv"); got.Wrote[0].Name != "短片.nfo" {
		t.Fatalf("旁边的文件名没跟上：%+v", got)
	}
	if w := s.WorksOf(lin); len(w) != 1 || w[0].Name != "新名" {
		t.Fatalf("人物里的作品没跟上：%+v", w)
	}
}

// 备份：人物、引用、生平、封面和取不回来的老照片都在，能重取的照片不带；旧格式的备份也能恢复。
func TestBundleInfos(t *testing.T) {
	data, pics := oldInfos(t)
	pack := func(dir string, infos *Infos) *Packed {
		t.Helper()
		st, err := Open(dir, "test-only-passphrase")
		if err != nil {
			t.Fatal(err)
		}
		chats, _ := OpenChats(dir)
		drafts, _ := OpenDrafts(dir)
		plain, err := Data{Store: st, Chats: chats, Drafts: drafts, Infos: infos}.Pack("test", true, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		p, err := Unpack(plain)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	s := openInfos(t, data)
	cover, photo := "https://image.tmdb.org/t/p/w500/c.jpg", "https://image.tmdb.org/t/p/w185/a.jpg"
	it := work("甲", Credit{Ref: lin, Role: "沈渡"})
	it.Cover = cover
	s.Put(it, Person{Ref: lin, Name: "林见川", Photo: photo})
	s.Learn(lin, func(p *Person) { p.Bios, p.Read = map[string]string{"zh-CN": "生平"}, 5 })
	s.PutImage(ImageFile(cover), []byte("新封面"))
	s.PutImage(ImageFile(photo), []byte("能重取的"))
	p := pack(data, s)
	if _, ok := p.images[ImageFile(photo)]; ok || len(p.images) != len(pics)+1 {
		t.Fatalf("备份里的图片不对：%d 张", len(p.images))
	}
	fresh := t.TempDir()
	to := openInfos(t, fresh)
	to.Put(work("丙", Credit{Ref: lin}), Person{Ref: lin, Name: "林见川", Photo: photo})
	if err := to.replace(p.infos, p.people, p.images); err != nil {
		t.Fatal(err)
	}
	for _, to := range []*Infos{to, openInfos(t, fresh)} {
		checkOld(t, to, pics)
		got, _ := to.Get("video", "/影视", "甲")
		if cast, lost := to.Cast(got); lost || cast[0].Name != "林见川" || cast[0].Role != "沈渡" || !to.HasImage(got.CoverFile()) {
			t.Fatalf("恢复以后的人不对：%+v", cast)
		}
		if who, _ := to.Person(lin); who.Bios["zh-CN"] != "生平" {
			t.Fatalf("生平没恢复：%+v", who)
		}
		if _, ok := to.Get("video", "/影视", "丙"); ok {
			t.Fatal("恢复以后该是备份里的那些作品")
		}
	}

	// v0.12.0 做的备份：索引是第 1 版，没有 people.json
	old, _ := oldInfos(t)
	raw, _ := os.ReadFile(filepath.Join(old, "meta", "index.json"))
	infos, _, err := parseInfos(raw, "备份里的资料")
	if err != nil {
		t.Fatal(err)
	}
	images := map[string][]byte{}
	for n, c := range pics {
		images[n] = []byte(c)
	}
	to = openInfos(t, t.TempDir())
	if err := to.replace(infos, nil, images); err != nil {
		t.Fatal(err)
	}
	checkOld(t, to, pics)

	// 恢复到一半断电：人已经并进来、索引还是现在的，或者两样都换了，都没有找不到人的作品
	half := t.TempDir()
	to = openInfos(t, half)
	to.Put(work("丁", Credit{Ref: zhou}), Person{Ref: zhou, Name: "周砚秋"})
	index, _ := os.ReadFile(filepath.Join(half, "meta", "index.json"))
	to.replace(p.infos, p.people, nil)
	os.WriteFile(filepath.Join(half, "meta", "index.json"), index, 0o600)
	to = openInfos(t, half)
	for _, it := range to.m {
		if _, lost := to.Cast(it); lost {
			t.Fatal("断电以后有找不到人的作品")
		}
	}
}

// 索引里提到、人物库里没有的人：跳过，报告要重新取。
func TestLostPerson(t *testing.T) {
	data := t.TempDir()
	os.MkdirAll(filepath.Join(data, "meta"), 0o700)
	b, _ := json.Marshal(infoFile{Version: 2, Items: []Info{work("甲", Credit{Ref: lin}, Credit{Name: "写在这里的"})}})
	os.WriteFile(filepath.Join(data, "meta", "index.json"), b, 0o600)
	s := openInfos(t, data)
	it, _ := s.Get("video", "/影视", "甲")
	if cast, lost := s.Cast(it); !lost || len(cast) != 1 || cast[0].Name != "写在这里的" {
		t.Fatalf("找不到的人应该跳过：%+v", cast)
	}
}
