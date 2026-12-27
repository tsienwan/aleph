package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 资料里的图片：封面、演职人员和角色的照片。资料里只记来源网址，图片在后台取，取到放在 meta 文件夹里；
// 看到哪张、盘上没有时当场去取。浏览器只和 Aleph 要，不直接访问资料网站。

const (
	maxMetaImage = 8 << 20
	maxPhoto     = 2 << 20
	imageSlots   = 4 // 整个 Aleph 同时下几张
	imageTry     = 20 * time.Second
	imageDown    = 10 * time.Minute // 一个图片网站连不上，多久以后再试
	imageMissing = 24 * time.Hour   // 网站说没有这一张，多久以后再试
)

// imageWait 是页面要一张还没有的图时最多等多久：等太久会占满浏览器的连接，页面上别的请求也跟着等。测试里会改短。
var imageWait = 3 * time.Second

// flights 让同一件事同一时间只做一次：做到一半时又有人要，就等前面那个的结果。
type flights struct {
	mu sync.Mutex
	m  map[string]chan struct{}
}

// do 在后台做 fn，返回做完时关上的通道；同一个 key 的正在做时不再做一遍。
func (f *flights) do(key string, fn func()) <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ch := f.m[key]; ch != nil {
		return ch
	}
	if f.m == nil {
		f.m = map[string]chan struct{}{}
	}
	ch := make(chan struct{})
	f.m[key] = ch
	go func() {
		defer func() {
			f.mu.Lock()
			delete(f.m, key)
			f.mu.Unlock()
			close(ch)
		}()
		fn()
	}()
	return ch
}

// now 返回正在做的那件事的通道；没有在做时是 nil。
func (f *flights) now(key string) <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ch := f.m[key]; ch != nil {
		return ch
	}
	return nil
}

// waitFor 等 ch 关上，最多等 d；ctx 结束也不等了。
func waitFor(ctx context.Context, ch <-chan struct{}, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ch:
	case <-t.C:
	case <-ctx.Done():
	}
}

// rests 记着哪些东西在什么时候以前不用再试。只在内存里，重启以后重新试。
type rests struct {
	mu sync.Mutex
	m  map[string]time.Time
}

func (r *rests) until(key string, d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for k, t := range r.m {
		if t.Before(now) {
			delete(r.m, k)
		}
	}
	if r.m == nil {
		r.m = map[string]time.Time{}
	}
	r.m[key] = now.Add(d)
}

// claim 占住 key，d 以内别人都占不到；已经有人占着时返回 false。
func (r *rests) claim(key string, d time.Duration) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if now.Before(r.m[key]) {
		return false
	}
	for k, t := range r.m {
		if t.Before(now) {
			delete(r.m, k)
		}
	}
	if r.m == nil {
		r.m = map[string]time.Time{}
	}
	r.m[key] = now.Add(d)
	return true
}

func (r *rests) resting(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return time.Now().Before(r.m[key])
}

func (r *rests) clear(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.m, key)
}

// pictures 取资料里的图片。
type pictures struct {
	infos *store.Infos
	slots chan struct{}
	fly   flights
	rest  rests // 键是连不上的网站（host:…），或者网站上没有的那一张的文件名
}

var fetched = func() <-chan struct{} { ch := make(chan struct{}); close(ch); return ch }()

// want 要一张图：盘上有、或者现在不用试的马上返回；有人在下就等他的；都没有才下。
// 下的过程不跟着页面走，页面关了照样下完。now 为真时不管前一阵有没有失败过，这次都试。
func (p *pictures) want(raw string, limit int64, now bool) <-chan struct{} {
	u, err := url.Parse(raw)
	if err != nil || raw == "" {
		return fetched
	}
	file, host := store.ImageFile(raw), "host:"+u.Host
	skip := func() bool { return !now && (p.rest.resting(host) || p.rest.resting(file)) }
	if p.infos.HasImage(file) || skip() {
		return fetched
	}
	return p.fly.do(file, func() {
		p.slots <- struct{}{}
		defer func() { <-p.slots }()
		if p.infos.HasImage(file) || skip() { // 排队的时候前面的刚发现连不上
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), imageTry)
		defer cancel()
		b, _, err := fetchImage(ctx, raw, limit)
		switch {
		case err == nil:
			p.rest.clear(host)
			p.infos.PutImage(file, b)
		case errors.Is(err, errImageDown):
			p.rest.until(host, imageDown)
		default:
			p.rest.until(file, imageMissing)
		}
	})
}

// prefetch 在后台把一部作品里人的照片取好。
func (p *pictures) prefetch(it store.Info) {
	cast, _ := p.infos.Cast(it)
	for _, c := range cast {
		p.want(c.Photo, maxPhoto, false)
	}
}

// errImageDown 表示图片网站这会儿连不上或者不给，过一阵再试；别的错误是这一张本身不行。
var errImageDown = errors.New("连不上图片网站")

// fetchImage 下载一张图片：只从允许的主机下载，有大小上限，是不是图片看内容，不信对方说的类型。
func fetchImage(ctx context.Context, raw string, limit int64) ([]byte, string, error) {
	u, err := url.Parse(raw)
	if err != nil || !imageHostOK(u) {
		return nil, "", errors.New("不认识的图片地址")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", metaUA)
	res, err := metaClient.Do(req)
	if err != nil {
		return nil, "", errImageDown
	}
	defer res.Body.Close()
	if res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests {
		return nil, "", errImageDown
	}
	if res.StatusCode != http.StatusOK {
		return nil, "", errors.New("没有这张图")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, "", errImageDown
	}
	ctype := imageType(b)
	if int64(len(b)) > limit || ctype == "" {
		return nil, "", errors.New("不是可用的图片")
	}
	return b, ctype, nil
}

// imageURL 是资料里一张图片的地址；没有图片时是空的。
func imageURL(file string) string {
	if file == "" {
		return ""
	}
	return "/api/v1/meta/image?" + url.Values{"f": {file}}.Encode()
}

// metaImage 发资料里的一张图：只发有作品用着的，所以不会变成替人随便下东西的口子。
// 还没取到、取不到的回 404，页面留着名字的第一个字。
func (a *lb) metaImage(w http.ResponseWriter, r *http.Request) {
	if a.o.Infos != nil && a.serveImage(w, r, r.URL.Query().Get("f")) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.NotFound(w, r)
}

// serveImage 发一张用着的图片，盘上没有就当场去取，等一小会儿；没有时返回 false，什么都没写。
func (a *lb) serveImage(w http.ResponseWriter, r *http.Request, file string) bool {
	im, ok := a.o.Infos.Image(file)
	if !ok {
		return false
	}
	if a.sendImage(w, file) {
		return true
	}
	if im.URL == "" {
		return false // 以前存的，没记网址，取不回来
	}
	limit := int64(maxPhoto)
	if im.Cover {
		limit = maxMetaImage
	}
	waitFor(r.Context(), a.pics.want(im.URL, limit, false), imageWait)
	return a.sendImage(w, file)
}

// sendImage 发一张存着的图片；没有时返回 false。文件名由来源网址算出来，内容不会变，可以一直缓存。
func (a *lb) sendImage(w http.ResponseWriter, file string) bool {
	b, err := a.o.Infos.ReadImage(file)
	if err != nil {
		return false
	}
	ctype := savedType(b)
	if ctype == "" {
		return false
	}
	writeCover(w, b, ctype)
	return true
}

// savedType 认存着的图片是什么格式：现在只收 imageType 认识的那几种，以前还存过 AVIF 和 BMP。
func savedType(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("BM")):
		return "image/bmp"
	case len(b) > 12 && string(b[4:12]) == "ftypavif":
		return "image/avif"
	}
	return imageType(b)
}

// serveInfoCover 发联网查来的封面。没有选过封面时 none 是 true；选过、这会儿还没取到时两个都是 false，
// 先用 Lumibox 里的顶着。
func (a *lb) serveInfoCover(w http.ResponseWriter, r *http.Request, kind, dir, name string) (served, none bool) {
	if a.o.Infos == nil {
		return false, true
	}
	info, _ := a.o.Infos.Get(kind, dir, name)
	if info.Connection != "" && info.Connection != a.o.Store.Lumibox().Connection {
		return false, true
	}
	file := info.CoverFile()
	if file == "" {
		return false, true
	}
	return a.serveImage(w, r, file), false
}

// noStore 让后面写出去的响应不被浏览器缓存：封面的地址认的是选好的那张，临时顶着的不能存下来。
type noStore struct {
	http.ResponseWriter
	sent bool
}

func (n *noStore) WriteHeader(code int) {
	n.sent = true
	n.Header().Set("Cache-Control", "no-store")
	n.ResponseWriter.WriteHeader(code)
}

func (n *noStore) Write(b []byte) (int, error) {
	if !n.sent {
		n.WriteHeader(http.StatusOK)
	}
	return n.ResponseWriter.Write(b)
}
