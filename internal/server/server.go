// Package server 是 Aleph 的 HTTP 服务：接口、安全响应头和嵌入的网页。
package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/tsienwan/aleph/internal/memory"
	"github.com/tsienwan/aleph/internal/store"
	"github.com/tsienwan/aleph/internal/update"
)

// Options 是启动服务需要的东西。
type Options struct {
	BrowserSocket string // 非空时使用独立创作浏览器的 Unix 套接字
	Version       string
	Static        fs.FS         // 构建好的前端；还没构建时为 nil
	Demo          bool          // 没有连接 Lumibox 时返回演示数据，用来检查界面
	Store         *store.Store  // 连接设置
	Chats         *store.Chats  // 聊天记录
	Drafts        *store.Drafts // 发布草稿；为 nil 时从聊天记录所在的目录打开
	Infos         *store.Infos  // 联网查来的封面和简介
	Remux         RemuxOptions  // 视频转换；Dir 为空时不转换
	// PublicURL 是对外访问 Aleph 的地址，例如 https://aleph.example.com；为 nil 时只能用本机回环地址访问。
	// 允许的主机名、Passkey 认的站点、Cookie 要不要 Secure 都由它决定，不看请求里的转发头。
	PublicURL *url.URL
	// AltURLs 是备用地址（ParseAltURLs 解析过的）：也能打开 Aleph 的其他公开地址。
	AltURLs []*url.URL
	// Updater 检查和安装新版本；为 nil 时（测试里）没有更新的接口。
	Updater *update.Updater
	// 服务退出时中止并等待已脱离网页请求的文件任务，沿用 HTTP 停机时限。
	RegisterShutdown func(func(context.Context))

	// loops 收下要在后台一直跑的事（检查更新、推送、告警、备份）。只有 New 会真的跑起来，测试里不跑。
	loops *[]func(context.Context)
}

func (o Options) loop(f func(context.Context)) {
	if o.loops != nil {
		*o.loops = append(*o.loops, f)
	}
}

// New 返回完整的 HTTP 处理器。
func New(o Options) http.Handler {
	var loops []func(context.Context)
	o.loops = &loops
	_, _, h := build(o)
	for _, f := range loops {
		go f(context.Background())
	}
	return h
}

func build(o Options) (*authn, *sunny, http.Handler) {
	mux := http.NewServeMux()
	a := newLB(o)
	hw := newHO(o)
	ch := newChat(o)
	ch.drive = a
	ch.team, ch.leadNote = hw.guide, hw.leadNote
	su := newSunny(o)
	au := newAuthn(o)
	a.folders.auth = au
	au.onForget = func(hash string) {
		a.folders.lockSession(hash)
		a.streams.stopSession(hash)
		a.rx.viewers.stopSession(hash)
	}

	// open 是不用登录就能访问的接口：只有启动信息和登录本身。
	open := http.NewServeMux()
	open.HandleFunc("GET /api/v1/boot", func(w http.ResponseWriter, r *http.Request) {
		st := o.Store.Get()
		out := map[string]any{"needs_setup": st.Auth.Password == "", "authed": false, "passkey": len(st.Auth.Passkeys) > 0}
		if au.authed(r) {
			out["authed"] = true
			out["version"] = o.Version
			out["demo"] = o.Demo && st.Lumibox.URL == ""
			out["remux"] = a.rx.available()
			out["hosts"] = st.Hosts
			out["no_hosts"] = o.Store.HostsDisabled()
			out["services"] = map[string]bool{"lumibox": st.Lumibox.URL != "", "hostower": st.Hostower.URL != "" || (o.Demo && st.Lumibox.URL == ""), "hostower_chats": st.Hosts && st.Hostower.URL != "" && st.Hostower.ChatToken != "", "hermes": st.Hermes.URL != "", "openclaw": st.OpenClaw.URL != "", "codex": st.Codex.URL != "", "sunny": st.Sunny.URL != "", "sunny_eye": st.Sunny.Eye.Model != ""}
		}
		writeJSON(w, http.StatusOK, out)
	})
	open.HandleFunc("POST /api/v1/auth/setup/begin", au.setupBegin)
	open.HandleFunc("POST /api/v1/auth/setup/finish", au.setupFinish)
	open.HandleFunc("POST /api/v1/auth/login", au.login)
	open.HandleFunc("POST /api/v1/auth/passkey/begin", au.passkeyLoginBegin)
	open.HandleFunc("POST /api/v1/auth/passkey/finish", au.passkeyLoginFinish)
	open.HandleFunc("POST /api/v1/auth/logout", au.logout)

	api := http.NewServeMux()
	api.HandleFunc("GET /api/v1/auth/me", au.me)
	api.HandleFunc("POST /api/v1/auth/verify/begin", au.verifyBegin)
	api.HandleFunc("POST /api/v1/auth/verify", au.verify)
	// 下面带 au.fresh 的操作要求在几分钟内当场验证过身份（见 auth.go 的 fresh）。
	api.HandleFunc("POST /api/v1/auth/passkeys/begin", au.fresh(au.passkeyAddBegin))
	api.HandleFunc("POST /api/v1/auth/passkeys/finish", au.passkeyAddFinish)
	api.HandleFunc("DELETE /api/v1/auth/passkeys/{id}", au.fresh(au.passkeyDelete))
	// 登录过的设备，见 sessions.go。
	api.HandleFunc("GET /api/v1/auth/sessions", au.sessions)
	api.HandleFunc("GET /api/v1/auth/bill-sessions", au.billSessions)
	api.HandleFunc("POST /api/v1/auth/bill-sessions", au.fresh(au.pairBill))
	api.HandleFunc("DELETE /api/v1/auth/sessions/{id}", au.fresh(au.sessionRevoke))
	api.HandleFunc("POST /api/v1/auth/sessions/revoke-others", au.fresh(au.sessionsRevokeOthers))
	// 登录记录、改密码、换验证器、恢复码，见 account.go。
	api.HandleFunc("GET /api/v1/auth/logins", au.loginLog)
	api.HandleFunc("POST /api/v1/auth/password", au.fresh(au.setPassword))
	api.HandleFunc("POST /api/v1/auth/totp/begin", au.fresh(au.totpBegin))
	api.HandleFunc("POST /api/v1/auth/totp/finish", au.totpFinish)
	api.HandleFunc("POST /api/v1/auth/recovery", au.fresh(au.newRecovery))
	// 首页：在看的（按最近看的排）和最近添加的（按修改时间排）。
	api.HandleFunc("GET /api/v1/home", func(w http.ResponseWriter, r *http.Request) {
		cfg := o.Store.Lumibox()
		cont, added := a.recents(r.Context(), maxContinue), a.added(r.Context())
		if o.Demo && o.Store.Lumibox().URL == "" {
			cont, added = inProgress(demoItems), demoItems
		}
		favs := a.favoritesFor(r.Context(), maxContinue)
		if o.Demo && o.Store.Lumibox().URL == "" {
			favs = []Item{}
		}
		a.addBackdrops(cfg, cont, added, favs)
		writeJSON(w, http.StatusOK, map[string]any{"continue": cont, "added": added, "favorites": favs})
	})
	// 等你处理的事（顶栏的铃铛），见 inbox.go。
	ib := newInbox(o, hw, ch, a)
	// 主机告警，见 alerts.go。
	ib.al = newAlarms(o, hw)
	if a.news != nil {
		ib.al.calm = a.news.Recall
	}
	o.loop(ib.al.loop)
	api.HandleFunc("GET /api/v1/settings/alerts", ib.al.get)
	api.HandleFunc("PUT /api/v1/settings/alerts", ib.al.set)
	// 备份和恢复，见 backup.go。
	data := store.Data{Store: o.Store, Chats: o.Chats, Drafts: ch.o.Drafts, News: a.news, Infos: o.Infos, History: a.foot.h}
	if su.book != nil {
		data.CheckMemory, data.SetMemory = memory.Check, su.book.Replace
	}
	ib.bk = newBackups(o, data, func() {
		a.cache.reset()
		hw.reset()
	})
	o.loop(ib.bk.loop)
	api.HandleFunc("GET /api/v1/backup", ib.bk.get)
	api.HandleFunc("POST /api/v1/backup/export", au.fresh(ib.bk.export))
	api.HandleFunc("POST /api/v1/backup/inspect", au.fresh(ib.bk.inspect))
	api.HandleFunc("POST /api/v1/backup/restore", au.fresh(ib.bk.restore))
	api.HandleFunc("PUT /api/v1/backup/cloud", au.fresh(ib.bk.setCloud))
	api.HandleFunc("POST /api/v1/backup/cloud/run", ib.bk.cloudNow)
	api.HandleFunc("POST /api/v1/backup/snapshots", ib.bk.snapNow)
	api.HandleFunc("DELETE /api/v1/backup/snapshots/{id}", au.fresh(ib.bk.deleteSnap))
	api.HandleFunc("GET /api/v1/inbox", ib.handle)
	api.HandleFunc("POST /api/v1/inbox/read", ib.read)
	o.loop(a.followLoop)
	o.loop(a.removalLoop)
	o.loop(a.renameLoop)
	o.loop(a.tidyLoop)
	o.loop(a.infoLoop)
	o.loop(a.fanartLoop)

	// 推送通知，见 push.go。
	pu := newPusher(o, ib)
	registerProactive(api, au, ch, hw, pu)
	ch.onDone = pu.agentDone
	o.loop(pu.watch)
	api.HandleFunc("GET /api/v1/push", pu.get)
	api.HandleFunc("POST /api/v1/push/subscribe", pu.subscribe)
	api.HandleFunc("POST /api/v1/push/renew", pu.renew)
	api.HandleFunc("POST /api/v1/push/unsubscribe", pu.unsubscribe)
	api.HandleFunc("PUT /api/v1/push/events", pu.setEvents)
	api.HandleFunc("POST /api/v1/push/test", pu.test)
	api.HandleFunc("GET /api/v1/diagnostics", diag{a, hw, ch}.handle)
	api.HandleFunc("POST /api/v1/storage/clear", a.clearStore)
	api.HandleFunc("GET /api/v1/settings/video-cache", a.videoCache)
	api.HandleFunc("PUT /api/v1/settings/video-cache", a.videoCache)
	// 快速打开、随便挑一部，见 jump.go；足迹见 history.go。
	api.HandleFunc("GET /api/v1/jump", jumper{a, hw, ch}.handle)
	api.HandleFunc("GET /api/v1/random", a.random)
	api.HandleFunc("GET /api/v1/history", a.history)
	api.HandleFunc("POST /api/v1/history", a.setHistory)
	registerLedger(o, api)
	api.HandleFunc("GET /api/v1/media", a.media)
	api.HandleFunc("GET /api/v1/cover", a.cover)
	api.HandleFunc("GET /api/v1/item", a.item)
	// 给一部作品改名，连里面的文件和旁边的一起，见 titlerename.go。
	api.HandleFunc("POST /api/v1/title/rename", a.titleRename)
	api.HandleFunc("POST /api/v1/title/rename/preview", a.titleRenamePreview)
	api.HandleFunc("GET /api/v1/title/rename/{id}", a.titleRenameState)
	api.HandleFunc("GET /api/v1/pages", a.pages)
	api.HandleFunc("GET /api/v1/page", a.page)
	api.HandleFunc("GET /api/v1/stream", a.stream)
	api.HandleFunc("POST /api/v1/stream/stop", a.stopStream)
	api.HandleFunc("GET /api/v1/bookmarks", a.bookmarks)
	api.HandleFunc("POST /api/v1/bookmarks", a.addBookmark)
	api.HandleFunc("DELETE /api/v1/bookmarks/{id}", a.deleteBookmark)
	api.HandleFunc("GET /api/v1/subtitles", a.subtitles)
	api.HandleFunc("GET /api/v1/subtitle", a.subtitleFile)
	api.HandleFunc("POST /api/v1/remux", a.remuxStart)
	api.HandleFunc("POST /api/v1/remux/probe", a.videoProbe)
	api.HandleFunc("POST /api/v1/remux/stop", a.remuxStop)
	api.HandleFunc("GET /api/v1/remux/{id}/live.m3u8", a.livePlaylist)
	api.HandleFunc("GET /api/v1/remux/{id}/chunks.mp4", a.liveChunks)
	api.HandleFunc("GET /api/v1/remux/{id}/live.mp4", a.liveVideo)
	api.HandleFunc("GET /api/v1/remux/{id}", a.remuxStatus)
	api.HandleFunc("GET /api/v1/remux/{id}/file", a.remuxFile)
	api.HandleFunc("GET /api/v1/text", a.text)
	api.HandleFunc("GET /api/v1/doc", a.doc)
	api.HandleFunc("PUT /api/v1/progress", a.saveProgress)
	api.HandleFunc("PUT /api/v1/progress/mark", a.markProgress)
	api.HandleFunc("PUT /api/v1/tweaks", a.setTweak)
	api.HandleFunc("PUT /api/v1/favorites", a.setFavorite)
	api.HandleFunc("PUT /api/v1/books/title", a.setComicTitle)
	api.HandleFunc("GET /api/v1/meta/search", a.metaSearch)
	api.HandleFunc("GET /api/v1/meta/poster", a.metaPoster)
	api.HandleFunc("GET /api/v1/meta/image", a.metaImage)
	api.HandleFunc("POST /api/v1/meta", a.metaApply)
	api.HandleFunc("POST /api/v1/meta/fill", a.metaFill)
	api.HandleFunc("POST /api/v1/meta/person", a.metaPerson)
	api.HandleFunc("DELETE /api/v1/meta", a.metaClear)
	api.HandleFunc("GET /api/v1/settings/meta", a.metaSettings)
	api.HandleFunc("PUT /api/v1/settings/meta", au.fresh(a.setMetaKey))
	registerBookAccount(api, au, o.Store)
	newBookShelf(a).register(api, au)
	newBookImports(a).register(api, au)
	api.HandleFunc("GET /api/v1/books/extension", bookExtension)
	registerCustomSkills(api, au, o.Store)
	registerCredentials(api, au, o.Store)
	api.HandleFunc("GET /api/v1/settings/skills/ebook-library/file", ebookSkillFile)
	api.HandleFunc("GET /api/v1/search", a.search)
	api.HandleFunc("POST /api/v1/offline", a.offline)
	api.HandleFunc("GET /api/v1/offline", a.downloads)
	api.HandleFunc("POST /api/v1/offline/{id}/cancel", a.cancelDownload())
	api.HandleFunc("POST /api/v1/offline/{id}/pause", a.pauseDownload())
	api.HandleFunc("POST /api/v1/offline/{id}/resume", a.resumeDownload())
	api.HandleFunc("POST /api/v1/offline/{id}/retry", a.retryDownload())
	api.HandleFunc("DELETE /api/v1/offline/{id}", a.dropDownload())
	// 找外部资源，见 resources.go。
	rs := &resources{a: a, su: su}
	api.HandleFunc("GET /api/v1/settings/indexer", rs.get)
	api.HandleFunc("PUT /api/v1/settings/indexer", au.fresh(rs.connect))
	api.HandleFunc("DELETE /api/v1/settings/indexer", au.fresh(rs.disconnect))
	api.HandleFunc("GET /api/v1/resources", rs.search)
	api.HandleFunc("POST /api/v1/names/guess", rs.guess)
	api.HandleFunc("POST /api/v1/names/match", rs.match)
	api.HandleFunc("POST /api/v1/names/ask", rs.ask)
	api.HandleFunc("POST /api/v1/names/correction", rs.correct)
	api.HandleFunc("POST /api/v1/resources/library", rs.library)
	api.HandleFunc("POST /api/v1/resources/{id}/download", rs.download)
	ar := newAgentRes(rs)
	subs := newFollows(ar)
	ib.follows = subs
	ar.follows = subs
	api.HandleFunc("POST /api/v1/resource-follows/permission", au.fresh(subs.permission))
	api.HandleFunc("GET /api/v1/resource-follows", subs.list)
	api.HandleFunc("POST /api/v1/resource-follows", subs.write(au))
	api.HandleFunc("POST /api/v1/resource-follows/{id}", subs.write(au))
	api.HandleFunc("POST /api/v1/resource-follows/{id}/{action}", subs.write(au))
	o.loop(subs.loop)
	ch.cards, hw.cards = ar, ar
	api.HandleFunc("GET /api/v1/resources/chats/{id}", ar.chatDownloads)
	api.HandleFunc("POST /api/v1/resources/chats/{id}/pick", ar.pickCandidate)
	api.HandleFunc("POST /api/v1/resources/chats/{id}/library", ar.candidateLibrary)
	ib.resources = ar
	o.loop(ar.reconcile)
	api.HandleFunc("GET /api/v1/settings/indexer/links", ar.links)
	api.HandleFunc("POST /api/v1/settings/skills/aleph-resources", au.fresh(ar.setResourceSkill))
	api.HandleFunc("POST /api/v1/settings/indexer/links", au.fresh(ar.addLink))
	api.HandleFunc("DELETE /api/v1/settings/indexer/links/{id}", au.fresh(ar.removeLink))
	api.HandleFunc("POST /api/v1/settings/indexer/grants", au.fresh(ar.editGrant))
	api.HandleFunc("PUT /api/v1/settings/indexer/grants/{id}", au.fresh(ar.editGrant))
	api.HandleFunc("DELETE /api/v1/settings/indexer/grants/{id}", au.fresh(ar.editGrant))
	api.HandleFunc("POST /api/v1/settings/indexer/grants/{id}/rotate", au.fresh(ar.editGrant))
	api.HandleFunc("GET /api/v1/resources/requests", ar.requests)
	api.HandleFunc("POST /api/v1/resources/requests/{id}/folder", ar.requestFolder)
	api.HandleFunc("POST /api/v1/resources/requests/{id}/approve", ar.approve)
	api.HandleFunc("POST /api/v1/resources/requests/{id}/reject", ar.reject)
	api.HandleFunc("POST /api/v1/settings/indexer/agent", au.fresh(ar.open))
	api.HandleFunc("PUT /api/v1/settings/indexer/agent", au.fresh(ar.setDirs))
	api.HandleFunc("DELETE /api/v1/settings/indexer/agent", au.fresh(ar.close))
	mux.Handle("/agent-resources", ar.serve()) // 给 Agent 找资源、存进网盘：只认单独的密钥（见 mcp.go、agentres.go）
	api.HandleFunc("GET /api/v1/files", a.files)
	api.HandleFunc("POST /api/v1/files/privacy/begin", a.beginFolderProof)
	api.HandleFunc("POST /api/v1/files/privacy/unlock", a.unlockFolder)
	api.HandleFunc("GET /api/v1/files/privacy", a.hiddenFolders)
	api.HandleFunc("GET /api/v1/files/privacy/status", a.hiddenStatus)
	api.HandleFunc("POST /api/v1/files/privacy/restore", a.restoreFolder)
	api.HandleFunc("POST /api/v1/files/privacy/lock", a.lockFolders)
	api.HandleFunc("POST /api/v1/files/privacy/touch", a.touchFolder)
	api.HandleFunc("GET /api/v1/files/thumb", a.fileThumb)
	api.HandleFunc("GET /api/v1/files/download", a.download)
	api.HandleFunc("GET /api/v1/files/raw", a.raw)
	api.HandleFunc("PUT /api/v1/files/upload", a.upload)
	api.HandleFunc("POST /api/v1/files/mkdir", a.mkdir)
	api.HandleFunc("POST /api/v1/files/rename", a.rename)
	api.HandleFunc("POST /api/v1/files/remove", a.remove)
	api.HandleFunc("GET /api/v1/settings", a.getSettings)
	api.HandleFunc("PUT /api/v1/settings/lumibox", au.fresh(a.connect))
	api.HandleFunc("DELETE /api/v1/settings/lumibox", au.fresh(a.disconnect))
	api.HandleFunc("PUT /api/v1/settings/libraries", a.setLibraries)
	api.HandleFunc("GET /api/v1/lumibox/dirs", a.dirs)
	api.HandleFunc("GET /api/v1/settings/hostower", hw.getSettings)
	api.HandleFunc("GET /api/v1/settings/hermes", ch.getSettings)
	api.HandleFunc("PUT /api/v1/settings/hermes", au.fresh(ch.connect))
	api.HandleFunc("DELETE /api/v1/settings/hermes", au.fresh(ch.disconnect))
	api.HandleFunc("PUT /api/v1/settings/hermes/providers", ch.setProvider)
	api.HandleFunc("GET /api/v1/settings/openclaw", ch.getClaw)
	api.HandleFunc("PUT /api/v1/settings/openclaw", au.fresh(ch.connectClaw))
	api.HandleFunc("DELETE /api/v1/settings/openclaw", au.fresh(ch.disconnectClaw))
	api.HandleFunc("GET /api/v1/settings/codex", ch.getCodex)
	api.HandleFunc("PUT /api/v1/settings/codex", au.fresh(ch.connectCodex))
	api.HandleFunc("DELETE /api/v1/settings/codex", au.fresh(ch.disconnectCodex))
	api.HandleFunc("GET /api/v1/chats", ch.list)
	api.HandleFunc("GET /api/v1/chats/search", ch.find)
	api.HandleFunc("GET /api/v1/chats/library", ch.library)
	api.HandleFunc("POST /api/v1/chats/send", ch.send)
	registerProduction(api, ch)
	ch.publicationRoutes(api, au)
	api.HandleFunc("GET /api/v1/drafts", ch.listDrafts)
	api.HandleFunc("POST /api/v1/drafts", ch.createDraft)
	api.HandleFunc("GET /api/v1/drafts/{id}", ch.getDraft)
	api.HandleFunc("PUT /api/v1/drafts/{id}", ch.updateDraft)
	api.HandleFunc("DELETE /api/v1/drafts/{id}", ch.deleteDraft)
	api.HandleFunc("POST /api/v1/drafts/{id}/confirm", ch.confirmDraft)
	api.HandleFunc("POST /api/v1/drafts/{id}/published", ch.publishedDraft)
	api.HandleFunc("GET /api/v1/chats/models", ch.modelList)
	api.HandleFunc("PUT /api/v1/chats/files", ch.upload)
	api.HandleFunc("GET /api/v1/chats/files/{id}", ch.file)
	// Agent 在回答里交给你的文件，见 made.go。
	api.HandleFunc("GET /api/v1/chats/made", ch.madeList)
	api.HandleFunc("POST /api/v1/chats/made", ch.madeFetch)
	// 看 Agent 做的网页是什么效果，见 page.go。
	api.HandleFunc("POST /api/v1/chats/pages", ch.putPage)
	api.HandleFunc("GET /api/v1/chats/pages/{id}", ch.page)
	api.HandleFunc("GET /api/v1/chats/{id}", ch.get)
	api.HandleFunc("DELETE /api/v1/chats/{id}", ch.remove)
	api.HandleFunc("PUT /api/v1/chats/{id}/title", ch.rename)
	// 排着队的消息，见 queue.go。
	api.HandleFunc("POST /api/v1/chats/{id}/queue/go", ch.resume)
	api.HandleFunc("DELETE /api/v1/chats/{id}/queue/{q}", ch.withdraw)
	api.HandleFunc("POST /api/v1/chats/{id}/queue/{q}/tell", ch.tell)
	api.HandleFunc("GET /api/v1/chats/runs/{id}/stream", ch.stream)
	api.HandleFunc("POST /api/v1/chats/runs/{id}/approval", ch.approve)
	api.HandleFunc("POST /api/v1/chats/runs/{id}/answer", ch.answer)
	api.HandleFunc("POST /api/v1/chats/runs/{id}/stop", ch.stop)
	// 小葵的聊天：独立的、没有工具的模型接口，见 sunny.go。
	api.HandleFunc("GET /api/v1/settings/sunny", su.get)
	api.HandleFunc("PUT /api/v1/settings/sunny", au.fresh(su.connect))
	api.HandleFunc("DELETE /api/v1/settings/sunny", au.fresh(su.disconnect))
	// 她看漫画用的模型和天气，见 eye.go、weather.go。
	api.HandleFunc("PUT /api/v1/settings/sunny/eye", au.fresh(su.setEye))
	api.HandleFunc("DELETE /api/v1/settings/sunny/eye", au.fresh(su.clearEye))
	sky := &weather{o: o}
	su.page, su.ffmpeg, su.sky = a.pageBytes, a.rx.ffmpeg, sky
	api.HandleFunc("GET /api/v1/weather", sky.get)
	api.HandleFunc("GET /api/v1/weather/places", sky.places)
	api.HandleFunc("PUT /api/v1/settings/weather", sky.set)
	if su.book != nil {
		a.onWatch, a.onRename, a.onRemove = su.book.Watch, su.book.Renamed, su.book.Removed
	}
	if su.book != nil {
		rc := &recall{o.Store, su.book}
		api.HandleFunc("POST /api/v1/sunny/memory/agent", au.fresh(rc.open))
		api.HandleFunc("DELETE /api/v1/sunny/memory/agent", rc.close)
		mux.Handle("/agent-memory", rc.serve()) // 给 Agent 查记忆：只认单独的密钥（见 mcp.go、recall.go）
	}
	api.HandleFunc("GET /api/v1/sunny/memory", su.memories)
	api.HandleFunc("POST /api/v1/sunny/memory", su.memoryAdd)
	api.HandleFunc("PUT /api/v1/sunny/memory", su.memoryPause)
	api.HandleFunc("DELETE /api/v1/sunny/memory", au.fresh(su.memoryDo(su.memoryClear)))
	api.HandleFunc("PUT /api/v1/sunny/memory/{id}", su.memoryEdit)
	api.HandleFunc("DELETE /api/v1/sunny/memory/{id}", su.memoryDo(su.memoryForget))
	api.HandleFunc("GET /api/v1/sunny/chat", su.history)
	api.HandleFunc("POST /api/v1/sunny/chat", su.say)
	api.HandleFunc("DELETE /api/v1/sunny/chat", su.clear)
	api.HandleFunc("PUT /api/v1/settings/hostower", au.fresh(hw.connect))
	api.HandleFunc("DELETE /api/v1/settings/hostower", au.fresh(hw.disconnect))
	api.HandleFunc("PUT /api/v1/settings/hosts", hw.show)
	api.HandleFunc("GET /api/v1/hosts", hw.list)
	// Hostower 里的会话，见 hostchats.go。
	api.HandleFunc("GET /api/v1/hostower/agents", hw.linkAgents)
	api.HandleFunc("GET /api/v1/hostower/resource-targets", hw.resourceTargets)
	api.HandleFunc("PUT /api/v1/hostower/agents/own", hw.linkMerge)
	api.HandleFunc("GET /api/v1/hostower/models", hw.linkModels)
	api.HandleFunc("POST /api/v1/hostower/bots", hw.linkBotCreate)
	api.HandleFunc("GET /api/v1/hostower/bots/{host}/{profile}", hw.linkBot)
	api.HandleFunc("PUT /api/v1/hostower/bots/{host}/{profile}", hw.linkBotEdit)
	api.HandleFunc("GET /api/v1/hostower/library", hw.linkLibrary)
	api.HandleFunc("GET /api/v1/hostower/chats/search", hw.linkFind)
	api.HandleFunc("GET /api/v1/hostower/chats", hw.linkChats)
	api.HandleFunc("POST /api/v1/hostower/chats", hw.linkSend)
	api.HandleFunc("GET /api/v1/hostower/chats/{id}", hw.linkChat)
	api.HandleFunc("PUT /api/v1/hostower/chats/{id}/title", hw.linkTitle)
	api.HandleFunc("PUT /api/v1/hostower/groups", hw.linkGroup)
	api.HandleFunc("POST /api/v1/hostower/chats/{id}/stop", hw.linkStop)
	api.HandleFunc("GET /api/v1/hostower/chats/{id}/file", hw.linkFile)
	// 排着队的消息，见 hostqueue.go。
	api.HandleFunc("POST /api/v1/hostower/chats/{id}/queue/go", hw.linkResume)
	api.HandleFunc("DELETE /api/v1/hostower/chats/{id}/queue/{q}", hw.linkWithdraw)
	use := &activity{}
	if o.Updater != nil {
		up := &updates{o: o, u: o.Updater}
		api.HandleFunc("GET /api/v1/update", up.get)
		api.HandleFunc("PUT /api/v1/update", up.set)
		api.HandleFunc("POST /api/v1/update/check", up.check)
		api.HandleFunc("POST /api/v1/update/apply", up.apply)
		o.Updater.SetQuiet(func() bool { return use.quiet() && ch.idle() && hw.idle() && a.rx.idle() })
	}
	api.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not_found", "接口不存在")
	})

	inUse := use.watch(api)
	// 受限会话只进入这一条写入路径，不能进入通用 API 路由。两种登录都要通过 guard。
	bill := use.watch(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		au.captureBill(w, r, r.Context().Value(billSessionKey{}).(store.Session))
	}))
	// 接口先过 guard，再看是不是公开的接口，其余的都要登录。
	gate := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == billCapturePath || len(r.Header.Values(billHeader)) > 0 {
			session, ok := au.billLogin(r)
			if !ok {
				writeErr(w, http.StatusUnauthorized, "unauthorized", "请检查记账设备是否已配对或已过期。")
				return
			}
			bill.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), billSessionKey{}, session)))
			return
		}
		if _, pattern := open.Handler(r); pattern != "" {
			open.ServeHTTP(w, r)
			return
		}
		if !au.authed(r) {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "请先登录。")
			return
		}
		inUse.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), folderSessionKey{}, sessionHash(r))))
	})

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	mux.Handle("/api/", guard(o.site, gate))
	// 给 Agent 下载附件用的链接：不用登录，靠签名和过期时间保护（见 attach.go）。
	mux.HandleFunc("GET /agent-files/{id}/{name}", ch.agentFile)
	mux.Handle("/", static(o.Static, func(r *http.Request) bool { return o.Store.Get().Hosts && au.authed(r) }))
	return au, su, headers(o.site, mux)
}

// guard 是所有接口的第一道检查，登录之前和之后都生效：
// 一、只接受用本机回环地址或启动时给的公开地址访问，别的网站没法用域名重新绑定的办法碰到接口；
// 二、写请求必须同源（主机名和协议都要对上），别的网站没法替你提交。经由公开地址访问时协议必须是公开地址的协议
// （https 的站点不认 http 页面发来的写请求）；本机回环地址上 http、https 都认（本机可能另有一层 https 代理）。
func guard(site func(host string) *url.URL, next http.Handler) http.Handler {
	hostOK := func(hostport string) bool {
		if site(hostport) != nil {
			return true
		}
		host := hostport
		if h, _, err := net.SplitHostPort(hostport); err == nil {
			host = h
		}
		host = strings.ToLower(strings.Trim(host, "[]"))
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return true
		}
		return host == "localhost"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostOK(r.Host) {
			writeErr(w, http.StatusForbidden, "host_not_allowed", "只能用本机地址，或者启动时用 -public-url、-alt-urls 给出的地址访问 Aleph。")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			origin, err := url.Parse(r.Header.Get("Origin"))
			scheme := origin != nil && (origin.Scheme == "http" || origin.Scheme == "https")
			if u := site(r.Host); err == nil && u != nil {
				scheme = origin.Scheme == u.Scheme
			}
			if err != nil || origin.Host == "" || origin.Host != r.Host || !scheme {
				writeErr(w, http.StatusForbidden, "bad_origin", "写请求必须来自 Aleph 自己的页面。")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// writeBig 和 writeJSON 一样回 200，只是浏览器支持时压过再发，用在会话、列表、媒体库这类能到几百 KB 的接口上。
// 不在所有接口外面统一包一层：那样事件流、视频、上传和下载也要经过它，而且带着密钥的响应不能压（压缩后的长短会漏出内容）。
func writeBig(w http.ResponseWriter, r *http.Request, v any) {
	b, err := json.Marshal(v)
	if err != nil || len(b) < 1024 { // 很短的压了反而更大
		writeJSON(w, http.StatusOK, v)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	out, done := gzipBody(w, r)
	out.Write(b)
	done()
}

// headers 给所有响应加安全头。内容安全策略禁止内联脚本和一切第三方来源；封面图片由 Aleph 转发，所以也是同源的。
// 不加 Cross-Origin-Opener-Policy：设置页的“用 Hostower 一键开启”要靠 window.opener 和 Hostower 打开的窗口互发消息。
func headers(site func(host string) *url.URL, next http.Handler) http.Handler {
	const csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
		"connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
	// 页面用不到摄像头、麦克风、定位这些，明确关掉；全屏（播放视频）和 Passkey 照常可用。
	const permissions = "camera=(), microphone=(), geolocation=(), payment=(), usb=(), serial=(), bluetooth=()"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", permissions)
		// 只在经由 https 公开地址访问时要求浏览器以后都用 https；本机回环地址上是 http，不能加。
		if u := site(r.Host); u != nil && u.Scheme == "https" {
			h.Set("Strict-Transport-Security", "max-age=15552000")
		}
		next.ServeHTTP(w, r)
	})
}
