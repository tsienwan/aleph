package store

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
)

// 人物库：导演、演员、作者这些真人，一个人只存一份，作品里只引用编号。
// 编号是来源加这个来源里的编号（tmdb:900101、bangumi:4455、openlibrary:OL12345A）。
// 同名不同人很常见，所以只认编号，不按名字合并；同一个人在两个来源里算两个。
// 漫画、小说的角色属于作品，不在这里。

// Person 是一个人。生平第一次点开这个人时才取：Read 是上次取的时间，0 是没取过。
type Person struct {
	Ref   string `json:"ref"`
	Name  string `json:"name"`
	Photo string `json:"photo,omitempty"` // 照片的来源网址
	Born  string `json:"born,omitempty"`
	Died  string `json:"died,omitempty"`
	Place string `json:"place,omitempty"`
	// Bios 是各种语言的生平，键是 zh-CN、en 这类；来源没说是哪种语言的键是空的
	Bios map[string]string `json:"bios,omitempty"`
	Read int64             `json:"read,omitempty"`
}

var peopleMigrations = []func(raw map[string]any){}

type peopleFile struct {
	Version int      `json:"version"`
	Items   []Person `json:"items"`
}

func parsePeople(b []byte, what string) (map[string]Person, error) {
	var f peopleFile
	if _, err := upgrade(b, what, peopleMigrations, &f); err != nil {
		return nil, err
	}
	m := make(map[string]Person, len(f.Items))
	for _, p := range f.Items {
		m[p.Ref] = p
	}
	return m, nil
}

func filePeople(m map[string]Person) peopleFile {
	f := peopleFile{Version: len(peopleMigrations) + 1, Items: make([]Person, 0, len(m))}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		f.Items = append(f.Items, m[k])
	}
	return f
}

func (s *Infos) savePeople(m map[string]Person) error {
	b, err := json.Marshal(filePeople(m))
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(s.dir, "people.json"), b); err != nil {
		return fmt.Errorf("写人物库：%w", err)
	}
	return nil
}

// merged 把新取到的人并进现在的人物库，没有变化时返回 nil。已经有的只更新名字和照片，不碰生平；
// 新的没有照片时留着旧的。
func (s *Infos) merged(people []Person) map[string]Person {
	var next map[string]Person
	for _, p := range people {
		if p.Ref == "" {
			continue
		}
		if next == nil {
			next = maps.Clone(s.people)
		}
		old, had := next[p.Ref]
		if had {
			if p.Name != "" {
				old.Name = p.Name
			}
			if p.Photo != "" {
				old.Photo = p.Photo
			}
			p = old
		}
		next[p.Ref] = p
	}
	same := func(a, b Person) bool { return a.Name == b.Name && a.Photo == b.Photo }
	if next == nil || maps.EqualFunc(next, s.people, same) {
		return nil
	}
	return next
}

// Person 返回人物库里的一个人。
func (s *Infos) Person(ref string) (Person, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.people[ref]
	return p, ok
}

// Learn 更新一个人的生平这些；这个人已经被清掉时什么都不做。
func (s *Infos) Learn(ref string, fn func(p *Person)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.people[ref]
	if !ok {
		return nil
	}
	p.Bios = maps.Clone(p.Bios)
	fn(&p)
	p.Ref = ref
	next := maps.Clone(s.people)
	next[ref] = p
	if err := s.savePeople(next); err != nil {
		return err
	}
	s.people = next
	s.index()
	return nil
}

// WorksOf 返回有这个人的作品。
func (s *Infos) WorksOf(ref string) []Info {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Info, 0, len(s.works[ref]))
	for _, k := range s.works[ref] {
		out = append(out, s.m[k])
	}
	return out
}

// Shown 是给页面看的一位：名字和照片已经从人物库里接上。File 是照片的文件名，没有照片时是空的。
type Shown struct {
	Credit
	File string
}

// Cast 按顺序返回一部作品里的人。人物库里找不到的跳过，lost 是 true，要重新取一次。
func (s *Infos) Cast(it Info) (list []Shown, lost bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range it.People {
		if c.Ref != "" {
			p, ok := s.people[c.Ref]
			if !ok {
				lost = true
				continue
			}
			c.Name, c.Photo = p.Name, p.Photo
		}
		x := Shown{Credit: c, File: c.PhotoOld}
		if c.Photo != "" {
			x.File = ImageFile(c.Photo)
		}
		list = append(list, x)
	}
	return list, lost
}
