package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// 资料里的图片：封面、人物和角色的照片，都平铺在 meta 文件夹里，文件名由来源网址算出来。
// 同一个网址不管从哪部作品来都是同一个文件；网站换了照片，网址会变，自然是新文件。
// 以前存的没有网址，文件名是“作品的键.img”和“作品的键-p3.img”，原样接着用。

// Image 是一张用着的图片。URL 为空的是以前存的，取不回来；Cover 是封面，不算进照片的占用里。
type Image struct {
	URL   string
	Cover bool
}

// ImageName 是图片文件名的写法，不能带路径。
var ImageName = regexp.MustCompile(`^[0-9a-f]{32}(-p\d{1,2})?\.img$`)

// imageTouch 是最后看的时间多久记一次，免得每看一张图都写盘。
const imageTouch = 24 * time.Hour

// ImageFile 是一个网址的图片存成什么名字。
func ImageFile(url string) string {
	h := sha256.Sum256([]byte(url))
	return hex.EncodeToString(h[:16]) + ".img"
}

// Image 查一张图片是不是有作品或者人用着。
func (s *Infos) Image(file string) (Image, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	im, ok := s.used[file]
	return im, ok
}

// HasImage 报告一张图片在不在盘上。
func (s *Infos) HasImage(file string) bool {
	if !ImageName.MatchString(file) {
		return false
	}
	_, err := os.Stat(filepath.Join(s.dir, file))
	return err == nil
}

// ReadImage 读一张图片，顺手记下它刚看过。
func (s *Infos) ReadImage(file string) ([]byte, error) {
	if !ImageName.MatchString(file) {
		return nil, os.ErrNotExist
	}
	p := filepath.Join(s.dir, file)
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > imageTouch {
		now := time.Now()
		os.Chtimes(p, now, now)
	}
	return b, nil
}

// PutImage 存下一张图片。
func (s *Infos) PutImage(file string, b []byte) error {
	if !ImageName.MatchString(file) {
		return fmt.Errorf("图片的名字不对")
	}
	s.files.Lock()
	defer s.files.Unlock()
	if err := writeAtomic(filepath.Join(s.dir, file), b); err != nil {
		return fmt.Errorf("写图片：%w", err)
	}
	return nil
}

// Carry 把以前存的、没有编号的人接到新取的名单上，在 Change 里用。
// 名字对得上的：他的旧照片改名成网址算出来的名字直接用，不用重下；库里已经有这张的，旧文件留给清理；
// 来源没有照片的，接着用旧的那张。对不上而又带着照片的那位留在后面，不丢。
// 改完名、写索引之前断电也不要紧：下次再接的时候，那张图已经在新名字上了。
func (s *Infos) Carry(old, next []Credit, people []Person) []Credit {
	who := map[string]Person{}
	for _, p := range people {
		who[p.Ref] = p
	}
	for _, o := range old {
		if o.PhotoOld == "" {
			continue
		}
		at, twins := -1, 0 // 最像的那一位；同名同职务的有几位时说不准照片是谁的
		for i, n := range next {
			if n.Ref != "" {
				n.Name = who[n.Ref].Name
			}
			if o.Ref != "" && o.Ref != n.Ref || o.Ref == "" && o.Name != n.Name {
				continue
			}
			if same := n.Job == o.Job; at < 0 || same && next[at].Job != o.Job {
				at, twins = i, 0
			} else if same {
				twins++
			}
		}
		if at < 0 {
			if len(next) < MaxPeople {
				next = append(next, o)
			}
			continue
		}
		if twins > 0 {
			continue
		}
		n := &next[at]
		url := n.Photo
		if n.Ref != "" {
			url = who[n.Ref].Photo
		}
		if url == "" {
			n.PhotoOld = o.PhotoOld
		} else if to := ImageFile(url); !s.HasImage(to) && s.HasImage(o.PhotoOld) {
			s.files.Lock()
			os.Rename(filepath.Join(s.dir, o.PhotoOld), filepath.Join(s.dir, to))
			s.files.Unlock()
		}
	}
	return next
}
