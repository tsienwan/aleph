// Package lumibox 是 Lumibox HTTP 接口的客户端。只用 API 令牌，令牌只放在 Authorization 头里。
package lumibox

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// 所有请求共用一个连接池。不跟随跳转：带令牌的请求不该被带到别的地址去。
var httpClient = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

const maxJSON = 16 << 20 // 接口响应的上限

// Error 是 Lumibox 返回的失败。
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("Lumibox 返回了 %d", e.Status)
}

// Client 访问一个 Lumibox。
type Client struct {
	base  string
	token string
}

// New 返回客户端。base 是已经校验过的地址（见 CleanURL）。
func New(base, token string) *Client { return &Client{base: base, token: token} }

// URL 是发出请求时用的地址。记任务来源时取这里，免得把请求途中换上的新地址记进去。
func (c *Client) URL() string { return c.base }

// Matches 判断请求用的连接是不是仍在使用，不把客户端持有的令牌交出去。
func (c *Client) Matches(base, token string) bool { return c.base == base && c.token == token }

// CleanURL 校验并整理用户填的地址：只接受 https，或者本机回环地址上的 http（Lumibox 自己也只在这两种连接上认令牌）。
func CleanURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New("地址格式不对，应该像 https://files.example.com")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("地址里不要带账号、查询参数或 # 片段")
	}
	host := u.Hostname()
	loopback := host == "localhost"
	if ip := net.ParseIP(host); ip != nil {
		loopback = ip.IsLoopback()
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return "", errors.New("地址必须是 https（只有本机回环地址可以用 http），否则令牌会在明文连接上发出去")
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(u.EscapedPath(), "/"), nil
}

// TokenInfo 是令牌属于谁、限定在哪些目录（空表示不限）、是不是只读。
type TokenInfo struct {
	User struct {
		Name string `json:"name"`
	} `json:"user"`
	Paths    []string `json:"paths"`
	ReadOnly bool     `json:"read_only"`
	// RenameInside 不是 0 时，批量改名能连文件夹里面的一起改（见 Rename.Inside），旧版的 Lumibox 没有这一项。
	RenameInside int `json:"rename_inside"`
	// OfflinePlace 不是 0 时，离线下载能直接存成标准的名字（见 Place）。
	OfflinePlace   int `json:"offline_place"`
	OfflineReceipt int `json:"offline_receipt"`
}

// Entry 是目录里的一项。Mtime 是修改时间的 Unix 秒数，不知道时是 0。
type Entry struct {
	Name  string
	Size  int64
	Mtime int64
	IsDir bool
	Mount bool // 是挂载点，不能凭父目录的授权读取里面的文件。
}

// UnmarshalJSON 读 Lumibox 的目录项：修改时间是 RFC 3339 格式的时间（存储给不出时是零值时间）。
func (e *Entry) UnmarshalJSON(b []byte) error {
	var r struct {
		Name  string    `json:"name"`
		Size  int64     `json:"size"`
		Mtime time.Time `json:"mtime"`
		IsDir bool      `json:"is_dir"`
		Mount bool      `json:"mount,omitempty"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	*e = Entry{Name: r.Name, Size: r.Size, IsDir: r.IsDir, Mount: r.Mount}
	if !r.Mtime.IsZero() && r.Mtime.Unix() > 0 {
		e.Mtime = r.Mtime.Unix()
	}
	return nil
}

// MarshalJSON 按 Lumibox 的格式写出目录项（测试里的假 Lumibox 用它）。
func (e Entry) MarshalJSON() ([]byte, error) {
	var mt time.Time
	if e.Mtime > 0 {
		mt = time.Unix(e.Mtime, 0).UTC()
	}
	return json.Marshal(struct {
		Name  string    `json:"name"`
		Size  int64     `json:"size"`
		Mtime time.Time `json:"mtime"`
		IsDir bool      `json:"is_dir"`
		Mount bool      `json:"mount,omitempty"`
	}{e.Name, e.Size, mt, e.IsDir, e.Mount})
}

// ArchiveEntry 是压缩包里的一项。
type ArchiveEntry struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	IsDir bool   `json:"is_dir"`
}

// Token 查询令牌本身的信息，也用来检查地址和令牌对不对。
func (c *Client) Token(ctx context.Context) (TokenInfo, error) {
	var t TokenInfo
	return t, c.getJSON(ctx, "/api/v1/token", nil, &t)
}

// List 用于不带当前设备验证状态的后台任务。不能忽略加密库锁定提示。
func (c *Client) List(ctx context.Context, dir string) ([]Entry, error) {
	l, err := c.Dir(ctx, dir)
	l, err = unlocked(l, err)
	return l.Items, err
}

func unlocked(l Listing, err error) (Listing, error) {
	if err != nil {
		return Listing{}, err
	}
	if l.Vault != nil {
		return Listing{}, &Error{Status: http.StatusForbidden, Code: "vault_locked", Message: "加密库已锁定。"}
	}
	return l, nil
}

// Stat 按完整路径核实是否存在。目录列表可能因隐藏规则省略仍在的文件。
func (c *Client) Stat(ctx context.Context, file string) (Entry, error) {
	var e Entry
	err := c.getJSON(ctx, "/api/v1/fs/stat", url.Values{"path": {file}}, &e)
	return e, err
}

// Archive 列出压缩包里的内容。
func (c *Client) Archive(ctx context.Context, file string) ([]ArchiveEntry, error) {
	var r struct {
		Entries []ArchiveEntry `json:"entries"`
	}
	return r.Entries, c.getJSON(ctx, "/api/v1/fs/archive", url.Values{"path": {file}}, &r)
}

// Thumb 取一张图片的缩略图。调用方负责关闭响应体。
func (c *Client) Thumb(ctx context.Context, file, version string) (*http.Response, error) {
	return c.get(ctx, "/t"+escapePath(file), url.Values{"v": {version}})
}

// ArchiveFile 读出压缩包里的一个文件。调用方负责关闭响应体。
func (c *Client) ArchiveFile(ctx context.Context, file, inner string) (*http.Response, error) {
	return c.get(ctx, "/ad"+escapePath(file), url.Values{"inner": {inner}})
}

// escapePath 把“用户看到的路径”逐段转义。
func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

// streamClient 用来下载文件：和 httpClient 共用连接池，但没有总的时间上限（一部视频可以放很久），由调用方的 ctx 结束。
var streamClient = &http.Client{Transport: httpClient.Transport, CheckRedirect: httpClient.CheckRedirect}

// Download 读一个文件的内容。rng 不为空时原样作为 Range 头发出，响应可能是 206。调用方负责关闭响应体。
func (c *Client) Download(ctx context.Context, file, rng, ifRange string) (*http.Response, error) {
	h := http.Header{}
	if rng != "" {
		h.Set("Range", rng)
		if ifRange != "" {
			h.Set("If-Range", ifRange)
		}
	}
	p := escapePath(file)
	res, err := c.do(ctx, streamClient, http.MethodGet, "/d"+p, nil, h, nil, 0)
	var e *Error
	if errors.As(err, &e) && isRedirect(e.Status) {
		// 可直链的驱动会让 /d 返回跳转。仅向原 Lumibox 的代理入口重试一次，
		// 仍用原文件路径和范围，不访问 Location，也不把令牌发给网盘。
		return c.do(ctx, streamClient, http.MethodGet, "/p"+p, nil, h, nil, 0)
	}
	return res, err
}

func isRedirect(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}

func (c *Client) get(ctx context.Context, path string, q url.Values) (*http.Response, error) {
	return c.do(ctx, httpClient, http.MethodGet, path, q, nil, nil, 0)
}

func (c *Client) do(ctx context.Context, hc *http.Client, method, path string, q url.Values, extra http.Header, body io.Reader, size int64) (*http.Response, error) {
	target := c.base + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.ContentLength = size
	}
	for k, v := range extra {
		req.Header[k] = v
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := hc.Do(req)
	if err != nil {
		// 不把底层错误原样带出去：里面可能有完整的请求地址。
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("连不上 Lumibox：检查地址，以及 Aleph 所在的机器能不能访问它")
	}
	if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusCreated || res.StatusCode == http.StatusNoContent || (res.StatusCode == http.StatusPartialContent && extra.Get("Range") != "") {
		return res, nil
	}
	defer res.Body.Close()
	e := &Error{Status: res.StatusCode}
	if isRedirect(res.StatusCode) {
		return nil, e // 跳转正文可能含签名链接，不能作为错误信息返回。
	}
	var reply struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&reply) == nil {
		e.Code, e.Message = reply.Error.Code, reply.Error.Message
	}
	return nil, e
}

func (c *Client) getJSON(ctx context.Context, path string, q url.Values, out any) error {
	res, err := c.get(ctx, path, q)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, maxJSON)).Decode(out); err != nil {
		return errors.New("Lumibox 的响应读不懂：地址指向的可能不是 Lumibox")
	}
	return nil
}

// Vault 是 Lumibox 返回的加密库挂载位置和空闲锁定秒数，只从列目录响应读取。
type Vault struct {
	Path      string `json:"path"`
	LockAfter int    `json:"lock_after"`
}

// Listing 是一个目录的内容，和当前身份能不能往里写。
type Listing struct {
	Vault *Vault   `json:"vault"`
	Items []Entry  `json:"items"`
	Write bool     `json:"write"`
	Perms []string `json:"perms"` // 目录允许的操作；换一个文件名写回资料时要能删除旧文件
}

// Dir 列出一个目录，连同能不能写。
func (c *Client) Dir(ctx context.Context, dir string) (Listing, error) {
	var l Listing
	return l, c.getJSON(ctx, "/api/v1/fs/list", url.Values{"path": {dir}}, &l)
}

// FreshDir 在自动补图写入前重新核对，避免拿网盘缓存的旧目录判断文件是否存在。
func (c *Client) FreshDir(ctx context.Context, dir string) (Listing, error) {
	return unlocked(c.RefreshListing(ctx, dir))
}

// RefreshListing 忽略网盘的旧列表。文件页和用户确认的素材操作由调用方按会话检查加密库。
func (c *Client) RefreshListing(ctx context.Context, dir string) (Listing, error) {
	var l Listing
	return l, c.getJSON(ctx, "/api/v1/fs/list", url.Values{"path": {dir}, "refresh": {"1"}}, &l)
}

// Upload 把 body 流式上传成 dir 里的 name；同名文件已经存在时 Lumibox 会拒绝。size 是内容的字节数。
func (c *Client) Upload(ctx context.Context, dir, name string, body io.Reader, size int64) error {
	return c.upload(ctx, url.Values{"dir": {dir}, "name": {name}}, body, size)
}

// Replace 和 Upload 一样，但换掉已经有的同名文件。令牌的主人要有删除的权限，没有时 Lumibox 回 403。
func (c *Client) Replace(ctx context.Context, dir, name string, body io.Reader, size int64) error {
	return c.upload(ctx, url.Values{"dir": {dir}, "name": {name}, "overwrite": {"1"}}, body, size)
}

func (c *Client) upload(ctx context.Context, q url.Values, body io.Reader, size int64) error {
	h := http.Header{"Content-Type": {"application/octet-stream"}}
	res, err := c.do(ctx, streamClient, http.MethodPut, "/api/v1/fs/upload", q, h, body, size)
	if err != nil {
		return err
	}
	res.Body.Close()
	return nil
}

// Mkdir 在 dir 里新建一个文件夹。
func (c *Client) Mkdir(ctx context.Context, dir, name string) error {
	b, _ := json.Marshal(map[string]string{"path": dir, "name": name})
	h := http.Header{"Content-Type": {"application/json"}}
	res, err := c.do(ctx, httpClient, http.MethodPost, "/api/v1/fs/mkdir", nil, h, bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	res.Body.Close()
	return nil
}

// Rename 把 file 改名成 name，还在原来的目录里。
func (c *Client) Rename(ctx context.Context, file, name string) error {
	return c.postJSON(ctx, "/api/v1/fs/rename", map[string]string{"path": file, "name": name}, nil)
}

// Rename 是批量改名里的一对。From 是文件夹时，Inside 是它里面跟着一起改的：From 是相对这个文件夹的路径，To 是新名字，还在原来那一层。
// 一对要么全改好，要么和没动过一样；对象存储上改名等于复制，合在一起只复制一遍。
type Rename struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Inside []Rename `json:"inside,omitempty"`
}

// BatchRename 让 Lumibox 在后台把 dir 里的这些改名，返回任务编号。某一对没改成时接着改后面的，结果看任务的 Failures 和目录里实际的名字。
func (c *Client) BatchRename(ctx context.Context, dir string, pairs []Rename) (int64, error) {
	var out struct {
		Task int64 `json:"task"`
	}
	err := c.postJSON(ctx, "/api/v1/fs/batch-rename", map[string]any{"dir": dir, "pairs": pairs}, &out)
	return out.Task, err
}

// Remove 删除一个文件或整个文件夹。进不进回收站由那个网盘决定。
func (c *Client) Remove(ctx context.Context, file string) error {
	var out struct {
		Failed []struct {
			Error string `json:"error"`
		} `json:"failed"`
	}
	if err := c.postJSON(ctx, "/api/v1/fs/remove", map[string][]string{"paths": {file}}, &out); err != nil {
		return err
	}
	if len(out.Failed) > 0 {
		return &Error{Status: http.StatusBadGateway, Message: out.Failed[0].Error}
	}
	return nil
}

// postJSON 发一个 JSON 请求体，把响应解到 out（out 为 nil 时丢弃）。
func (c *Client) postJSON(ctx context.Context, path string, in, out any) error {
	b, _ := json.Marshal(in)
	h := http.Header{"Content-Type": {"application/json"}}
	res, err := c.do(ctx, httpClient, http.MethodPost, path, nil, h, bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxJSON)).Decode(out); err != nil {
		return errors.New("Lumibox 的响应读不懂：地址指向的可能不是 Lumibox")
	}
	return nil
}

// Hit 是一条搜索结果。
type Hit struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	IsDir bool   `json:"is_dir"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

// SearchResult 是搜索结果；Indexed 是 Lumibox 搜索索引里有多少项，0 表示还没建索引。
type SearchResult struct {
	Hits    []Hit `json:"hits"`
	Indexed int64 `json:"indexed"`
}

// Search 在 scope 下按名字搜索（用 Lumibox 的索引）。
func (c *Client) Search(ctx context.Context, q, scope string) (SearchResult, error) {
	var r SearchResult
	return r, c.getJSON(ctx, "/api/v1/fs/search", url.Values{"q": {q}, "scope": {scope}}, &r)
}

// Place 是离线下载的东西存成什么名字，见 Lumibox 的 docs/api.md。作品的文件夹写在目标目录里，这里只管它下面的。
type Place struct {
	Kind      string `json:"kind"` // movie | series | comic | novel | item
	Name      string `json:"name"` // 电影是“片名 (年份)”，剧是片名，书是不带作者的书名，item 是想叫的名字
	Author    string `json:"author,omitempty"`
	Keep      bool   `json:"keep,omitempty"` // 只放进文件夹，里面的名字都不动
	Season    *int   `json:"season,omitempty"`
	SeasonTo  *int   `json:"season_to,omitempty"`
	Episode   *int   `json:"episode,omitempty"`
	EpisodeTo *int   `json:"episode_to,omitempty"`
	Label     string `json:"label,omitempty"` // 清晰度，和已有的撞名时加在后面
}

// Offline 让 Lumibox 把这些链接离线下载到 dst（用 Lumibox 的默认下载工具），返回任务编号。
// place 是 nil 时原样存；有时一次只能交一个链接，Lumibox 也要支持（见 TokenInfo.OfflinePlace）。
func (c *Client) Offline(ctx context.Context, urls []string, dst string, place *Place) ([]int64, error) {
	r, err := c.Submit(ctx, "", urls, nil, "", dst, place)
	return r.Tasks, err
}

// OfflineTorrent 把一个种子文件交给 Lumibox 离线下载到 dst，返回任务编号。place 同 Offline。
func (c *Client) OfflineTorrent(ctx context.Context, torrent []byte, name, dst string, place *Place) (int64, error) {
	r, err := c.Submit(ctx, "", nil, torrent, name, dst, place)
	return r.Task, err
}

// Receipt 同时兼容链接和种子接口，旧版本没有创建时间。
type Receipt struct {
	Task    int64   `json:"task"`
	Tasks   []int64 `json:"tasks"`
	Created int64   `json:"created_at"`
}

func (c *Client) Receipt(ctx context.Context, key, dst string) (Receipt, error) {
	return c.offline(ctx, key, http.MethodGet, "/api/v1/fs/offline/receipt", url.Values{"dst": {dst}}, http.Header{}, nil)
}

func (c *Client) Submit(ctx context.Context, key string, urls []string, torrent []byte, name, dst string, place *Place) (Receipt, error) {
	if len(urls) > 0 {
		in := map[string]any{"urls": urls, "dst": dst}
		if place != nil {
			in["place"] = place
		}
		b, err := json.Marshal(in)
		if err != nil {
			return Receipt{}, err
		}
		return c.offline(ctx, key, http.MethodPost, "/api/v1/fs/offline", nil, http.Header{"Content-Type": {"application/json"}}, b)
	}
	q := url.Values{"dst": {dst}, "name": {name}}
	if place != nil {
		b, err := json.Marshal(place)
		if err != nil {
			return Receipt{}, err
		}
		q.Set("place", string(b))
	}
	return c.offline(ctx, key, http.MethodPut, "/api/v1/fs/offline/torrent", q, http.Header{"Content-Type": {"application/x-bittorrent"}}, torrent)
}

func (c *Client) offline(ctx context.Context, key, method, path string, q url.Values, h http.Header, b []byte) (Receipt, error) {
	if key != "" {
		h.Set("Idempotency-Key", key)
	}
	var body io.Reader
	// 旧版不认识请求编号，即使连接池复用失败也不允许传输层擅自重放。
	if b != nil {
		body = io.LimitReader(bytes.NewReader(b), int64(len(b)))
	}
	res, err := c.do(ctx, httpClient, method, path, q, h, body, int64(len(b)))
	if err != nil {
		return Receipt{}, err
	}
	defer res.Body.Close()
	var out Receipt
	if err := json.NewDecoder(io.LimitReader(res.Body, maxJSON)).Decode(&out); err != nil || (method == http.MethodPost && (len(out.Tasks) == 0 || out.Tasks[0] <= 0)) || (method != http.MethodPost && out.Task <= 0) {
		return Receipt{}, errors.New("Lumibox 没有返回有效的下载任务编号")
	}
	return out, nil
}

// Task 是 Lumibox 的一个后台任务。
type Task struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`
	State      string `json:"state"`
	CanPause   bool   `json:"can_pause,omitempty"`
	Title      string `json:"title"`
	DoneBytes  int64  `json:"done_bytes"`
	TotalBytes int64  `json:"total_bytes"`
	DoneItems  int64  `json:"done_items"`  // 存进网盘的有几个
	TotalItems int64  `json:"total_items"` // 一共几个；还没下完时是 0
	Retries    int    `json:"retries"`
	Kept       int64  `json:"kept"` // 结束了还占着多少字节的磁盘
	Speed      int64  `json:"speed"`
	Error      string `json:"error"`
	CreatedAt  int64  `json:"created_at"`
	FinishedAt int64  `json:"finished_at"`
	// Failures 是没做成的那几项，只有单独查一个任务时才有
	Failures []Failure `json:"failures,omitempty"`
}

// Failure 是一个任务里没做成的一项。
type Failure struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// Task 查一个任务。
func (c *Client) Task(ctx context.Context, id int64) (Task, error) {
	var t Task
	err := c.getJSON(ctx, "/api/v1/tasks/"+strconv.FormatInt(id, 10), nil, &t)
	return t, err
}

// Tasks 列出这个令牌的用户自己的任务，新的在前。
func (c *Client) Tasks(ctx context.Context) ([]Task, error) {
	var ts []Task
	err := c.getJSON(ctx, "/api/v1/tasks", nil, &ts)
	slices.SortFunc(ts, func(a, b Task) int { return cmp.Compare(b.ID, a.ID) })
	return ts, err
}

// PauseTask 和 ResumeTask 操作原任务，不重新提交下载来源。
func (c *Client) PauseTask(ctx context.Context, id int64) (string, error) {
	return c.taskDo(ctx, http.MethodPost, id, "/pause")
}

func (c *Client) ResumeTask(ctx context.Context, id int64) (string, error) {
	return c.taskDo(ctx, http.MethodPost, id, "/resume")
}

// CancelTask 取消一个任务。warning 是取消了、但有东西没清干净时的说明。
func (c *Client) CancelTask(ctx context.Context, id int64) (warning string, err error) {
	return c.taskDo(ctx, http.MethodPost, id, "/cancel")
}

// RetryTask 重试一个失败或取消了的任务，从上次停下的地方接着做。
func (c *Client) RetryTask(ctx context.Context, id int64) error {
	_, err := c.taskDo(ctx, http.MethodPost, id, "/retry")
	return err
}

// DeleteTask 删掉一个已经结束的任务，连同它还占着的磁盘；存进网盘的不动。warning 同 CancelTask。
func (c *Client) DeleteTask(ctx context.Context, id int64) (warning string, err error) {
	return c.taskDo(ctx, http.MethodDelete, id, "")
}

func (c *Client) taskDo(ctx context.Context, method string, id int64, what string) (warning string, err error) {
	h, body := http.Header{}, []byte(nil)
	if method == http.MethodPost {
		h.Set("Content-Type", "application/json")
		body = []byte("{}")
	}
	res, err := c.do(ctx, httpClient, method, "/api/v1/tasks/"+strconv.FormatInt(id, 10)+what, nil, h, bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var out struct {
		Warning string `json:"warning"`
	}
	json.NewDecoder(io.LimitReader(res.Body, maxJSON)).Decode(&out) // 做成了就行，读不懂的回话不当成失败
	return out.Warning, nil
}
