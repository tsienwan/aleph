package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 封面取过一次就在 Aleph 这边存一份，下次不用再找 Lumibox 要。漫画的封面是压缩包里的第一页，常有好几兆，
// 一屏几十张，在外面用手机打开会很慢，所以大的先缩小再存。存着的按“文件加修改时间”认，原图换了会重新取；
// 总大小超过上限时先删最久没用过的。
const (
	coverWidth    = 800        // 存下的封面最宽多少像素
	coverSmall    = 120 << 10  // 不超过这么大的不用缩，原样存
	coverPixels   = 60_000_000 // 太大的图不解开
	coverStoreMax = 400 << 20  // 存着的封面一共最多占多少空间
	coverTouch    = 24 * time.Hour
)

var coverSpec = shrinkSpec{slot: make(chan struct{}, 2), width: coverWidth, tall: 2, quality: 82, pixels: coverPixels}

type coverStore struct {
	dir string
	mu  sync.Mutex
	n   int // 上次清理之后又存了多少张
}

func newCoverStore(dir string) *coverStore {
	s := &coverStore{dir: dir}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Printf("封面存不到本机，每次都从 Lumibox 取：%v", err)
		s.dir = ""
		return s
	}
	go s.prune()
	return s
}

// key 是一张封面存下来的名字：哪个 Lumibox 上的哪个文件、什么时候改过。
func (s *coverStore) key(base, file, version string) string {
	if s.dir == "" || version == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(base + "\x00" + file + "\x00" + version))
	return hex.EncodeToString(sum[:16])
}

func (s *coverStore) has(key string) bool {
	if key == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(s.dir, key))
	return err == nil
}

// get 读一张存着的封面，顺手记下它刚用过。
func (s *coverStore) get(key string) ([]byte, string, bool) {
	if key == "" {
		return nil, "", false
	}
	p := filepath.Join(s.dir, key)
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, "", false
	}
	ctype := imageType(b)
	if ctype == "" {
		os.Remove(p) // 没写完整的
		return nil, "", false
	}
	if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > coverTouch {
		now := time.Now()
		os.Chtimes(p, now, now)
	}
	return b, ctype, true
}

// put 把刚取来的一张缩小、存下，返回要发给浏览器的内容。缩不了的原样发，不认识的格式不存。
func (s *coverStore) put(ctx context.Context, key string, raw []byte, mime, ffmpeg string) ([]byte, string) {
	return s.putSized(ctx, key, raw, mime, ffmpeg, coverWidth)
}

func (s *coverStore) putSized(ctx context.Context, key string, raw []byte, mime, ffmpeg string, width int) ([]byte, string) {
	if len(raw) > coverSmall {
		spec := coverSpec
		spec.width = width
		if b, m, err := shrink(ctx, raw, mime, ffmpeg, spec); err == nil && len(b) < len(raw) {
			raw, mime = b, m
		}
	}
	if key == "" || imageType(raw) == "" {
		return raw, mime
	}
	p := filepath.Join(s.dir, key)
	tmp, err := os.CreateTemp(s.dir, ".new-*")
	if err != nil {
		return raw, mime
	}
	_, err = tmp.Write(raw)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp.Name(), p)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return raw, mime
	}
	s.mu.Lock()
	s.n++
	due := s.n >= 100
	if due {
		s.n = 0
	}
	s.mu.Unlock()
	if due {
		go s.prune()
	}
	return raw, mime
}

func (s *coverStore) prune() { s.pruneTo(coverStoreMax) }

// pruneTo 清掉没写完的临时文件；总大小超过 limit 时从最久没用过的删起，删到八成。
func (s *coverStore) pruneTo(limit int64) {
	list, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	type file struct {
		name string
		size int64
		at   time.Time
	}
	files, total := []file{}, int64(0)
	for _, e := range list {
		st, err := e.Info()
		if err != nil || st.IsDir() {
			continue
		}
		if strings.HasPrefix(e.Name(), ".new-") {
			if time.Since(st.ModTime()) > time.Hour {
				os.Remove(filepath.Join(s.dir, e.Name()))
			}
			continue
		}
		files = append(files, file{e.Name(), st.Size(), st.ModTime()})
		total += st.Size()
	}
	if total <= limit {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
	for _, f := range files {
		if total <= limit/5*4 {
			return
		}
		if os.Remove(filepath.Join(s.dir, f.name)) == nil {
			total -= f.size
		}
	}
}

// imageType 按内容认图片格式；不是浏览器能直接显示的那几种时为空。
func imageType(b []byte) string {
	switch t := http.DetectContentType(b); t {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		return t
	}
	return ""
}

func writeCover(w http.ResponseWriter, b []byte, ctype string) {
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Cache-Control", "private, max-age=604800, immutable") // 地址里带着修改时间，内容变了地址也会变
	h.Set("Content-Length", strconv.Itoa(len(b)))
	w.Write(b)
}
