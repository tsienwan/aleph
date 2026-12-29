package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"net/http/httptrace"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 把一个下载交给 Lumibox。定好了存法的（见 naming.go），提交前再核对一遍文件夹还是不是那一个，
// 交出去以后记一份计划：下完了照它去放海报和资料（见 tidy.go）。没有说存法的照原样存。

const handWait = 40 * time.Second // 交给 Lumibox 最多等多久

// errSilent 是整个请求都发出去了，却没有等到回话：可能已经收下了，当成没交过会反复下。
var errSilent = errors.New("Lumibox 没有回话，不知道收下了没有。到“下载任务”里看看，别急着再点一次。")

var errDownloadStale = errors.New("Lumibox 连接已更换。请重新确认下载目录。")
var errDownloadChanged = errors.New("下载请求已发出，但 Lumibox 连接已更换。重试前请先检查原连接的下载任务。")

// sendOnce 做一次不能重复的请求；请求发完了却没有回话时返回 errSilent。
func sendOnce(ctx context.Context, fn func(context.Context) error) error {
	var sent atomic.Bool
	err := fn(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(i httptrace.WroteRequestInfo) { sent.Store(i.Err == nil) }}))
	var e *lumibox.Error
	if err != nil && sent.Load() && (!errors.As(err, &e) || e.Status >= 500 || e.Status == http.StatusRequestTimeout) {
		return errSilent
	}
	return err
}

// parcel 是交给 Lumibox 的一次下载。
type parcel struct {
	links   []string // 磁力链、网址；种子文件时是空的
	torrent []byte
	title   string // 资源名
	agent   bool
	owner   store.TaskOwner
	valid   func() bool
	deal
}

// deal 是定好的存法；零值是原样存，不改名。
type deal struct {
	dst   string // 选的目录
	name  string // 任务显示的名字，空的用资源名
	place *lumibox.Place
	plan  *store.Plan
}

// dealOf 把定好的存法变成交给 Lumibox 的样子。g 是从资源名认出来的，只用它的清晰度。
func dealOf(t names.Target, save saveAs, dst string, g names.Guess) deal {
	d := deal{dst: dst, name: t.Name(), plan: &store.Plan{Dst: dst, Folder: save.Folder, Kind: string(t.Kind), Title: t.Title, Author: t.Author, Year: t.Year,
		Season: t.Season, SeasonTo: t.SeasonTo, Episode: t.Episode, EpisodeTo: t.EpisodeTo, Point: t.Point, Source: save.Source, ID: save.ID, Lang: save.Lang}}
	if t.Kind == names.Other {
		d.plan = &store.Plan{Dst: dst, Kind: string(names.Other), Title: t.Title, Done: true} // 没有要整理的，记着只为了说得出存到了哪里
		if t.Title != "" {
			d.name, d.place = t.Title, &lumibox.Place{Kind: "item", Name: t.Title}
		}
		return d
	}
	p := &lumibox.Place{Kind: string(t.Kind), Name: t.Title, Author: t.Author, Keep: t.Loose}
	if d.place = p; t.Kind == names.Movie {
		p.Name = t.Folder()
	}
	if len(g.Quality) <= 20 && !t.Kind.Book() {
		p.Label = g.Quality
	}
	if !t.Loose && t.Point == 0 { // 第 7.5 话这种 Lumibox 收不了，由它看文件自己的名字
		p.Season, p.SeasonTo, p.Episode, p.EpisodeTo = t.Season, t.SeasonTo, t.Episode, t.EpisodeTo
	}
	return d
}

// folder 是真正要存到的地方。
func (d deal) folder() string {
	if d.plan == nil {
		return d.dst
	}
	return path.Join(d.dst, d.plan.Folder)
}

// agree 在提交前把页面交来的存法再核对一遍。不行时已经写好响应：
// 文件夹和页面上看到的不一样了，连同新的样子一起返回，让页面换上再点一次。
func (a *lb) agree(ctx context.Context, w http.ResponseWriter, c *lumibox.Client, save saveAs, title string, cats []int, dst string) (deal, bool) {
	if save.Scope != "" && save.Scope != namingScope(a.o.Store.Lumibox()) {
		handFail(w, errDownloadStale)
		return deal{}, false
	}
	if code, msg := save.check(); code != "" {
		writeErr(w, http.StatusBadRequest, code, msg)
		return deal{}, false
	}
	g := a.read(title, cats, save.Kind, dst)
	t := save.target(g.Ext)
	h := home{}
	if !a.demo() {
		if t.Kind != names.Other || t.Title != "" {
			info, err := c.Token(ctx)
			if err != nil {
				fail(w, err)
				return deal{}, false
			}
			if info.OfflinePlace == 0 {
				writeErr(w, http.StatusConflict, "lumibox_old", "这个 Lumibox 还不能存成标准的名字，先升级它；或者选“其他”原样存。")
				return deal{}, false
			}
		}
		l, err := c.Dir(ctx, dst) // 不用记着的：刚下完的、刚改名的都要算上
		if err != nil {
			dstFail(w, err)
			return deal{}, false
		}
		cfg := a.o.Store.Lumibox()
		if err := a.checkListing(ctx, cfg, dst, l, false); err != nil {
			fail(w, err)
			return deal{}, false
		}
		l.Items = a.filterEntries(cfg, dst, l.Items)
		h = save.home(t, a.shelfOf(dst, l.Items))
		if a.differentEdition(ctx, c, dst, l.Items, save, h) {
			h.joined, h.taken = false, true
		}
	} else {
		h = demoHome(t, save, a.shelfOf(dst, demoDirs[dst]))
	}
	if t.Kind != names.Other && (h.taken || h.folder != save.Folder) {
		state := matchOwn
		if save.Source != "" {
			state = matchOK
		}
		view := viewOf(state, t, save.Source, save.ID, save.Lang, h)
		view.Save.Scope = save.Scope
		view.Save.FolderStyle = save.FolderStyle
		if v, ok := a.looked.get(oneKey(save.Source, save.ID, save.Lang)); ok {
			view.Poster = posterURL(v.(metaResult).poster)
		}
		code, msg := "folder_changed", "要存的文件夹刚刚变了，看一眼新的再点一次。"
		if h.taken {
			code, msg = "title_taken", "这个名字的文件夹里是另一部作品，换个名字。"
		}
		writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]string{"code": code, "message": msg}, "match": view})
		return deal{}, false
	}
	save.Folder = h.folder
	if t.Kind != names.Other && a.renaming(path.Join(dst, h.folder)) {
		writeErr(w, http.StatusConflict, "rename_busy", "上一次改名还没做完，等一会儿再改。")
		return deal{}, false
	}
	return dealOf(t, save, dst, g), true
}

// hand 把一个下载交给 Lumibox，记下它叫什么、是不是 Agent 交的、要存成什么。
// 不跟着 ctx 取消：交到一半页面关了，Lumibox 那边可能已经收下，不能丢了记号。
func (a *lb) hand(ctx context.Context, c *lumibox.Client, connection string, p parcel) (ids []int64, err error) {
	if !a.currentConnection(c, connection) {
		return nil, errDownloadStale
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handWait)
	defer cancel()
	dst := p.folder()
	cfg := a.o.Store.Lumibox()
	if hiddenPath(cfg, dst) {
		return nil, errHiddenFolder
	}
	if !a.visibleMedia(ctx, cfg, dst) {
		return nil, errVaultLocked
	}
	// 不指定整理方式时之前没有读取目标目录，仍要校验加密库。
	if p.plan == nil && !p.agent {
		if _, err := a.readListing(ctx, c, p.dst); err != nil {
			return nil, err
		}
	}
	single := len(p.links) <= 1 && (p.agent || p.title != "" || p.plan != nil)
	if p.agent && a.news == nil {
		return nil, errors.New("请先检查本地任务记录")
	}
	var key string
	if a.news != nil && single {
		key = store.NewID() + store.NewID()
		d := store.Delivery{Key: key, Connection: connection, Owner: p.owner, Title: clip(orElse(p.name, p.title), 300), Folder: dst, At: time.Now().Unix()}
		if p.plan != nil {
			plan := *p.plan
			plan.Agent, plan.URL, plan.Connection = p.agent, c.URL(), connection
			d.Plan = &plan
		}
		a.delivering.Store(key, true)
		defer a.delivering.Delete(key)
		if err := a.news.BeginDelivery(d); err != nil {
			return nil, errors.New("暂时无法记录此次下载，请检查待核对任务和本地存储")
		}
	}
	var created int64
	name := strings.NewReplacer("/", "_", "\\", "_").Replace(clip(p.title, 120)) + ".torrent"
	err = sendOnce(ctx, func(ctx context.Context) error {
		if !a.currentConnection(c, connection) || p.valid != nil && !p.valid() {
			return errDownloadStale
		}
		reply, err := c.Submit(ctx, key, p.links, p.torrent, name, dst, p.place)
		if err != nil {
			return err
		}
		ids = reply.Tasks
		if len(p.links) == 0 {
			ids = []int64{reply.Task}
		}
		created = reply.Created
		if single && len(ids) != 1 {
			return errSilent
		}
		return nil
	})
	if err != nil {
		if key != "" && !errors.Is(err, errSilent) {
			_ = a.news.FinishDelivery(key, 0, 0, false)
		}
		return ids, err
	}
	// 已有明确的成功回执，只是旧连接的任务不能再挂到当前连接上。
	if a.news == nil {
		if !a.currentConnection(c, connection) {
			return nil, errDownloadChanged
		}
		return ids, nil
	}
	if key != "" {
		if !a.currentConnection(c, connection) {
			if err := a.news.DismissDelivery(key); err != nil {
				return nil, errSilent
			}
			return nil, errDownloadChanged
		}
		receipted := created > 0
		if created == 0 && (p.plan != nil || p.agent) {
			for range 2 {
				if t, err := c.Task(ctx, ids[0]); err == nil {
					created = t.CreatedAt
					break
				}
			}
		}
		a.linkMu.Lock()
		defer a.linkMu.Unlock()
		if !a.currentConnection(c, connection) {
			if err := a.news.DismissDelivery(key); err != nil {
				return nil, errSilent
			}
			return nil, errDownloadChanged
		}
		if err := a.news.FinishDelivery(key, ids[0], created, receipted); err != nil {
			return nil, errSilent
		}
		if p.plan != nil {
			a.wake()
		}
		return ids, nil
	}
	// 只有本地回写与切换连接互斥。旧请求迟到的响应不能清掉或覆盖另一边同编号的计划。
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if !a.currentConnection(c, connection) {
		return nil, errDownloadChanged
	}
	if err := a.news.NameTasks(connection, ids, clip(orElse(p.name, p.title), 300), p.agent); err != nil {
		log.Printf("记下载任务的名字：%v", err)
	}
	if err := a.news.DropPlan(ids...); err != nil {
		log.Printf("清掉旧的下载计划：%v", err)
	}
	return ids, nil
}

// handFail 把交给 Lumibox 时的失败写成响应。
func handFail(w http.ResponseWriter, err error) {
	if errors.Is(err, errDownloadStale) {
		writeErr(w, http.StatusConflict, "download_stale", err.Error())
		return
	}
	if errors.Is(err, errDownloadChanged) {
		writeErr(w, http.StatusConflict, "download_changed", err.Error())
		return
	}
	if errors.Is(err, errSilent) {
		writeErr(w, http.StatusBadGateway, "lumibox_silent", err.Error())
		return
	}
	fail(w, err)
}

// ---------- 下载任务里看到的 ----------

// taskRow 是下载任务页上的一行。
type taskRow struct {
	lumibox.Task
	Ref   string   `json:"ref"`
	Agent bool     `json:"agent,omitempty"` // 是 Agent 加的
	Saved *savedAt `json:"saved,omitempty"` // 存到哪里；没有记下的是空的
}

// 任务编号只在一个实例里有效。旧页面不能控制新连接里同号的任务，也不能删除重试后已改变的记录。
func taskRef(connection string, t lumibox.Task) string {
	key := strings.Join([]string{connection, strconv.FormatInt(t.ID, 10), strconv.FormatInt(t.CreatedAt, 10),
		t.State, strconv.Itoa(t.Retries), strconv.FormatInt(t.FinishedAt, 10), strconv.FormatInt(t.Kept, 10)}, "\x00")
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16])
}

type savedAt struct {
	Kind   string   `json:"kind"` // movie | series | comic | novel | other
	Dst    string   `json:"dst"`
	Folder string   `json:"folder"`         // 在 dst 里的哪个文件夹，原样存的是空的
	Work   *workRef `json:"work,omitempty"` // 下完了、在媒体库里打得开时，是哪一部
}

type workRef struct {
	Kind string `json:"kind"` // video | comic | novel
	Dir  string `json:"dir"`
	Name string `json:"name"`
}

// plansFor 只认提交给这个地址的计划。
func (a *lb) plansFor(url string) map[string]store.Plan {
	cfg := a.o.Store.Lumibox()
	plans := a.news.Plans()
	for k, p := range plans {
		if url == "" || p.URL != url || cfg.URL != url || p.Connection == "" || p.Connection != cfg.Connection {
			delete(plans, k)
		}
	}
	return plans
}

// planOf 找出一个任务的计划；编号一样、不是同一个时间建的，是以前那个任务的，不算。
func planOf(t lumibox.Task, plans map[string]store.Plan) (store.Plan, bool) {
	p, ok := plans[strconv.FormatInt(t.ID, 10)]
	return p, ok && (p.Created == t.CreatedAt || p.Created == 0)
}

func (a *lb) savedOf(t lumibox.Task, plans map[string]store.Plan) *savedAt {
	p, ok := planOf(t, plans)
	if !ok {
		return nil
	}
	out := &savedAt{Kind: p.Kind, Dst: p.Dst, Folder: p.Folder}
	if media := mediaOf(names.Kind(p.Kind)); p.Ready && a.libraries().Has(media, p.Dst) {
		out.Work = &workRef{media, p.Dst, p.Folder}
	}
	return out
}

// taskAct 是对一个离线下载任务做一件事。Lumibox 的别的后台任务不让从这里动。
func (a *lb) taskAct(can func(lumibox.Task) bool, act func(ctx context.Context, c *lumibox.Client, t lumibox.Task) (warning string, err error), update func(lumibox.Task, store.Plan)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.NotFound(w, r)
			return
		}
		if a.demo() {
			a.demoAct(w, id, r.Method+path.Base(r.URL.Path))
			return
		}
		connection, c := a.connection(w)
		if c == nil {
			return
		}
		// 暂停时 Lumibox 最多等下载器确认 15 秒，给前置查询和回包留出时间。
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		t, err := c.Task(ctx, id)
		var le *lumibox.Error
		switch {
		case errors.As(err, &le) && le.Status == http.StatusNotFound, err == nil && t.Kind != "offline":
			writeErr(w, http.StatusNotFound, "task_gone", "这个下载已经不在了。")
			return
		case err != nil:
			fail(w, err)
			return
		case t.ID != id || r.URL.Query().Get("ref") != taskRef(connection, t) || !can(t) || !a.currentConnection(c, connection):
			writeErr(w, http.StatusConflict, "task_changed", "这个下载刚刚变了样子，看一眼再点。")
			return
		}
		warning, err := act(ctx, c, t)
		if err != nil {
			fail(w, err)
			return
		}
		a.linkMu.Lock()
		defer a.linkMu.Unlock()
		if !a.currentConnection(c, connection) {
			writeErr(w, http.StatusConflict, "task_changed", "这个下载刚刚变了样子，看一眼再点。")
			return
		}
		if update != nil && a.news != nil {
			if p, ok := planOf(t, a.plansFor(c.URL())); ok {
				update(t, p)
			}
		}
		out := map[string]any{"ok": true}
		if warning != "" {
			out["warning"] = lineText(warning, 300)
		}
		writeJSON(w, http.StatusOK, out)
	}
}

func (a *lb) pauseDownload() http.HandlerFunc {
	return a.taskAct(func(t lumibox.Task) bool {
		return t.CanPause && (t.State == "waiting" || t.State == "running")
	}, func(ctx context.Context, c *lumibox.Client, t lumibox.Task) (string, error) {
		return c.PauseTask(ctx, t.ID)
	}, nil)
}

func (a *lb) resumeDownload() http.HandlerFunc {
	return a.taskAct(func(t lumibox.Task) bool { return t.State == "paused" }, func(ctx context.Context, c *lumibox.Client, t lumibox.Task) (string, error) {
		return c.ResumeTask(ctx, t.ID)
	}, nil)
}

// cancelDownload 取消还没下完的。
func (a *lb) cancelDownload() http.HandlerFunc {
	return a.taskAct(taskAlive, func(ctx context.Context, c *lumibox.Client, t lumibox.Task) (string, error) {
		return c.CancelTask(ctx, t.ID)
	}, nil)
}

// retryDownload 重试没下成、取消了的。下好的那部分不用重新下，只把没存进网盘的接着存；存好以后资料和海报重新来一遍。
func (a *lb) retryDownload() http.HandlerFunc {
	return a.taskAct(func(t lumibox.Task) bool { return t.State == "failed" || t.State == "canceled" }, func(ctx context.Context, c *lumibox.Client, t lumibox.Task) (string, error) {
		return "", c.RetryTask(ctx, t.ID)
	}, func(t lumibox.Task, p store.Plan) {
		if p.Folder != "" {
			was := p
			p.Done, p.Watch, p.Tries = false, false, 0
			a.setPlan(t.ID, was, p)
			a.wake()
		}
	})
}

// dropDownload 是“不要了”：删掉已经结束的任务，它还占着的磁盘一起清掉。存进网盘的不动。
func (a *lb) dropDownload() http.HandlerFunc {
	return a.taskAct(func(t lumibox.Task) bool {
		return t.State == "succeeded" || t.State == "failed" || t.State == "canceled"
	}, func(ctx context.Context, c *lumibox.Client, t lumibox.Task) (string, error) {
		return c.DeleteTask(ctx, t.ID)
	}, func(t lumibox.Task, _ store.Plan) {
		if t.DoneItems == 0 { // 一个都没存进去的，没有什么要整理了
			if err := a.news.DropPlan(t.ID); err != nil {
				log.Printf("清掉下载计划：%v", err)
			}
		}
	})
}
