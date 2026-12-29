package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

// 成稿和发布分开。保存只产生可编辑的版本。用户可在官方创作页手动发布，
// 或确认后交给独立浏览器投稿（见 publication.go）。原对话里的助手只能在用户
// 明确选择交给它发布后接收成稿，不能使用创作浏览器的登录信息。

const (
	maxDraftTitle  = 200
	maxDraftBody   = 20000
	maxDraftTags   = 30
	maxDraftTag    = 50
	maxDraftImages = 18
	maxDraftURL    = 2000
)

// 内置平台和自定义平台都沿用草稿的 platform 字段。自定义名称只能是短标签，
// 不接收地址、脚本、换行或发布动作。图文与视频分别走对应的制作流程。
type draftPlatform struct {
	name, guide string
	video       bool
}

var draftPlatforms = map[string]draftPlatform{
	"xiaohongshu": {"小红书", "标题最多 20 个字，正文最多 1000 字，话题标签 3 到 8 个。", false},
	"douyin":      {"抖音", "标题（作品描述）最多 55 个字，正文写口播稿和短视频分镜。", true},
	"bilibili":    {"哔哩哔哩", "给出视频标题、封面文案和简介，正文按章节整理讲解、画面和时间安排。", true},
	"tiktok":      {"TikTok", "按目标受众的语言设计竖屏短视频，注明开场、节奏、字幕与镜头，附简短发布文案。", true},
	"other":       {"其他平台", "", false},
}

var platformLabel = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _.-]{0,31}$`)

func platformInfo(p string) (draftPlatform, bool) {
	if info, ok := draftPlatforms[p]; ok {
		return info, true
	}
	kind, name, ok := strings.Cut(p, ":")
	if !ok || (kind != "post" && kind != "video") || !platformLabel.MatchString(name) || strings.TrimSpace(name) != name {
		return draftPlatform{}, false
	}
	if kind == "video" {
		return draftPlatform{name, "根据目标平台和受众编写视频标题、简介、口播与分镜。", true}, true
	}
	return draftPlatform{name, "根据目标平台和受众编写图文标题、正文和逐图排版建议。", false}, true
}

func platformHeader(p string) string {
	if info, ok := draftPlatforms[p]; ok {
		return info.name
	}
	return p
}

func validPlatform(p string) bool {
	_, ok := platformInfo(p)
	return ok
}

// draftGuide 是附在消息后面、告诉 Agent 怎么写草稿的说明。
func draftGuide(platform string) string {
	var b strings.Builder
	info, _ := platformInfo(platform)
	b.WriteString("（Aleph 的说明：这条要写成待发布的内容，平台是「" + info.name + "」。" + info.guide)
	b.WriteString("请把成稿放进一个 draft 代码块，格式见下面。Aleph 会把它显示成可保存的作品卡片，我确认之后会再发消息让你发布，" +
		"在那之前不要发布，也不要用别的办法发出去。图片只写能直接打开的网址，一行一个，没有就不写这一行。\n")
	b.WriteString("平台字段请原样保留。\n```draft\n平台: " + platformHeader(platform) + "\n标题: 标题\n标签: #标签一 #标签二\n图片: https://example.com/1.jpg\n---\n正文\n```）")
	return b.String()
}

// formatDraft 把草稿写回 draft 代码块。围栏比内容里最长的一串反引号还长：内容来自 Agent，
// 提前结束的话，后面的就成了你对它说的话。标题只占一行，换行变成空格，理由一样。
func formatDraft(d store.Draft) string {
	title, fence := strings.Join(strings.Fields(d.Title), " "), "```"
	for strings.Contains(d.Body+"\n"+title, fence) {
		fence += "`"
	}
	var b strings.Builder
	b.WriteString(fence + "draft\n平台: " + platformHeader(d.Platform) + "\n")
	if title != "" {
		b.WriteString("标题: " + title + "\n")
	}
	if len(d.Tags) > 0 {
		b.WriteString("标签: #" + strings.Join(d.Tags, " #") + "\n")
	}
	for _, u := range d.Images {
		b.WriteString("图片: " + u + "\n")
	}
	b.WriteString("---\n" + d.Body + "\n" + fence)
	return b.String()
}

// publishText 是确认之后发回给 Agent 的那条消息。
func publishText(d store.Draft) string {
	info, _ := platformInfo(d.Platform)
	return "我确认发布这份草稿（编号 " + d.ID + "）。请用你自己的工具把它发布到" + info.name +
		"，标题、正文、标签和图片都照下面的来，不要改动。发好之后把链接发给我；发不了就告诉我原因，不要换别的办法发。\n\n" + formatDraft(d)
}

// draftIn 是页面送来的草稿内容。
type draftIn struct {
	Ver      string   `json:"ver,omitempty"`
	Chat     string   `json:"chat"`
	Platform string   `json:"platform"`
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	Tags     []string `json:"tags"`
	Images   []string `json:"images"`
}

// clean 整理并检查草稿内容，不对时写好响应、返回 false。
func (in *draftIn) clean(w http.ResponseWriter) bool {
	in.Title = strings.TrimSpace(in.Title)
	in.Body = strings.TrimSpace(in.Body)
	if !validPlatform(in.Platform) {
		writeErr(w, http.StatusBadRequest, "bad_platform", "不认识这个平台。")
		return false
	}
	if in.Body == "" && in.Title == "" {
		writeErr(w, http.StatusBadRequest, "bad_draft", "标题和正文不能都是空的。")
		return false
	}
	if utf8.RuneCountInString(in.Title) > maxDraftTitle || utf8.RuneCountInString(in.Body) > maxDraftBody {
		writeErr(w, http.StatusBadRequest, "bad_draft", "标题或正文太长了。")
		return false
	}
	tags := []string{}
	for _, t := range in.Tags {
		t = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(t), "#＃"))
		if t == "" {
			continue
		}
		if utf8.RuneCountInString(t) > maxDraftTag || strings.ContainsAny(t, " \n\r\t") {
			writeErr(w, http.StatusBadRequest, "bad_draft", "标签太长，或者里面有空格。")
			return false
		}
		tags = append(tags, t)
	}
	if len(tags) > maxDraftTags {
		writeErr(w, http.StatusBadRequest, "bad_draft", "标签太多了。")
		return false
	}
	images := []string{}
	for _, u := range in.Images {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		p, err := url.Parse(u)
		if err != nil || (p.Scheme != "https" && p.Scheme != "http") || p.Host == "" || len(u) > maxDraftURL || strings.ContainsAny(u, " \n\r\t") {
			writeErr(w, http.StatusBadRequest, "bad_draft", "图片要写成 http 或 https 开头的网址。")
			return false
		}
		images = append(images, u)
	}
	if len(images) > maxDraftImages {
		writeErr(w, http.StatusBadRequest, "bad_draft", "图片太多了。")
		return false
	}
	in.Tags, in.Images = tags, images
	return true
}

func (in draftIn) sum() string {
	h := sha256.New()
	for _, s := range append([]string{in.Platform, in.Title, in.Body}, append(in.Tags, append([]string{"\x00"}, in.Images...)...)...) {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

// drafts 是草稿存储；打不开时写好响应、返回 nil。
func (c *chat) drafts(w http.ResponseWriter) *store.Drafts {
	if c.o.Drafts == nil {
		writeErr(w, http.StatusServiceUnavailable, "drafts_unavailable", "草稿文件打不开，看一下 Aleph 的日志。")
	}
	return c.o.Drafts
}

func (c *chat) listDrafts(w http.ResponseWriter, r *http.Request) {
	if c.drafts(w) == nil {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"drafts": c.o.Drafts.List(), "projects": c.projects()})
}

func (c *chat) draftOf(w http.ResponseWriter, r *http.Request) (store.Draft, bool) {
	if c.drafts(w) == nil {
		return store.Draft{}, false
	}
	d, ok := c.o.Drafts.Get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "draft_not_found", "没有这份草稿。")
	}
	return d, ok
}

// 由 draftMu 串行保护从核对版本到落盘的全过程。即使正文没变，
// 确认发布或重新保存也要换版本，不能让旧窗口撤回确认或重复交给助手。
func (c *chat) draftToChange(w http.ResponseWriter, r *http.Request, ver string) (store.Draft, bool) {
	d, ok := c.draftOf(w, r)
	if ok && (ver == "" || ver != d.Ver) {
		writeErr(w, http.StatusConflict, "draft_changed", "作品已在别处更新，请刷新后再操作。")
		return store.Draft{}, false
	}
	return d, ok
}

func (c *chat) getDraft(w http.ResponseWriter, r *http.Request) {
	if d, ok := c.draftOf(w, r); ok {
		writeJSON(w, http.StatusOK, map[string]any{"draft": d})
	}
}

// createDraft 存下回答里的一张草稿卡片。同一个对话里一模一样的内容只存一份。
func (c *chat) createDraft(w http.ResponseWriter, r *http.Request) {
	var in draftIn
	if c.drafts(w) == nil || !readJSON(w, r, &in) || !in.clean(w) {
		return
	}
	c.draftMu.Lock()
	defer c.draftMu.Unlock()
	ch, ok := c.o.Chats.Get(in.Chat)
	if !ok {
		writeErr(w, http.StatusNotFound, "chat_not_found", "没有这个会话。")
		return
	}
	if ch.ProductionGroup != "" && (len(ch.Messages) == 0 || ch.Messages[0].Draft != in.Platform) {
		writeErr(w, http.StatusConflict, "bad_platform", "请保留这份成稿的目标平台。")
		return
	}
	sum := in.sum()
	if d, ok := c.o.Drafts.BySum(in.Chat, sum); ok {
		writeJSON(w, http.StatusOK, map[string]any{"draft": d})
		return
	}
	now := time.Now().Unix()
	d := store.Draft{ID: randomID("d_"), Chat: in.Chat, Group: ch.ProductionGroup, Platform: in.Platform, Title: in.Title, Body: in.Body, Tags: in.Tags, Images: in.Images,
		Status: "draft", Sum: sum, Ver: randomID("v_"), Created: now, Updated: now}
	if err := c.o.Drafts.Put(d); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"draft": d})
}

// updateDraft 改草稿。已经发好的不能再改；确认过、还没发好的改了就退回成草稿，要重新确认。
func (c *chat) updateDraft(w http.ResponseWriter, r *http.Request) {
	var in draftIn
	if !readJSON(w, r, &in) || !in.clean(w) {
		return
	}
	c.draftMu.Lock()
	defer c.draftMu.Unlock()
	d, ok := c.draftToChange(w, r, in.Ver)
	if !ok {
		return
	}
	if d.Status == "submitting" {
		publicationBusy(w)
		return
	}
	if d.Status == "published" {
		writeErr(w, http.StatusConflict, "draft_published", "已经发布了，不能再改。")
		return
	}
	if d.Group != "" && d.Platform != in.Platform {
		writeErr(w, http.StatusConflict, "bad_platform", "请保留这份成稿的目标平台。")
		return
	}
	d.Platform, d.Title, d.Body, d.Tags, d.Images = in.Platform, in.Title, in.Body, in.Tags, in.Images
	d.Delivery = nil
	d.Status, d.Confirmed, d.Updated, d.Ver = "draft", 0, time.Now().Unix(), randomID("v_")
	if err := c.o.Drafts.Put(d); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"draft": d})
}

// confirmDraft 是你确认发布：把草稿原样发回给原来那个对话里的 Agent，让它发布。
// 页面送来的 ver 必须和作品当前的版本一致，免得确认的是另一个页面上改之前的样子。
// 已经交给 Agent 一次的，要带着 again 才再发：那一轮中途断了时用；没刷新的旧页面不会带，不会重发。
func (c *chat) confirmDraft(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Ver   string `json:"ver"`
		Again bool   `json:"again"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	c.draftMu.Lock()
	defer c.draftMu.Unlock()
	d, ok := c.draftToChange(w, r, in.Ver)
	if !ok {
		return
	}
	if d.Status != "draft" && !(d.Status == "confirmed" && in.Again) {
		writeErr(w, http.StatusConflict, "draft_not_editable", "这份草稿已经确认过了。")
		return
	}
	c.mu.Lock()
	ch, ok := c.o.Chats.Get(d.Chat)
	if !ok {
		c.mu.Unlock()
		writeErr(w, http.StatusConflict, "chat_not_found", "写这份草稿的对话已经删掉了，没法交回给它发布。")
		return
	}
	// 发布不排队：排着的时候草稿还可能再改，点了确认就该马上交出去
	if c.blockDeleting(w, ch.ID) {
		c.mu.Unlock()
		return
	}
	if c.busy[ch.ID] != "" {
		c.mu.Unlock()
		writeErr(w, http.StatusConflict, "chat_running", "上一条还在回答，等它说完或者先停下。")
		return
	}
	if code, text := c.offline(ch.Agent); code != "" {
		c.mu.Unlock()
		writeErr(w, http.StatusConflict, code, text)
		return
	}
	if c.changedHermes(ch) {
		c.mu.Unlock()
		chatTargetChanged(w)
		return
	}
	now := time.Now().Unix()
	text := publishText(d)
	runID, ok := c.startTurn(w, ch, store.Message{Role: "user", Text: text, At: now}, hermes.Turn{Text: text})
	if !ok {
		return
	}
	d.Delivery = nil
	d.Status, d.Confirmed, d.Updated, d.Ver = "confirmed", now, now, randomID("v_")
	if err := c.o.Drafts.Put(d); err != nil {
		// 已经交给 Agent 了，记不下状态也照样返回，页面上能看到对话
		writeJSON(w, http.StatusOK, map[string]any{"draft": d, "chat": ch.ID, "run": runID, "warn": "状态没存下：" + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"draft": d, "chat": ch.ID, "run": runID})
}

// publishedDraft 只记录发布结果。用户在官方创作页完成发布时明确传 manual，
// 无需先交给 Agent，不能把打开创作页、复制文案当成已经发布。
func (c *chat) publishedDraft(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Link   string `json:"link"`
		Ver    string `json:"ver"`
		Manual bool   `json:"manual"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	c.draftMu.Lock()
	defer c.draftMu.Unlock()
	d, ok := c.draftToChange(w, r, in.Ver)
	if !ok {
		return
	}
	in.Link = strings.TrimSpace(in.Link)
	if in.Link != "" {
		p, err := url.Parse(in.Link)
		if err != nil || (p.Scheme != "https" && p.Scheme != "http") || p.Hostname() == "" || p.User != nil || len(in.Link) > maxDraftURL {
			writeErr(w, http.StatusBadRequest, "bad_publish_link", "链接要是 http 或 https 开头的网址。")
			return
		}
	}
	if d.Status == "submitting" && (c.publications[d.ID] != nil || !in.Manual) {
		publicationBusy(w)
		return
	}
	if d.Status == "draft" && !in.Manual {
		writeErr(w, http.StatusConflict, "draft_not_confirmed", "还没确认发布。")
		return
	}
	if d.Status == "published" {
		writeErr(w, http.StatusConflict, "draft_published", "已经发布了，不能再改。")
		return
	}
	if d.Status == "submitting" && d.Delivery != nil {
		d.Delivery.Result = "manual"
	} else {
		d.Delivery = nil
	}
	d.Status, d.Link, d.Updated, d.Ver = "published", in.Link, time.Now().Unix(), randomID("v_")
	if err := c.o.Drafts.Put(d); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"draft": d})
}

func (c *chat) deleteDraft(w http.ResponseWriter, r *http.Request) {
	c.draftMu.Lock()
	defer c.draftMu.Unlock()
	d, ok := c.draftToChange(w, r, r.URL.Query().Get("ver"))
	if !ok {
		return
	}
	if d.Status == "submitting" {
		publicationBusy(w)
		return
	}
	if err := c.o.Drafts.Delete(d.ID); err != nil {
		if errors.Is(err, store.ErrNoDraft) {
			writeErr(w, http.StatusNotFound, "draft_not_found", "没有这份草稿。")
			return
		}
		writeErr(w, http.StatusInternalServerError, "save_failed", "删除失败："+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
