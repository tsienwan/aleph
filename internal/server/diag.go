package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/indexer"
	"github.com/tsienwan/aleph/internal/lumibox"
)

// 连接诊断：设置页上一键检查连着的几个服务、ffmpeg 和数据目录占了多少地方，出问题时不用翻日志。
// 只读：每个服务只做一次和“保存设置”时一样的试探（Hostower 的 MCP 令牌试的是只读的 list_requests，Hostower 会把它记进审计），
// 不改任何设置；令牌本身不出现在结果里。

const diagTimeout = 10 * time.Second

// diagCheck 是一项检查的结果。State：ok 正常；warn 能用但有要注意的地方；fail 不能用；off 没有设置或者关掉了。
// Code 和 Message 是出问题时的错误码和中文说明（界面按错误码翻译）；Facts 是给界面拼说明用的数字和名字。
type diagCheck struct {
	ID      string         `json:"id"`
	State   string         `json:"state"`
	MS      int64          `json:"ms,omitempty"`
	Code    string         `json:"code,omitempty"`
	Message string         `json:"message,omitempty"`
	Facts   map[string]any `json:"facts,omitempty"`
}

type diagUsage struct {
	ID    string `json:"id"` // remux、covers、attachments、meta、backups、other
	Bytes int64  `json:"bytes"`
	Files int    `json:"files"`
}

// errOf 借各服务现成的错误处理函数，拿到和设置页一样的错误码和说明。
func errOf(write func(http.ResponseWriter, error), err error) (code, msg string) {
	rec := httptest.NewRecorder()
	write(rec, err)
	var out struct {
		Error struct{ Code, Message string }
	}
	if json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Error.Code == "" {
		return "unreachable", err.Error()
	}
	return out.Error.Code, out.Error.Message
}

// timed 运行一项检查并记下用了多久；f 返回出错时按 write 转成错误码。
func timed(ctx context.Context, id string, write func(http.ResponseWriter, error), f func(ctx context.Context, c *diagCheck) error) diagCheck {
	c := diagCheck{ID: id, State: "ok", Facts: map[string]any{}}
	ctx, cancel := context.WithTimeout(ctx, diagTimeout)
	defer cancel()
	start := time.Now()
	err := f(ctx, &c)
	c.MS = max(1, time.Since(start).Milliseconds())
	if err != nil {
		c.State = "fail"
		c.Code, c.Message = errOf(write, err)
	}
	if len(c.Facts) == 0 {
		c.Facts = nil
	}
	return c
}

func off(id string) diagCheck { return diagCheck{ID: id, State: "off"} }

// checkLumibox 确认令牌能用，再看选好的库目录还在不在。
func (a *lb) checkLumibox(ctx context.Context) diagCheck {
	l := a.o.Store.Lumibox()
	if l.URL == "" {
		return off("lumibox")
	}
	c := lumibox.New(l.URL, l.Token)
	return timed(ctx, "lumibox", fail, func(ctx context.Context, d *diagCheck) error {
		info, err := c.Token(ctx)
		if err != nil {
			return err
		}
		d.Facts["user"], d.Facts["scopes"], d.Facts["read_only"] = info.User.Name, scopesView(info.Paths), info.ReadOnly
		dirs := append(append(append([]string{}, l.Libraries.Video...), l.Libraries.Comic...), l.Libraries.Novel...)
		var (
			mu      sync.Mutex
			wg      sync.WaitGroup
			missing = []string{}
			other   error
			sem     = make(chan struct{}, 4)
			seen    = map[string]bool{}
		)
		for _, dir := range dirs {
			if seen[dir] {
				continue
			}
			seen[dir] = true
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				_, err := c.List(ctx, dir)
				var le *lumibox.Error
				mu.Lock()
				defer mu.Unlock()
				switch {
				case errors.As(err, &le) && le.Status == http.StatusNotFound:
					missing = append(missing, dir)
				case err != nil && other == nil:
					other = err
				}
			}()
		}
		wg.Wait()
		if other != nil {
			return other
		}
		d.Facts["dirs"] = len(seen)
		if len(missing) > 0 {
			d.State, d.Code, d.Message = "warn", "lumibox_missing_dirs", "选好的库目录里有几个在 Lumibox 里找不到了："+strings.Join(missing, "、")
			d.Facts["missing"] = missing
		}
		return nil
	})
}

// checkIndexer 看资源索引连不连得上、密钥还认不认。
func (a *lb) checkIndexer(ctx context.Context) diagCheck {
	conf := a.o.Store.Get().Indexer
	if conf.URL == "" {
		return off("indexer")
	}
	return timed(ctx, "indexer", indexerFail, func(ctx context.Context, d *diagCheck) error {
		_, _, err := indexer.Detect(ctx, conf.URL, conf.Key)
		return err
	})
}

func (h *ho) checkMetrics(ctx context.Context) diagCheck {
	c, conf := h.client()
	if conf.URL == "" || conf.MetricsToken == "" {
		return off("hostower_metrics")
	}
	return timed(ctx, "hostower_metrics", hoFail, func(ctx context.Context, d *diagCheck) error {
		hosts, err := c.Metrics(ctx)
		d.Facts["hosts"] = len(hosts)
		return err
	})
}

func (h *ho) checkMCP(ctx context.Context) diagCheck {
	c, conf := h.client()
	if conf.URL == "" || conf.MCPToken == "" {
		return off("hostower_mcp")
	}
	return timed(ctx, "hostower_mcp", hoFail, func(ctx context.Context, d *diagCheck) error {
		_, err := c.Call(ctx, "list_requests", map[string]any{"limit": 1})
		return err
	})
}

func (h *ho) checkLink(ctx context.Context) diagCheck {
	c, conf := h.client()
	if conf.URL == "" || conf.ChatToken == "" {
		return off("hostower_chats")
	}
	return timed(ctx, "hostower_chats", hoFail, func(ctx context.Context, d *diagCheck) error {
		list, _, err := c.Chats(ctx)
		d.Facts["chats"] = len(list)
		return err
	})
}

func (c *chat) checkHermes(ctx context.Context) diagCheck {
	cl, ok := c.client()
	if !ok {
		return off("hermes")
	}
	return timed(ctx, "hermes", chatFail, func(ctx context.Context, d *diagCheck) error { return cl.Check(ctx) })
}

func (c *chat) checkClaw(ctx context.Context) diagCheck {
	cl, ok := c.claw()
	if !ok {
		return off("openclaw")
	}
	return timed(ctx, "openclaw", chatFail, func(ctx context.Context, d *diagCheck) error {
		agents, err := cl.Agents(ctx)
		d.Facts["agents"] = len(agents)
		return err
	})
}

// checkCodex 看 Codex 节点连不连得上，顺便报 Codex 的版本和沙箱。
func (c *chat) checkCodex(ctx context.Context) diagCheck {
	cx, ok := c.codexCl()
	if !ok {
		return off("codex")
	}
	return timed(ctx, "codex", chatFail, func(ctx context.Context, d *diagCheck) error {
		in, err := cx.Info(ctx)
		d.Facts["version"] = in.Version
		d.Facts["sandbox"] = in.Sandbox
		return err
	})
}

// checkFFmpeg 看视频转换能不能用：关掉了（-remux-cache-gb 0）、没装 ffmpeg，或者装了是哪个版本。
func (a *lb) checkFFmpeg(ctx context.Context) diagCheck {
	if a.o.Remux.Dir == "" {
		return off("ffmpeg")
	}
	if !a.rx.available() {
		return diagCheck{ID: "ffmpeg", State: "fail", Code: "no_ffmpeg", Message: "服务器上没有 ffmpeg，没法转换视频。"}
	}
	d := diagCheck{ID: "ffmpeg", State: "ok", Facts: map[string]any{"limit": a.o.Remux.MaxBytes}}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, a.rx.ffmpeg, "-hide_banner", "-version").Output()
	if err != nil {
		d.State, d.Code, d.Message = "fail", "ffmpeg_broken", "ffmpeg 运行不了："+err.Error()
		return d
	}
	// 第一行是“ffmpeg version 6.1.1-3ubuntu5 Copyright …”，只取版本号。
	if f := strings.Fields(strings.SplitN(string(out), "\n", 2)[0]); len(f) >= 3 && f[1] == "version" {
		d.Facts["version"] = f[2]
	}
	return d
}

// usage 按用途统计数据目录占了多少地方。不跟着符号链接走。
func usage(dir string) ([]diagUsage, int64) {
	parts := map[string]*diagUsage{}
	order := []string{"remux", "covers", "attachments", "meta", "backups", "other"}
	for _, id := range order {
		parts[id] = &diagUsage{ID: id}
	}
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !e.Type().IsRegular() {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		top := strings.SplitN(filepath.ToSlash(rel), "/", 2)[0]
		u, ok := parts[top]
		if !ok || u.ID == "other" {
			u = parts["other"]
		}
		u.Bytes += info.Size()
		u.Files++
		return nil
	})
	out := make([]diagUsage, 0, len(order))
	var total int64
	for _, id := range order {
		out = append(out, *parts[id])
		total += parts[id].Bytes
	}
	return out, total
}

type diag struct {
	a  *lb
	hw *ho
	ch *chat
}

func (d diag) handle(w http.ResponseWriter, r *http.Request) {
	checks := []func(context.Context) diagCheck{
		d.a.checkLumibox, d.a.checkIndexer, d.ch.checkHermes, d.ch.checkClaw, d.ch.checkCodex, d.a.checkFFmpeg,
	}
	if d.a.o.Store.Get().Hosts {
		checks = slices.Insert(checks, 2, d.hw.checkMetrics, d.hw.checkMCP, d.hw.checkLink)
	}
	out := make([]diagCheck, len(checks))
	var wg sync.WaitGroup
	for i, f := range checks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = f(r.Context())
		}()
	}
	dir := d.a.o.Store.Dir()
	parts, total := usage(dir)
	wg.Wait()
	free := int64(-1)
	if n, ok := freeSpace(dir); ok {
		free = n
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version": d.a.o.Version,
		"checks":  out,
		"storage": map[string]any{"dir": dir, "total": total, "free": free, "parts": parts},
		"at":      time.Now().Unix(),
	})
}
