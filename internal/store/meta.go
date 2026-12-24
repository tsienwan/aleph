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
	"sync"
)

// Info 是联网查到、由所有者选定的一项媒体的资料：标题、年份、简介和封面。
// 存在数据目录的 meta 文件夹里，不写回 Lumibox，所以只读的 Lumibox 令牌也能用。
type Info struct {
	Kind     string `json:"kind"`
	Dir      string `json:"dir"`
	Name     string `json:"name"`
	Source   string `json:"source"` // tmdb、bangumi 或 openlibrary
	SourceID string `json:"source_id"`
	Title    string `json:"title"`
	Year     string `json:"year"`
	Overview string `json:"overview"`
	Cover    string `json:"cover"` // 封面的内容类型；为空表示没有封面
	Updated  int64  `json:"updated"`
	// 下面这些不是每个来源都有：类型（最多几个）、评分（满分 10，0 表示没有）、一句话简介、演职人员。
	Genres  []string `json:"genres,omitempty"`
	Rating  float64  `json:"rating,omitempty"`
	Tagline string   `json:"tagline,omitempty"`
	People  []Person `json:"people,omitempty"`
}

// Person 是演职人员里的一位。Job 是职务的代号（director、author 这类，界面上翻译），
// 演员没有 Job，Role 是饰演的角色名。Photo 是照片的内容类型，为空表示没有照片。
type Person struct {
	Name  string `json:"name"`
	Role  string `json:"role,omitempty"`
	Job   string `json:"job,omitempty"`
	Photo string `json:"photo,omitempty"`
}

// MaxPeople 是一项最多存几位演职人员。
const MaxPeople = 16

// Infos 是数据目录里的全部资料。索引放在内存里，封面图片按需从盘上读。
type Infos struct {
	dir string
	mu  sync.RWMutex
	m   map[string]Info
}

func infoKey(kind, dir, name string) string {
	h := sha256.Sum256([]byte(kind + "\x00" + dir + "\x00" + name))
	return hex.EncodeToString(h[:16])
}

// OpenInfos 打开数据目录里的资料，目录不存在时创建。
func OpenInfos(data string) (*Infos, error) {
	dir := filepath.Join(data, "meta")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建资料目录：%w", err)
	}
	s := &Infos{dir: dir, m: map[string]Info{}}
	b, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读资料索引：%w", err)
	}
	if s.m, err = parseInfos(b); err != nil {
		return nil, err
	}
	return s, nil
}

type infoFile struct {
	Version int    `json:"version"`
	Items   []Info `json:"items"`
}

func parseInfos(b []byte) (map[string]Info, error) {
	var f infoFile
	if err := json.Unmarshal(b, &f); err != nil || f.Version != 1 {
		return nil, errors.New("资料索引损坏或版本不对")
	}
	m := make(map[string]Info, len(f.Items))
	for _, it := range f.Items {
		m[infoKey(it.Kind, it.Dir, it.Name)] = it
	}
	return m, nil
}

func (s *Infos) file(m map[string]Info) infoFile {
	items := make([]Info, 0, len(m))
	for _, v := range m {
		items = append(items, v)
	}
	return infoFile{Version: 1, Items: items}
}

// Get 返回一项的资料。
func (s *Infos) Get(kind, dir, name string) (Info, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	it, ok := s.m[infoKey(kind, dir, name)]
	return it, ok
}

// CoverPath 返回一项封面图片在盘上的位置。
func (s *Infos) CoverPath(kind, dir, name string) string {
	return filepath.Join(s.dir, infoKey(kind, dir, name)+".img")
}

// PhotoPath 返回一项第 n 位演职人员的照片在盘上的位置。
func (s *Infos) PhotoPath(kind, dir, name string, n int) string {
	return filepath.Join(s.dir, fmt.Sprintf("%s-p%d.img", infoKey(kind, dir, name), n))
}

// Put 保存一项的资料；cover 为 nil 时不改封面图片（也不删）。
// photos 和 it.People 一一对应，没有照片的那位是 nil；以前存的多出来的照片会删掉。
func (s *Infos) Put(it Info, cover []byte, photos [][]byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := infoKey(it.Kind, it.Dir, it.Name)
	if len(it.People) > MaxPeople || len(photos) > len(it.People) {
		return errors.New("演职人员太多了")
	}
	if cover != nil {
		if err := writeAtomic(filepath.Join(s.dir, k+".img"), cover); err != nil {
			return fmt.Errorf("写资料：%w", err)
		}
	}
	for n := 0; n < MaxPeople; n++ {
		p := filepath.Join(s.dir, fmt.Sprintf("%s-p%d.img", k, n))
		if n < len(photos) && photos[n] != nil {
			if err := writeAtomic(p, photos[n]); err != nil {
				return fmt.Errorf("写资料：%w", err)
			}
		} else {
			os.Remove(p)
		}
	}
	next := make(map[string]Info, len(s.m)+1)
	for key, v := range s.m {
		next[key] = v
	}
	next[k] = it
	if err := s.save(next); err != nil {
		return err
	}
	s.m = next
	return nil
}

// Delete 删掉一项的资料和封面。
func (s *Infos) Delete(kind, dir, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := infoKey(kind, dir, name)
	next := make(map[string]Info, len(s.m))
	for key, v := range s.m {
		if key != k {
			next[key] = v
		}
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.m = next
	os.Remove(filepath.Join(s.dir, k+".img"))
	for n := 0; n < MaxPeople; n++ {
		os.Remove(filepath.Join(s.dir, fmt.Sprintf("%s-p%d.img", k, n)))
	}
	return nil
}

// Renamed 在 dir 里的 old 改名成 name 以后，把它的资料和图片换到新名字上。
func (s *Infos) Renamed(dir, old, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.m)
	moved := map[string]string{}
	for key, v := range s.m {
		if v.Dir == dir && v.Name == old {
			v.Name = name
			moved[key] = infoKey(v.Kind, v.Dir, v.Name)
			delete(next, key)
			next[moved[key]] = v // 新名字上可能还留着早就删掉的那部的资料，换成现在这部的
		}
	}
	if len(moved) == 0 {
		return nil
	}
	for from, to := range moved {
		os.Rename(filepath.Join(s.dir, from+".img"), filepath.Join(s.dir, to+".img"))
		for n := 0; n < MaxPeople; n++ {
			os.Rename(filepath.Join(s.dir, fmt.Sprintf("%s-p%d.img", from, n)), filepath.Join(s.dir, fmt.Sprintf("%s-p%d.img", to, n)))
		}
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.m = next
	return nil
}

func (s *Infos) save(m map[string]Info) error {
	b, err := json.MarshalIndent(s.file(m), "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(s.dir, "index.json"), b); err != nil {
		return fmt.Errorf("写资料：%w", err)
	}
	return nil
}
