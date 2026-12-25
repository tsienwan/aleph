// Package indexer 用所有者自己的资源索引（Prowlarr、Jackett，或任何 Torznab 接口）按名字找资源。
//
// Aleph 不自带任何来源：搜哪些站点、有没有权限，都由所有者在自己的索引服务里定。
// 索引给的下载链接里常常带着它的密钥，所以链接只留在后端，不返回给浏览器，也不交给别的服务。
package indexer

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/httpx"
)

// 两种接口：Prowlarr 自己的搜索接口（一次搜所有站点），和 Torznab（Jackett，或单个站点）。
const (
	Prowlarr = "prowlarr"
	Torznab  = "torznab"
)

const (
	maxReply   = 16 << 20
	maxTorrent = 8 << 20 // Lumibox 也只收这么大的种子文件
	maxItems   = 100
)

// Error 是索引服务的错误。Status 是 0 表示连不上。
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Client 访问一个索引服务。
type Client struct {
	base, key, kind string
	hc              *http.Client
}

// New 返回一个客户端；base 要先用 CleanURL 整理过，kind 由 Detect 认出。
func New(base, key, kind string) *Client {
	// 索引要挨个去问各个站点，慢的要半分钟以上
	return &Client{base: base, key: key, kind: kind, hc: httpx.Client(55 * time.Second)}
}

// CleanURL 整理地址：要用 https；本机、内网地址和不带点的主机名（同一个 Docker 网络里的容器名）可以用 http。
func CleanURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New("地址格式不对，应该像 http://192.0.2.10:9696")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("地址里不要带账号、密钥或 # 片段，密钥填在下面")
	}
	host := u.Hostname()
	private := host == "localhost" || !strings.Contains(host, ".") && !strings.Contains(host, ":")
	if ip := net.ParseIP(host); ip != nil {
		private = ip.IsLoopback() || ip.IsPrivate()
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && private) {
		return "", errors.New("地址必须是 https（只有本机、内网地址和容器名可以用 http），否则密钥会在明文连接上发出去")
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(u.EscapedPath(), "/"), nil
}

// Detect 认出地址背后是哪一种接口，顺便确认密钥能用。返回整理好的地址和种类。
func Detect(ctx context.Context, base, key string) (string, string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", "", err
	}
	if u.Path != "" {
		// 带着路径：多半是从 Jackett、Prowlarr 复制的单个 Torznab 地址
		c := New(base, key, Torznab)
		if err := c.caps(ctx); err == nil || !strings.Contains(err.Error(), "404") {
			return base, Torznab, err
		}
	}
	p := New(base, key, Prowlarr)
	var status struct {
		App string `json:"appName"`
	}
	err = p.getJSON(ctx, "/api/v1/system/status", nil, &status)
	if err == nil && strings.EqualFold(status.App, "Prowlarr") {
		return base, Prowlarr, nil
	}
	var e *Error
	if errors.As(err, &e) && (e.Status == 0 || e.Status == http.StatusUnauthorized) {
		return "", "", err
	}
	all := base + "/api/v2.0/indexers/all/results/torznab"
	if err := New(all, key, Torznab).caps(ctx); err != nil {
		if errors.As(err, &e) && e.Status == http.StatusUnauthorized {
			return "", "", err
		}
		return "", "", &Error{Status: http.StatusNotFound, Message: "这个地址上没找到 Prowlarr、Jackett 或 Torznab 接口"}
	}
	return all, Torznab, nil
}

// Item 是找到的一条资源。Link 是磁力链或索引服务上的种子文件地址，只在后端用。
type Item struct {
	Title    string
	Size     int64
	Seeders  int
	Source   string // 哪个站点
	At       int64
	Link     string
	Cats     []int // 索引给的分类编号（Newznab 的编法：2xxx 电影，5xxx 剧集……），没给就是空的
	infohash string
}

// SameResourceKey 只用于服务端提示重复选择。没有稳定种子编号时，来源、完整标题和大小
// 一致也提示用户核对，避免站点每次生成新下载地址就误以为是新任务。
func (it Item) SameResourceKey() string {
	if len(it.infohash) == 40 || len(it.infohash) == 64 {
		return "hash:" + it.infohash
	}
	return fmt.Sprintf("item:%s\x00%s\x00%d", it.Source, it.Title, it.Size)
}

func (it *Item) addCat(n int) {
	if n > 0 && len(it.Cats) < 16 && !slices.Contains(it.Cats, n) {
		it.Cats = append(it.Cats, n)
	}
}

// Search 按名字找，按做种人数从多到少排。
func (c *Client) Search(ctx context.Context, q string) ([]Item, error) {
	var items []Item
	var err error
	if c.kind == Prowlarr {
		items, err = c.prowlarr(ctx, q)
	} else {
		items, err = c.torznab(ctx, q)
	}
	if err != nil {
		return nil, err
	}
	out, seen := []Item{}, map[string]bool{}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Seeders > items[j].Seeders })
	for _, it := range items {
		it.Link = c.secure(it.Link)
		if !c.usable(it.Link) {
			it.Link = ""
			if len(it.infohash) == 40 {
				it.Link = "magnet:?xt=urn:btih:" + it.infohash + "&dn=" + url.QueryEscape(it.Title)
			}
		}
		// 同一个种子在几个站点上都有：只留做种最多的那条
		k := it.infohash
		if k == "" {
			k = it.Title + "\x00" + strconv.FormatInt(it.Size, 10)
		}
		if it.Link == "" || it.Title == "" || seen[k] {
			continue
		}
		seen[k] = true
		if out = append(out, it); len(out) == maxItems {
			break
		}
	}
	return out, nil
}

// secure：索引填的是 https，给的却是同一台主机的 http 下载地址（反向代理后面常这样），改回 https，
// 否则地址里的密钥会在明文连接上发出去。
func (c *Client) secure(link string) string {
	u, err := url.Parse(link)
	b, _ := url.Parse(c.base)
	if err == nil && b != nil && b.Scheme == "https" && u.Scheme == "http" && strings.EqualFold(u.Host, b.Host) {
		u.Scheme = "https"
		return u.String()
	}
	return link
}

// usable 报告一个链接能不能用：磁力链，或者就在索引服务自己上面的地址（别的地址不去访问）。
func (c *Client) usable(link string) bool {
	if strings.HasPrefix(strings.ToLower(link), "magnet:?") {
		return len(link) <= 8192 && !strings.ContainsAny(link, " \t\r\n\x00")
	}
	u, err := url.Parse(link)
	b, _ := url.Parse(c.base)
	return err == nil && b != nil && (u.Scheme == "https" || u.Scheme == "http" && b.Scheme == "http") && strings.EqualFold(u.Host, b.Host)
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func (c *Client) prowlarr(ctx context.Context, q string) ([]Item, error) {
	var list []struct {
		Title    string `json:"title"`
		Size     int64  `json:"size"`
		Seeders  int    `json:"seeders"`
		Indexer  string `json:"indexer"`
		Date     string `json:"publishDate"`
		Magnet   string `json:"magnetUrl"`
		Download string `json:"downloadUrl"`
		GUID     string `json:"guid"`
		Hash     string `json:"infoHash"`
		Protocol string `json:"protocol"`
		Cats     []struct {
			ID int `json:"id"`
		} `json:"categories"`
	}
	if err := c.getJSON(ctx, "/api/v1/search", url.Values{"query": {q}, "type": {"search"}, "limit": {"100"}}, &list); err != nil {
		return nil, err
	}
	out := []Item{}
	for _, r := range list {
		if r.Protocol != "" && r.Protocol != "torrent" {
			continue // Lumibox 的离线下载不收 usenet
		}
		link := first(r.Magnet, r.Download)
		if link == "" && strings.HasPrefix(r.GUID, "magnet:") {
			link = r.GUID
		}
		it := Item{Title: strings.TrimSpace(r.Title), Size: r.Size, Seeders: r.Seeders, Source: r.Indexer, Link: link, infohash: strings.ToLower(r.Hash)}
		if ts, err := time.Parse(time.RFC3339, r.Date); err == nil {
			it.At = ts.Unix()
		}
		for _, c := range r.Cats {
			it.addCat(c.ID)
		}
		out = append(out, it)
	}
	return out, nil
}

type feed struct {
	XMLName xml.Name
	Code    string `xml:"code,attr"`
	Desc    string `xml:"description,attr"`
	Items   []struct {
		Title     string   `xml:"title"`
		GUID      string   `xml:"guid"`
		Link      string   `xml:"link"`
		Size      int64    `xml:"size"`
		Date      string   `xml:"pubDate"`
		Jackett   string   `xml:"jackettindexer"`
		Prowlarr  string   `xml:"prowlarrindexer"`
		Cats      []string `xml:"category"`
		Enclosure struct {
			URL    string `xml:"url,attr"`
			Length int64  `xml:"length,attr"`
		} `xml:"enclosure"`
		Attrs []struct {
			Name  string `xml:"name,attr"`
			Value string `xml:"value,attr"`
		} `xml:"attr"`
	} `xml:"channel>item"`
}

func (c *Client) torznab(ctx context.Context, q string) ([]Item, error) {
	f, err := c.feed(ctx, url.Values{"t": {"search"}, "q": {q}, "limit": {"100"}})
	if err != nil {
		return nil, err
	}
	out := []Item{}
	for _, r := range f.Items {
		attr := map[string]string{}
		cats := r.Cats // 分类可以写好几个：有的写在 category 元素里，有的写在同名的属性里
		for _, a := range r.Attrs {
			n := strings.ToLower(a.Name)
			attr[n] = a.Value
			if n == "category" {
				cats = append(cats, a.Value)
			}
		}
		it := Item{Title: strings.TrimSpace(r.Title), Size: r.Size, Source: first(r.Jackett, r.Prowlarr), infohash: strings.ToLower(attr["infohash"])}
		if it.Size == 0 {
			it.Size = r.Enclosure.Length
		}
		if it.Size == 0 {
			it.Size, _ = strconv.ParseInt(attr["size"], 10, 64)
		}
		for _, c := range cats {
			if n, err := strconv.Atoi(strings.TrimSpace(c)); err == nil { // 有的站点写的是文字，不认
				it.addCat(n)
			}
		}
		it.Seeders, _ = strconv.Atoi(attr["seeders"])
		it.Link = first(attr["magneturl"], r.Enclosure.URL, r.Link)
		if !c.usable(it.Link) && strings.HasPrefix(r.GUID, "magnet:") {
			it.Link = r.GUID
		}
		for _, layout := range []string{time.RFC1123Z, time.RFC1123} {
			if ts, err := time.Parse(layout, r.Date); err == nil {
				it.At = ts.Unix()
				break
			}
		}
		out = append(out, it)
	}
	return out, nil
}

func (c *Client) caps(ctx context.Context) error {
	f, err := c.feed(ctx, url.Values{"t": {"caps"}})
	if err == nil && f.XMLName.Local != "caps" {
		return &Error{Status: http.StatusNotFound, Message: "这个地址不是 Torznab 接口（404）"}
	}
	return err
}

// feed 发一个 Torznab 请求。地址写到 …/torznab 或 …/api 都认。
func (c *Client) feed(ctx context.Context, q url.Values) (*feed, error) {
	q.Set("apikey", c.key)
	p := "/api"
	if strings.HasSuffix(c.base, "/api") {
		p = ""
	}
	b, err := c.get(ctx, p, q, nil)
	if err != nil {
		return nil, err
	}
	var f feed
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = false
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	if err := d.Decode(&f); err != nil {
		return nil, &Error{Status: http.StatusNotFound, Message: "这个地址不是 Torznab 接口（404）"}
	}
	if f.XMLName.Local == "error" {
		if strings.HasPrefix(f.Code, "10") { // 100 到 102 都是密钥的问题
			return nil, &Error{Status: http.StatusUnauthorized, Message: "资源索引不认这个密钥"}
		}
		return nil, &Error{Status: http.StatusBadGateway, Message: "资源索引：" + clip(f.Desc)}
	}
	return &f, nil
}

func clip(s string) string {
	if r := []rune(strings.TrimSpace(s)); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return strings.TrimSpace(s)
}

func (c *Client) getJSON(ctx context.Context, path string, q url.Values, out any) error {
	b, err := c.get(ctx, path, q, http.Header{"X-Api-Key": {c.key}})
	if err != nil {
		return err
	}
	if json.Unmarshal(b, out) != nil {
		return &Error{Status: http.StatusNotFound, Message: "资源索引的响应读不懂"}
	}
	return nil
}

// get 发一个请求。错误里不带请求地址：Torznab 的密钥就在地址里。
func (c *Client) get(ctx context.Context, path string, q url.Values, h http.Header) ([]byte, error) {
	target := c.base + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	res, err := c.do(ctx, target, h)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return nil, &Error{Status: http.StatusUnauthorized, Message: "资源索引不认这个密钥"}
	case res.StatusCode/100 == 3 && strings.Contains(strings.ToLower(res.Header.Get("Location")), "login"):
		return nil, &Error{Status: http.StatusUnauthorized, Message: "资源索引不认这个密钥"} // Jackett 密钥不对时跳去登录页
	case res.StatusCode != http.StatusOK:
		return nil, &Error{Status: http.StatusBadGateway, Message: fmt.Sprintf("资源索引返回了 %d", res.StatusCode)}
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return nil, &Error{Message: "读资源索引的回应时断了"}
	}
	return b, nil
}

func (c *Client) do(ctx context.Context, target string, h http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, &Error{Message: "资源索引的地址不对"}
	}
	for k, v := range h {
		req.Header[k] = v
	}
	res, err := c.hc.Do(req)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil, ctx.Err()
		}
		var t net.Error
		if errors.As(err, &t) && t.Timeout() {
			return nil, &Error{Message: "资源索引太久没有回应"}
		}
		return nil, &Error{Message: "连不上资源索引：检查地址，以及 Aleph 所在的机器能不能访问它"}
	}
	return res, nil
}

// ErrNoTorrent 不包含来源返回的错误正文，可直接提示用户换一条。
var ErrNoTorrent = &Error{Status: http.StatusBadGateway, Message: "来源没有给出种子文件，换一条试试"}

// Fetch 把一条资源的链接变成能交给 Lumibox 的东西：磁力链，或者种子文件的内容（二者取一）。
func (c *Client) Fetch(ctx context.Context, link string) (magnet string, torrent []byte, err error) {
	if !c.usable(link) {
		return "", nil, &Error{Status: http.StatusBadGateway, Message: "这条资源没有能用的下载链接"}
	}
	if strings.HasPrefix(strings.ToLower(link), "magnet:?") {
		return link, nil, nil
	}
	res, err := c.do(ctx, link, nil)
	if err != nil {
		return "", nil, err
	}
	defer res.Body.Close()
	if res.StatusCode/100 == 3 {
		if to := res.Header.Get("Location"); strings.HasPrefix(strings.ToLower(to), "magnet:?") && c.usable(to) {
			return to, nil, nil
		}
		return "", nil, &Error{Status: http.StatusBadGateway, Message: "这条资源没有能用的下载链接"}
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxTorrent+1))
	if err != nil {
		return "", nil, &Error{Message: "读资源索引的回应时断了"}
	}
	if s := strings.TrimSpace(string(b[:min(len(b), 8192)])); strings.HasPrefix(s, "magnet:?") && c.usable(s) {
		return s, nil, nil
	}
	if res.StatusCode != http.StatusOK || len(b) == 0 || len(b) > maxTorrent || b[0] != 'd' {
		return "", nil, ErrNoTorrent
	}
	return "", b, nil
}
