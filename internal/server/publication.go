package server

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/publisher"
	"github.com/tsienwan/aleph/internal/store"
)

func (c *chat) publicationRoutes(api *http.ServeMux, au *authn) {
	api.HandleFunc("GET /api/v1/publisher", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"vps": c.o.BrowserSocket != "", "sites": publisher.Sites, "accounts": c.o.Store.Get().CreatorAccounts, "drive": creatorDriveInfo(c.o.Store.Lumibox())})
	})
	api.HandleFunc("POST /api/v1/drafts/{id}/archive", c.archiveMaterial)
	api.HandleFunc("POST /api/v1/publisher/accounts", au.fresh(c.creatorAccount))
	api.HandleFunc("GET /api/v1/publisher/extension.zip", c.creatorExtension)
	api.HandleFunc("POST /api/v1/publisher/browser", au.fresh(c.browserControl))
	api.HandleFunc("POST /api/v1/drafts/{id}/publication", c.beginPublish)
	api.HandleFunc("GET /api/v1/drafts/{id}/publication", c.publishState)
	api.HandleFunc("PUT /api/v1/drafts/{id}/publication/media/{n}", c.publishFile)
	api.HandleFunc("POST /api/v1/drafts/{id}/publication/control", c.publishControl)
}

func (c *chat) creatorExtension(w http.ResponseWriter, r *http.Request) {
	u := c.o.site(r.Host)
	if u == nil {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		u = &url.URL{Scheme: scheme, Host: r.Host}
	}
	var buf bytes.Buffer
	if err := publisher.Extension(&buf, u); err != nil {
		publicationInvalid(w)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="aleph-creator.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

func publicationBusy(w http.ResponseWriter) {
	writeErr(w, 409, "publish_busy", "这份作品或平台有待核对的投稿，请先查看进度。")
}
func publicationInvalid(w http.ResponseWriter) {
	writeErr(w, 400, "bad_publication", "请核对平台、账号、文案和素材。支持一段视频或最多九张图片。")
}
func browserOffline(w http.ResponseWriter) {
	writeErr(w, 503, "browser_offline", "无法连接远程浏览器，请检查服务及套接字。")
}

func (c *chat) browserControl(w http.ResponseWriter, r *http.Request) {
	var cmd publisher.Command
	if !readJSON(w, r, &cmd) {
		return
	}
	if cmd.Post != nil || !cmd.Valid() {
		publicationInvalid(w)
		return
	}
	if c.o.BrowserSocket == "" {
		browserOffline(w)
		return
	}
	// 登录、清除账号或导航不能在已确认的投稿下方切换账号。
	c.browserMu.Lock()
	defer c.browserMu.Unlock()
	target, ok := creatorTarget(c.o.Store.Get().CreatorAccounts, cmd.Platform, cmd.Profile)
	if !ok {
		accountConflict(w)
		return
	}
	cmd.Profile = browserSlot(target)
	c.draftMu.Lock()
	for _, j := range c.publications {
		if j.mode == "vps" && j.post.Platform == cmd.Platform &&
			(cmd.Action == "open" || cmd.Action == "forget" || cmd.Action == "fill" || j.slot != cmd.Profile || j.owner != sessionFor(r.Context()) ||
				(cmd.Action == "touch" && (j.phase != "verify" || cmd.Touch.Dial != ""))) {
			c.draftMu.Unlock()
			publicationBusy(w)
			return
		}
	}
	c.draftMu.Unlock()
	rep, err := publisher.Socket(c.o.BrowserSocket).Call(r.Context(), cmd)
	if err != nil || rep.State == "offline" {
		browserOffline(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, rep)
}

// 内存里的作业只能由同一登录会话接手。重启后保留稿件上的待核对状态，不恢复执行。
type publication struct {
	owner, draft, ver, id, mode, phase, dir, slot string
	post                                          publisher.Post
	sources                                       []string
	cloud                                         []*driveMaterial
	ready, writing                                []bool
	cancel                                        context.CancelFunc
	timer, receiptTimer                           *time.Timer
	stopResult                                    string
	started, clicked                              bool
}

type publicationIn struct {
	Cloud      []*driveMaterial `json:"cloud"`
	Profile    string           `json:"profile"`
	ProfileVer string           `json:"profile_ver"`
	Ver        string           `json:"ver"`
	Provider   string           `json:"provider"`
	Confirm    bool             `json:"confirm"`
	Post       publisher.Post   `json:"post"`
	Sources    []string         `json:"sources"`
}

func (c *chat) beginPublish(w http.ResponseWriter, r *http.Request) {
	var in publicationIn
	if !readJSON(w, r, &in) {
		return
	}
	p := in.Post
	owner := sessionFor(r.Context())
	if owner == "" || !in.Confirm || !p.Valid() || (in.Provider != "chrome" && in.Provider != "vps") ||
		len(in.Sources) != len(p.Media) || strings.TrimSpace(p.Caption) != p.Caption || strings.ContainsRune(p.Caption, 0) {
		publicationInvalid(w)
		return
	}
	if len(in.Cloud) != 0 {
		if in.Provider != "vps" || len(in.Cloud) != len(p.Media) {
			publicationInvalid(w)
			return
		}
		for n, ref := range in.Cloud {
			if ref != nil && (in.Sources[n] != "" || !ref.valid(c.o.Store.Lumibox(), p.Media[n])) {
				publicationInvalid(w)
				return
			}
		}
	}
	if in.Provider == "vps" && c.o.BrowserSocket == "" {
		browserOffline(w)
		return
	}
	c.browserMu.Lock()
	defer c.browserMu.Unlock()
	target, ok := creatorTarget(c.o.Store.Get().CreatorAccounts, p.Platform, in.Profile)
	if !ok || target.Ver != in.ProfileVer || target.ID != "" && target.Identity != p.Account {
		accountConflict(w)
		return
	}
	c.draftMu.Lock()
	defer c.draftMu.Unlock()
	d, ok := c.draftToChange(w, r, in.Ver)
	if !ok {
		return
	}
	if d.Platform != p.Platform || p.Title != strings.TrimSpace(d.Title) {
		publicationInvalid(w)
		return
	}
	if d.Status != "draft" {
		publicationBusy(w)
		return
	}
	for _, j := range c.publications {
		if j.draft == d.ID || (j.post.Platform == d.Platform && j.mode == in.Provider) {
			publicationBusy(w)
			return
		}
	}
	if !c.publishSources(d.Chat, in.Sources, p.Media) {
		publicationInvalid(w)
		return
	}
	j := &publication{slot: browserSlot(target), owner: owner, draft: d.ID, ver: randomID("v_"), id: randomID("send_"), phase: "preparing", mode: in.Provider,
		post: p, sources: in.Sources, cloud: in.Cloud, ready: make([]bool, len(p.Media)), writing: make([]bool, len(p.Media))}
	if in.Provider == "vps" {
		socket := publisher.Socket(c.o.BrowserSocket)
		j.dir = filepath.Join(socket.Dir(), j.id)
		if err := os.Mkdir(j.dir, 0700); err != nil {
			browserOffline(w)
			return
		}
	}
	// 先持久化占位，再允许浏览器拿到一次性的执行许可。丢包或进程中断不能导致二次点击。
	d.Status, d.Ver, d.Updated = "submitting", j.ver, time.Now().Unix()
	d.Confirmed = d.Updated
	d.Delivery = &store.DraftDelivery{Profile: target.ID, Alias: target.Alias, Provider: j.mode, Account: p.Account, Caption: p.Caption, Count: len(p.Media), Result: "pending"}
	if err := c.o.Drafts.Put(d); err != nil {
		j.clean()
		writeErr(w, 500, "save_failed", "保存失败。")
		return
	}
	if c.publications == nil {
		c.publications = make(map[string]*publication)
	}
	c.publications[d.ID] = j
	j.timer = time.AfterFunc(15*time.Minute, func() { c.expirePublication(j) })
	writeJSON(w, 200, map[string]any{"draft": d, "job": j.id, "phase": j.phase})
}

func (c *chat) publishState(w http.ResponseWriter, r *http.Request) {
	c.draftMu.Lock()
	defer c.draftMu.Unlock()
	d, ok := c.draftOf(w, r)
	if !ok {
		return
	}
	out := map[string]any{"draft": d}
	if j := c.publications[d.ID]; j != nil {
		out["phase"] = j.phase
		out["submitted"] = j.clicked
		if j.owner == sessionFor(r.Context()) {
			out["job"] = j.id
		}
	}
	writeJSON(w, 200, out)
}

func (c *chat) expirePublication(j *publication) {
	c.draftMu.Lock()
	defer c.draftMu.Unlock()
	if c.publications[j.draft] != j {
		return
	}
	if j.cancel != nil {
		if j.stopResult == "" {
			j.stopResult = "expired"
		}
		j.cancel()
		return
	}
	c.finishPublicationLocked(j, "expired")
}

// 只有明确收到回执才能自动标记发布。提交后断线或平台要求额外确认时保留锁，
// 只能由用户在平台核对后手动标记或解锁。发出点击前的确定失败才可退回编辑。
func (c *chat) finishPublicationLocked(j *publication, result string) {
	if c.publications[j.draft] != j {
		return
	}
	delete(c.publications, j.draft)
	j.timer.Stop()
	if j.receiptTimer != nil {
		j.receiptTimer.Stop()
	}
	if j.stopResult != "" {
		result = j.stopResult
	}
	if j.cancel != nil {
		j.cancel()
	}
	defer j.clean()
	d, ok := c.o.Drafts.Get(j.draft)
	if !ok || d.Ver != j.ver || d.Delivery == nil {
		return
	}
	d.Delivery.Result = result
	switch {
	case j.clicked && result == "success":
		d.Status = "published"
	case j.clicked:
		d.Delivery.Result = "uncertain"
	default:
		d.Status = "draft"
		d.Confirmed = 0
	}
	d.Updated, d.Ver = time.Now().Unix(), randomID("v_")
	// 落盘失败时原来的持久占位仍在，页面会显示需要核对。
	_ = c.o.Drafts.Put(d)
}
