package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

const imgAt = "https://image.tmdb.org/t/p/w185/"

// 没人引用的人和图被清掉，还有一部引用着的留着；刚取到还没记进作品的图留着；写到一半的临时文件也清掉。
func TestSweep(t *testing.T) {
	data, pics := oldInfos(t)
	s := openInfos(t, data)
	s.Put(work("甲", Credit{Ref: lin}, Credit{Ref: zhou}), Person{Ref: lin, Name: "林见川", Photo: imgAt + "lin"}, Person{Ref: zhou, Name: "周砚秋", Photo: imgAt + "zhou"})
	s.Put(work("乙", Credit{Ref: lin}))
	old := time.Now().Add(-48 * time.Hour)
	put := func(name string, at time.Time) {
		s.PutImage(name, []byte("图"))
		os.Chtimes(filepath.Join(s.dir, name), at, at)
	}
	put(ImageFile(imgAt+"lin"), old)
	put(ImageFile(imgAt+"zhou"), old)
	put(ImageFile(imgAt+"没人用，旧的"), old)
	put(ImageFile(imgAt+"没人用，刚取的"), time.Now())
	os.WriteFile(filepath.Join(s.dir, "index.json.tmp"), []byte("半"), 0o600)
	os.Chtimes(filepath.Join(s.dir, "index.json.tmp"), old, old)
	s.Put(work("甲")) // 换了一条资料

	done := s.Fetching()
	if ok, err := s.Sweep(time.Now()); ok || err != nil || len(s.people) != 2 {
		t.Fatalf("正在取资料时不该动手：%v %v", ok, err)
	}
	done()
	if ok, err := s.Sweep(time.Now()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	for _, s := range []*Infos{s, openInfos(t, data)} {
		if _, ok := s.Person(lin); !ok || len(s.people) != 1 {
			t.Fatalf("该留的人不对：%+v", s.people)
		}
		for file, want := range map[string]bool{ImageFile(imgAt + "lin"): true, ImageFile(imgAt + "zhou"): false, ImageFile(imgAt + "没人用，旧的"): false, ImageFile(imgAt + "没人用，刚取的"): true} {
			if s.HasImage(file) != want {
				t.Errorf("%s 在不在应该是 %v", file, want)
			}
		}
		checkOld(t, s, pics)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "index.json.tmp")); err == nil {
		t.Fatal("写到一半的临时文件该清掉")
	}
}

// 照片占得太多：先删最久没看的，删到九成；封面和取不回来的老照片不删。
func TestSweepPhotos(t *testing.T) {
	data, pics := oldInfos(t)
	s := openInfos(t, data)
	was := maxPhotos
	maxPhotos = 1000
	defer func() { maxPhotos = was }()
	it := work("甲")
	it.Cover = imgAt + "cover"
	people := []Person{}
	for i := range 12 {
		ref := fmt.Sprint("tmdb:", i)
		it.People = append(it.People, Credit{Ref: ref})
		people = append(people, Person{Ref: ref, Photo: imgAt + ref})
	}
	s.Put(it, people...)
	put := func(url string, age time.Duration) {
		s.PutImage(ImageFile(url), make([]byte, 100))
		at := time.Now().Add(-age)
		os.Chtimes(filepath.Join(s.dir, ImageFile(url)), at, at)
	}
	put(it.Cover, 9000*time.Hour)
	for i, p := range people {
		put(p.Photo, time.Duration(12-i)*48*time.Hour) // 前面的更久没看
	}
	s.ReadImage(ImageFile(people[0].Photo)) // 刚看过的
	s.Sweep(time.Now())
	left := ""
	for i, p := range people {
		if s.HasImage(ImageFile(p.Photo)) {
			left += fmt.Sprint(i, " ")
		}
	}
	if left != "0 4 5 6 7 8 9 10 11 " || !s.HasImage(it.CoverFile()) {
		t.Fatalf("留下的不对：%s", left)
	}
	checkOld(t, s, pics)
}

// 作品从网盘里不见了：89 天不删，91 天才删；中途又出现就重新算；别的目录、别的类型不受影响。
func TestPresent(t *testing.T) {
	data := t.TempDir()
	s := openInfos(t, data)
	s.Put(work("甲"))
	s.Put(work("乙"))
	other := work("甲")
	other.Dir = "/别处"
	s.Put(other)
	day := func(n int) time.Time { return time.UnixMilli(1_800_000_000_000).Add(time.Duration(n) * 24 * time.Hour) }
	gone := func() (n int) {
		it, ok := s.Get("video", "/影视", "甲")
		if !ok {
			return -1
		}
		return int(it.Gone)
	}
	for _, c := range []struct {
		day  int
		have []string
		want string
	}{
		{0, []string{"甲", "乙"}, "在"}, {1, []string{"乙"}, "不见"}, {60, []string{"乙"}, "不见"}, {61, []string{"甲", "乙"}, "在"}, {62, []string{"乙"}, "不见"}, {62 + 89, []string{"乙"}, "不见"}, {62 + 91, []string{"乙"}, "删了"},
	} {
		if err := s.Present("video", "/影视", c.have, day(c.day)); err != nil {
			t.Fatal(err)
		}
		got := "不见"
		switch gone() {
		case 0:
			got = "在"
		case -1:
			got = "删了"
		}
		if got != c.want {
			t.Fatalf("第 %d 天应该是%s，得到%s", c.day, c.want, got)
		}
		s = openInfos(t, data)
	}
	if len(s.m) != 2 {
		t.Fatalf("别的不该动：%+v", s.m)
	}
}

// 清理和取资料、存图片撞在一起：谁都不会找不到人，用着的图不会被删。带 -race 跑。
func TestSweepTogether(t *testing.T) {
	s := openInfos(t, t.TempDir())
	var wg sync.WaitGroup
	stop := make(chan struct{})
	var clean sync.WaitGroup
	clean.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				s.Sweep(time.Now().Add(72 * time.Hour)) // 当作三天以后：没人用的图不管多新都会删
			}
		}
	})
	for i := range 8 {
		wg.Go(func() {
			for n := range 15 {
				done := s.Fetching()
				ref := fmt.Sprint("tmdb:", n) // 几部作品轮流用同一批人
				s.PutImage(ImageFile(imgAt+ref), []byte("图"))
				s.Put(work(fmt.Sprint("作品", i), Credit{Ref: ref}), Person{Ref: ref, Name: ref, Photo: imgAt + ref})
				it, _ := s.Get("video", "/影视", fmt.Sprint("作品", i))
				if cast, lost := s.Cast(it); lost || !s.HasImage(cast[0].File) {
					t.Errorf("人或照片没了：%+v", cast)
				}
				done()
			}
		})
	}
	wg.Wait()
	close(stop)
	clean.Wait()
	s.Sweep(time.Now())
	if len(s.people) != 1 {
		t.Fatalf("最后都用同一个人，应该只剩他：%d", len(s.people))
	}
	for _, it := range s.m {
		if cast, lost := s.Cast(it); lost || !s.HasImage(cast[0].File) {
			t.Fatalf("%s 的人或照片没了", it.Name)
		}
	}
}
