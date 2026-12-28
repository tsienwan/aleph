package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Info 是联网查到的一部作品的资料：标题、年份、简介、演职人员、每集的标题这些。
// 都在数据目录的 meta 文件夹里：index.json 记每部作品，people.json 是人物库（见 people.go），图片按来源网址起名（见 images.go）。
// 作品里只记是哪个人、演谁、什么职务；名字、照片和生平在人物库里，一个人只有一份。
type Info struct {
	Connection string `json:"connection,omitempty"` // 选定时的网盘连接。旧资料不凭同名目录自动匹配。
	Kind       string `json:"kind"`
	Dir        string `json:"dir"`
	Name       string `json:"name"`
	Source     string `json:"source"` // tmdb、bangumi 或 openlibrary
	SourceID   string `json:"source_id"`
	Title      string `json:"title"`
	Original   string `json:"original,omitempty"` // 原名，和标题一样时是空的
	Author     string `json:"author,omitempty"`   // 漫画、小说的作者，起文件夹名用；几位时只有第一位
	Year       string `json:"year"`
	Overview   string `json:"overview"`
	Lang       string `json:"lang,omitempty"`        // 简介实际是哪种语言（zh-CN、en 这类）；来源没说时是空的
	Cover      string `json:"cover,omitempty"`       // 封面的来源网址，为空表示没有封面
	CoverOld   string `json:"cover_old,omitempty"`   // 以前存的封面没记网址，这里是它在 meta 文件夹里的文件名
	Backdrop   string `json:"backdrop,omitempty"`    // 影视横图的来源，和竖版封面分开
	BackdropAt int64  `json:"backdrop_at,omitempty"` // 上次核对横图的时间，未提供横图时也记下
	Updated    int64  `json:"updated"`               // 什么时候选定的，毫秒；封面的地址带着它
	// 下面这些不是每个来源都有：类型（最多几个）、评分（满分 10，0 表示没有）、一句话简介、片长（分钟）、国家（两位代码）、演职人员。
	Genres    []string `json:"genres,omitempty"`
	Rating    float64  `json:"rating,omitempty"`
	Tagline   string   `json:"tagline,omitempty"`
	Minutes   int      `json:"minutes,omitempty"`
	Countries []string `json:"countries,omitempty"`
	People    []Credit `json:"people,omitempty"`
	// 各季的分集标题、日期和片长，只有文件夹里有的那几季；EpisodesAt 是上次取的时间。
	Episodes   []Episode `json:"episodes,omitempty"`
	EpisodesAt int64     `json:"episodes_at,omitempty"`
	Filled     int64     `json:"filled,omitempty"` // 上次把资料取全的时间，0 是还没取全
	Wrote      []Wrote   `json:"wrote,omitempty"`  // Aleph 放进网盘的海报、横图和资料文件
	Gone       int64     `json:"gone,omitempty"`   // 从什么时候起在网盘里找不到，0 是还在
}

// CoverFile 是封面存成什么名字；没有封面时是空的。
func (it Info) CoverFile() string {
	if it.Cover != "" {
		return ImageFile(it.Cover)
	}
	return it.CoverOld
}

// Credit 是一部作品里的一位，排在前面的先显示。Job 是职务的代号（director、author 这类，界面上翻译），
// 演员没有 Job，Role 是饰演的角色名。
// 有编号（Ref）的人，名字和照片在人物库里。没有编号的才写在这里：漫画、小说的角色，和以前存的、还没补过编号的人。
type Credit struct {
	Ref      string `json:"ref,omitempty"`
	Role     string `json:"role,omitempty"`
	Job      string `json:"job,omitempty"`
	Name     string `json:"name,omitempty"`
	Photo    string `json:"photo,omitempty"`     // 照片的来源网址
	PhotoOld string `json:"photo_old,omitempty"` // 以前存的照片没记网址，这里是文件名
	About    string `json:"about,omitempty"`     // 角色的介绍
}

// Episode 是一集的资料。N 是跨季连着数的第几集，和 E 一样时是 0。
type Episode struct {
	S       int    `json:"s"`
	E       int    `json:"e"`
	N       int    `json:"n,omitempty"`
	Title   string `json:"title,omitempty"`
	About   string `json:"about,omitempty"` // 只保留旧资料中的值，新分集不采集简介。
	Date    string `json:"date,omitempty"`
	Minutes int    `json:"minutes,omitempty"`
}

// Wrote 是 Aleph 放进网盘的一个文件：相对作品所在目录的路径，和内容的 SHA-256。
// 换一部资料时先对一遍，内容还是当初写的那份才换掉。
type Wrote struct {
	Name string `json:"name"`
	Sum  string `json:"sum"`
}

// MaxPeople 是一部作品最多记几位演职人员：来源给的最多 16 位，再加上以前存的、对不上编号又带着照片的。
const MaxPeople = 32

// Infos 是数据目录里的全部资料。索引和人物库放在内存里，图片按需从盘上读。
type Infos struct {
	dir string
	// busy：取资料的全程拿着读锁，清理和恢复备份要写锁，所以不会在取资料的中途动手（见 Fetching）。
	busy   sync.RWMutex
	mu     sync.RWMutex
	m      map[string]Info
	people map[string]Person
	// 下面的索引由上面两样算出来，读入和每次保存以后重算。
	works     map[string][]string  // 人物编号 → 有这个人的作品
	used      map[string]Image     // 用着的图片的文件名
	backdrops map[[3]string]string // 连接、库目录和 TMDB 编号 → 已核对过横图的作品
	files     sync.Mutex           // 写图片、删图片时拿着
}

func infoKey(kind, dir, name string) string {
	h := sha256.Sum256([]byte(kind + "\x00" + dir + "\x00" + name))
	return hex.EncodeToString(h[:16])
}

// infoMigrations 和设置的 migrations 一样：只在末尾追加。
var infoMigrations = []func(raw map[string]any){
	// 1 → 2：封面和照片改成记来源网址。以前的没有网址，把文件名写进去接着用；不搬文件，也不联网。
	func(raw map[string]any) {
		items, _ := raw["items"].([]any)
		for _, x := range items {
			it, _ := x.(map[string]any)
			if it == nil {
				continue
			}
			text := func(k string) string { s, _ := it[k].(string); return s }
			key := infoKey(text("kind"), text("dir"), text("name"))
			if text("cover") != "" {
				it["cover_old"] = key + ".img"
			}
			delete(it, "cover")
			people, _ := it["people"].([]any)
			for n, y := range people {
				p, _ := y.(map[string]any)
				if p == nil {
					continue
				}
				if s, _ := p["photo"].(string); s != "" {
					p["photo_old"] = fmt.Sprintf("%s-p%d.img", key, n)
				}
				delete(p, "photo")
			}
		}
	},
	// 2 → 3：旧资料继续可见，但没有已核验的网盘归属。
	func(raw map[string]any) {
		items, _ := raw["items"].([]any)
		for _, x := range items {
			it, _ := x.(map[string]any)
			delete(it, "connection")
		}
	},
}

type infoFile struct {
	Version int    `json:"version"`
	Items   []Info `json:"items"`
}

// parseInfos 读一份索引，旧格式的先升级；upgraded 报告有没有升级过。
func parseInfos(b []byte, what string) (m map[string]Info, upgraded bool, err error) {
	var f infoFile
	from, err := upgrade(b, what, infoMigrations, &f)
	if err != nil {
		return nil, false, err
	}
	m = make(map[string]Info, len(f.Items))
	for _, it := range f.Items {
		m[infoKey(it.Kind, it.Dir, it.Name)] = it
	}
	return m, from != f.Version, nil
}

// OpenInfos 打开数据目录里的资料，目录不存在时创建。
func OpenInfos(data string) (*Infos, error) {
	dir := filepath.Join(data, "meta")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建资料目录：%w", err)
	}
	s := &Infos{dir: dir, m: map[string]Info{}, people: map[string]Person{}}
	b, err := os.ReadFile(filepath.Join(dir, "people.json"))
	if err == nil {
		s.people, err = parsePeople(b, "人物库")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读人物库：%w", err)
	}
	b, err = os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读资料索引：%w", err)
	}
	if err == nil {
		var upgraded bool
		if s.m, upgraded, err = parseInfos(b, "资料索引"); err != nil {
			return nil, err
		}
		if upgraded {
			if err := s.save(s.m, nil); err != nil {
				return nil, err
			}
		}
	}
	s.index()
	return s, nil
}

// Fetching 在取一部作品或一个人的资料期间占着，做完调用返回的函数。同一个协程里不要套着用。
func (s *Infos) Fetching() (done func()) {
	s.busy.RLock()
	return s.busy.RUnlock
}

func (s *Infos) file(m map[string]Info) infoFile {
	items := make([]Info, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		items = append(items, m[k])
	}
	return infoFile{Version: len(infoMigrations) + 1, Items: items}
}

// Get 返回一项的资料。里面的列表是共用的，不要改；要改用 Change。
func (s *Infos) Get(kind, dir, name string) (Info, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	it, ok := s.m[infoKey(kind, dir, name)]
	return it, ok
}

// VideoWithBackdrop 显示或补图时借用同一部剧其他季的横图或缺图记录，绝不按片名猜。
// 返回值仍是请求的那一季，不能用它整份覆盖原资料。
func (s *Infos) VideoWithBackdrop(libs Libraries, dir, name string) (Info, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	it, ok := s.m[infoKey("video", dir, name)]
	if !ok || it.Connection == "" || it.Source != "tmdb" || it.Backdrop != "" {
		return it, ok
	}
	for _, d := range libs.Video {
		if k := s.backdrops[[3]string{it.Connection, d, it.SourceID}]; k != "" {
			if other := s.m[k]; betterBackdrop(other, it) {
				it.Backdrop, it.BackdropAt = other.Backdrop, other.BackdropAt
			}
		}
	}
	return it, ok
}

func betterBackdrop(a, b Info) bool {
	if (a.Backdrop == "") != (b.Backdrop == "") {
		return a.Backdrop != ""
	}
	return a.BackdropAt > b.BackdropAt
}

// In 返回一个库目录里全部作品的资料，几类媒体都算。里面的列表是共用的，不要改。
func (s *Infos) In(dir string) (out []Info) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, it := range s.m {
		if it.Dir == dir {
			out = append(out, it)
		}
	}
	return out
}

// Change 在锁里改一项的资料。fn 拿到现在的那份（had 是 false 时还没有），改好以后返回要并进人物库的人；
// ok 是 false 就什么都不存。两边同时存时，后来的那个看得到前一个存好的样子，由 fn 决定要不要盖掉。
func (s *Infos) Change(kind, dir, name string, fn func(it *Info, had bool) (people []Person, ok bool)) (saved bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := infoKey(kind, dir, name)
	it, had := s.m[k]
	it.Genres, it.Countries, it.People = slices.Clone(it.Genres), slices.Clone(it.Countries), slices.Clone(it.People)
	it.Episodes, it.Wrote = slices.Clone(it.Episodes), slices.Clone(it.Wrote)
	people, ok := fn(&it, had)
	if !ok {
		return false, nil
	}
	it.Kind, it.Dir, it.Name = kind, dir, name
	if len(it.People) > MaxPeople {
		return false, errors.New("演职人员太多了")
	}
	next := maps.Clone(s.m)
	next[k] = it
	return true, s.commit(next, s.merged(people))
}

// Put 保存一项的资料，换掉以前的；people 是里面提到的人。
func (s *Infos) Put(it Info, people ...Person) error {
	_, err := s.Change(it.Kind, it.Dir, it.Name, func(now *Info, _ bool) ([]Person, bool) {
		*now = it
		return people, true
	})
	return err
}

// Delete 删掉一项的资料。人和图片是几部作品共用的，不当场删，留给每天的清理。
func (s *Infos) Delete(kind, dir, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.m)
	delete(next, infoKey(kind, dir, name))
	return s.commit(next, nil)
}

// Retitle 在改名以后把资料里的标题、年份和作者换成用户写的，空着的不动；没有资料时什么都不做。
func (s *Infos) Retitle(kind, dir, name, title, year, author string) error {
	_, err := s.Change(kind, dir, name, func(it *Info, had bool) ([]Person, bool) {
		if it.Title = title; year != "" {
			it.Year = year
		}
		if author != "" {
			it.Author = author
		}
		return nil, had
	})
	return err
}

// Renamed 在 dir 里的 old 改名成 name 以后，把它的资料换到新名字上，记着的文件名也跟着换。图片名和作品名无关，不用动。
func (s *Infos) Renamed(dir, old, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, hit := maps.Clone(s.m), false
	for key, v := range s.m {
		if v.Dir != dir {
			continue
		}
		was := v.Name
		if v.Name == old {
			v.Name = name
		}
		wrote := slices.Clone(v.Wrote)
		for i, w := range wrote {
			if w.Name == old { // 旁边的字幕、封面、资料文件各改各的名字
				wrote[i].Name = name
			} else if rest, ok := strings.CutPrefix(w.Name, old+"/"); ok && was == old {
				wrote[i].Name = name + "/" + rest
			}
		}
		if v.Name == was && slices.Equal(wrote, v.Wrote) {
			continue
		}
		v.Wrote, hit = wrote, true
		delete(next, key)
		next[infoKey(v.Kind, v.Dir, v.Name)] = v // 新名字上可能还留着早就删掉的那部的资料，换成现在这部的
	}
	if !hit {
		return nil
	}
	return s.commit(next, nil)
}

// commit 存下来并换上；people 是 nil 时人物库没变。先写人物库再写索引：中间断电最多多出没人用的人，不会有找不到人的作品。
func (s *Infos) commit(m map[string]Info, people map[string]Person) error {
	if err := s.save(m, people); err != nil {
		return err
	}
	s.m = m
	if people != nil {
		s.people = people
	}
	s.index()
	return nil
}

func (s *Infos) save(m map[string]Info, people map[string]Person) error {
	if people != nil {
		if err := s.savePeople(people); err != nil {
			return err
		}
	}
	b, err := json.Marshal(s.file(m))
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(s.dir, "index.json"), b); err != nil {
		return fmt.Errorf("写资料：%w", err)
	}
	return nil
}

// index 重算谁在哪些作品里、哪些图片用着。
func (s *Infos) index() {
	s.works, s.used = map[string][]string{}, map[string]Image{}
	s.backdrops = map[[3]string]string{}
	use := func(url, old string, cover bool) {
		f := old
		if url != "" {
			f = ImageFile(url)
		}
		if f != "" {
			s.used[f] = Image{URL: url, Cover: cover || s.used[f].Cover}
		}
	}
	for k, it := range s.m {
		if it.Kind == "video" && it.Source == "tmdb" && it.Connection != "" && it.Gone == 0 && (it.Backdrop != "" || it.BackdropAt != 0) {
			id := [3]string{it.Connection, it.Dir, it.SourceID}
			if prev := s.backdrops[id]; prev == "" || betterBackdrop(it, s.m[prev]) {
				s.backdrops[id] = k
			}
		}
		use(it.Cover, it.CoverOld, true)
		use(it.Backdrop, "", true)
		for _, c := range it.People {
			if c.Ref == "" {
				use(c.Photo, c.PhotoOld, false)
				continue
			}
			if list := s.works[c.Ref]; !slices.Contains(list, k) {
				s.works[c.Ref] = append(list, k)
			}
			use(s.people[c.Ref].Photo, c.PhotoOld, false)
		}
	}
}
