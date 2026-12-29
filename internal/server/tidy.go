package server

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 下载完成以后：照当初记下的计划（见 saving.go）给作品配上资料和海报，新到的集补上标题。
//
// 文件名和目录在 Lumibox 存的时候就定好了，这里只补海报、影视横图和资料文件，已经有的不动。
// 人不在页面上也照样做；Aleph 重启期间下完的，启动时补上。做不成的隔一会儿再试，最多三次，不影响已经下好的东西。

var (
	tidyEvery = 30 * time.Second // 有下载在进行时多久看一次
	tidySlow  = 5 * time.Minute  // 没有在进行的，只剩失败了等人重试的
)

const (
	tidyTries = 3
	tidyWait  = 2 * time.Minute // 一个下载最多花多久
)

// wake 让 tidyLoop 马上看一遍：刚交出去一个新的，或者点了重试。
func (a *lb) wake() {
	select {
	case a.woken <- struct{}{}:
	default:
	}
}

func (a *lb) tidyLoop(ctx context.Context) {
	if a.news == nil {
		return
	}
	for {
		wait := tidySlow
		if a.tidyAll(ctx) {
			wait = tidyEvery
		}
		select {
		case <-ctx.Done():
			return
		case <-a.woken:
		case <-time.After(wait):
		}
	}
}

// tidyAll 把记着的计划看一遍，返回要不要很快再看：有还在下的，或者有做到一半的。
func (a *lb) tidyAll(ctx context.Context) (soon bool) {
	cfg := a.o.Store.Lumibox()
	plans := a.plansFor(cfg.URL)
	for id, p := range plans {
		if p.Done && !p.Watch {
			delete(plans, id)
		}
	}
	if len(plans) == 0 || cfg.URL == "" {
		return false
	}
	c := lumibox.New(cfg.URL, cfg.Token)
	step, cancel := context.WithTimeout(ctx, 30*time.Second)
	ts, err := c.Tasks(step)
	cancel()
	if err != nil { // 连不上不算没做成，等它回来
		return true
	}
	ids := make([]int64, 0, len(plans))
	for k := range plans {
		if id, err := strconv.ParseInt(k, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids) // 按先后来：同一部剧先到的那一集建好资料，后面的只用补标题
	for _, id := range ids {
		if ctx.Err() != nil {
			return false
		}
		p := plans[strconv.FormatInt(id, 10)]
		t, state := findTask(ctx, c, ts, id, p)
		was := p
		if state == taskThere {
			p.Created = t.CreatedAt
			if t.Retries > p.Retries { // 从 Lumibox 直接点重试，之前取消或部分完成的也要重新看
				p.Retries, p.Tries, p.Done, p.Watch = t.Retries, 0, false, false
			}
		}
		switch {
		case state == taskOther || state == taskGone && (p.Watch || p.Created == 0):
			p.Done, p.Watch = true, false
		case p.Done: // 已经整理过或取消，仍在等重试
		case state == taskUnknown || state == taskThere && taskAlive(t):
			soon = true
		case state == taskThere && t.State == "canceled":
			p.Done, p.Watch = true, true
		case state == taskThere && t.State == "failed" && t.DoneItems == 0:
			p.Watch = true
		default: // 已有文件，或原任务清理掉了，只看同一个地址上的目录
			p.Watch = state == taskThere && t.State == "failed"
			soon = a.tidyOne(ctx, c, id, was, p) || soon
			continue
		}
		if was != p {
			a.setPlan(id, was, p)
		}
	}
	return soon
}

type taskState int

const (
	taskThere   taskState = iota
	taskGone              // 清掉了
	taskOther             // 编号已经是别的任务，不能按同名目录猜
	taskUnknown           // 没问到
)

// findTask 找一个计划对应的任务。列表里没有时再单独问一次：Lumibox 只列最近的几百个。
func findTask(ctx context.Context, c *lumibox.Client, ts []lumibox.Task, id int64, p store.Plan) (lumibox.Task, taskState) {
	at := slices.IndexFunc(ts, func(t lumibox.Task) bool { return t.ID == id })
	t := lumibox.Task{}
	if at >= 0 {
		t = ts[at]
	} else {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		var err error
		var le *lumibox.Error
		if t, err = c.Task(ctx, id); errors.As(err, &le) && le.Status == http.StatusNotFound {
			return t, taskGone
		} else if err != nil {
			return t, taskUnknown
		}
	}
	if t.Kind != "offline" || p.Created != 0 && p.Created != t.CreatedAt {
		return t, taskOther
	}
	return t, taskThere
}

func (a *lb) setPlan(id int64, was, p store.Plan) {
	if err := a.news.UpdatePlan(id, was, p); err != nil {
		log.Printf("更新下载计划：%v", err)
	}
}

// tidyOne 整理下好的一个，返回要不要再来。没做成的记一次，隔一会儿再试，满了三次就算了。
func (a *lb) tidyOne(ctx context.Context, c *lumibox.Client, id int64, was, p store.Plan) (again bool) {
	key := p.Connection + "\x00" + strconv.FormatInt(id, 10) + "-" + strconv.FormatInt(p.Created, 10) + "-" + strconv.Itoa(p.Retries)
	if a.tidied.resting(key) {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, tidyWait)
	defer cancel()
	// 管理员可能在任务完成前修改账号根目录。即使用户路径与任务编号恰好相同，
	// 也必须用初始投递回执核对目标后，才能在该目录继续写入资料。
	if p.ReceiptID != "" {
		receipt, err := c.Receipt(ctx, p.ReceiptID, p.ReceiptDst)
		if err != nil {
			var le *lumibox.Error
			if !errors.As(err, &le) || le.Status >= 500 || le.Status == 429 {
				return true
			}
		}
		if err != nil || receipt.Task != id || receipt.Created != p.Created {
			p.Done, p.Watch = true, false
			a.setPlan(id, was, p)
			return false
		}
	}
	ready, err := a.finish(ctx, c, p)
	p.Ready = p.Ready || ready
	var down *offLumibox
	switch {
	case errors.As(err, &down): // Lumibox 的问题不算次数
		again = true
	case err != nil:
		p.Tries++
		if again = p.Tries < tidyTries; !again {
			log.Printf("给下好的作品配资料试了 %d 次都没成：%v", p.Tries, err)
		}
		a.tidied.until(key, time.Duration(p.Tries)*tidyRest)
	}
	p.Done = !again
	a.setPlan(id, was, p)
	return again
}

var tidyRest = time.Minute

// offLumibox 是读不到 Lumibox。
type offLumibox struct{ error }

// finish 给下好的一部作品配资料和海报。ready 说文件夹里认得出能打开的东西了。
func (a *lb) finish(ctx context.Context, c *lumibox.Client, p store.Plan) (ready bool, err error) {
	if !a.currentConnection(c, p.Connection) {
		return false, &offLumibox{errDownloadStale}
	}
	kind := mediaOf(names.Kind(p.Kind))
	if kind == "" || p.Folder == "" {
		return false, nil
	}
	if hiddenPath(a.o.Store.Lumibox(), p.Path()) {
		return false, &offLumibox{errHiddenFolder}
	}
	if a.renaming(p.Path()) {
		return false, &offLumibox{errors.New("正在改名")}
	}
	a.cache.reset() // 新下好的马上看得到
	l, err := c.FreshDir(ctx, p.Dst)
	var le *lumibox.Error
	if err != nil && (!errors.As(err, &le) || le.Status != http.StatusNotFound) {
		return false, &offLumibox{err}
	}
	at := slices.IndexFunc(l.Items, func(e lumibox.Entry) bool { return e.IsDir && e.Name == p.Folder })
	if at < 0 { // 改了名、移走了，不去猜是哪一个；有的网盘刚存完要过一会儿才列得出来
		return false, errors.New("文件夹不在了")
	}
	t := target{c: c, kind: kind, dir: p.Dst, full: p.Path(), e: l.Items[at], series: names.Kind(p.Kind) == names.Series}
	list, err := a.parts(ctx, t)
	if err != nil {
		return false, &offLumibox{err}
	}
	if len(list) == 0 { // 空目录、只有字幕或图片，不能证明已经存进目标作品
		return false, errors.New("文件夹里还没有能打开的作品")
	}
	ready = true

	source, id := p.Source, p.ID
	var known bool
	if a.o.Infos != nil {
		if it, ok := a.o.Infos.Get(kind, p.Dst, p.Folder); ok && it.Gone == 0 && it.Connection == p.Connection { // 所有者已经选过的那条
			source, id = it.Source, it.SourceID
			if t.series && wroteKind(it, "cover") && wroteKind(it, "info") {
				// 旧剧可能还没有横图。只补横图和分集标题，不再处理海报与简介。
				if !a.currentConnection(c, p.Connection) {
					return false, &offLumibox{errDownloadStale}
				}
				a.writeFanart(ctx, t, it, true)
				a.fill(t, list, p.Lang, true)
				return ready, nil
			}
			known = it.SourceID != "" && it.Overview != "" && it.CoverFile() != "" && a.o.Infos.HasImage(it.CoverFile())
		}
	}
	if kind == "video" && !known {
		target := names.Target{Kind: names.Kind(p.Kind), Title: p.Title, Year: p.Year, Season: p.Season}
		if _, found := a.savedVideo(ctx, c, p.Path(), target); found {
			// 已有本地海报和简介，保留这两份，不再按作品名联网查询。
			if !a.currentConnection(c, p.Connection) {
				return false, &offLumibox{errDownloadStale}
			}
			if a.o.Infos != nil {
				if it, ok := a.o.Infos.Get(kind, t.dir, t.e.Name); ok {
					a.writeFanart(ctx, t, it, true)
				} else if p.Source == "tmdb" && tmdbIDRe.MatchString(p.ID) {
					// 以下载时选定的作品为准，绝不读取 NFO 中的外部编号或地址。
					it := store.Info{Kind: kind, Dir: t.dir, Name: t.e.Name, Connection: p.Connection, Source: p.Source, SourceID: p.ID}
					if f := a.writeFanart(ctx, t, it, false); f != nil && f.State == fileFailed {
						return ready, errors.New("横版剧照没有写成")
					}
				}
			}
			return ready, nil
		}
	}
	if id == "" { // 当初没核对上、资料库连不上：再查一次，只认十拿九稳的，名字不改
		g := names.Guess{Kind: names.Kind(p.Kind), Titles: []string{p.Title}, Author: p.Author, Year: p.Year, Season: p.Season}
		switch v := a.check(ctx, g, p.Lang); v.state {
		case matchOK:
			source, id = v.works[0].Source, v.works[0].ID
		case matchDown:
			err = errors.New("资料库连不上")
		}
	}
	cover := false
	if !a.currentConnection(c, p.Connection) {
		return false, &offLumibox{errDownloadStale}
	}
	if id != "" {
		var files []fileState
		var got applied
		got, files, err = a.applyInfo(ctx, t, pick{kind: kind, dir: p.Dst, name: p.Folder, source: source, id: id, lang: p.Lang})
		cover = got.info.CoverFile() != ""
		// 片库的横图有独立的补全任务，取不到时不能阻止分集标题更新。
		if err == nil && slices.ContainsFunc(files, func(f fileState) bool {
			return f.State == fileFailed && (f.Kind != "fanart" || !got.kept)
		}) {
			err = errors.New("海报或资料文件没有写成")
		}
	}
	if kind != "video" && !cover && (err == nil || p.Tries+1 >= tidyTries) { // 资料库里没有图，用书自己的封面
		if e := a.bookCover(ctx, t, list); err == nil {
			err = e
		}
	}
	if err == nil {
		a.fill(t, list, p.Lang, true)
	}
	return ready, err
}

// bookCover 从书自己里面取一张封面，放进作品的文件夹。照看的顺序找第一个打得开的：漫画的压缩包用第一张图；
// epub 里插图和封面混在一起，只要名字说明是封面的。txt、mobi、cbr 里取不出来，不放也不算没做成。
func (a *lb) bookCover(ctx context.Context, t target, list []part) error {
	if !t.e.IsDir {
		return nil
	}
	file, ext := "", ""
	for _, p := range list {
		if _, x := splitExt(p.ID); x == "epub" || x == "cbz" || x == "zip" {
			file, ext = path.Join(t.full, p.ID), x
			break
		}
	}
	if file == "" {
		return nil
	}
	if hiddenPath(a.o.Store.Lumibox(), t.full) {
		return &offLumibox{errHiddenFolder}
	}
	b := &beside{a: a, c: t.c, into: t.full, allowed: func() bool {
		cfg := a.o.Store.Lumibox()
		return !cfg.ReadOnly && !hiddenPath(cfg, t.full) && t.c.Matches(cfg.URL, cfg.Token)
	}}
	var siblings []lumibox.Entry
	err := b.do(ctx, func() (err error) { b.list, err = t.c.FreshDir(ctx, b.into); return err })
	if err == nil {
		siblings, err = a.list(ctx, t.c, t.dir)
	}
	if err != nil {
		return &offLumibox{err}
	}
	isCover := func(e lumibox.Entry) bool {
		stem, ext := splitExt(e.Name)
		return !e.IsDir && imageExt[ext] && slices.ContainsFunc(coverStems, func(s string) bool { return strings.EqualFold(s, stem) })
	}
	if _, old := besideCover(siblings, t.e.Name); old || !b.list.Write || slices.ContainsFunc(b.list.Items, isCover) {
		return nil // 已经有了，或者这里不能写
	}
	var inside []lumibox.ArchiveEntry
	if err := b.do(ctx, func() (err error) { inside, err = t.c.Archive(ctx, file); return err }); err != nil {
		return err
	}
	var images []string
	for _, e := range inside {
		stem, x := splitExt(path.Base(e.Path))
		if e.IsDir || !imageExt[x] || strings.HasPrefix(stem, ".") || e.Size > maxMetaImage {
			continue
		}
		if ext == "epub" && !strings.Contains(strings.ToLower(stem), "cover") && !strings.Contains(stem, "封面") {
			continue
		}
		images = append(images, e.Path)
	}
	inner := pickImage(images)
	if inner == "" {
		return nil
	}
	var img []byte
	if err := b.do(ctx, func() error {
		res, err := t.c.ArchiveFile(ctx, file, inner)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		img, err = io.ReadAll(io.LimitReader(res.Body, maxMetaImage+1))
		return err
	}); err != nil {
		return err
	}
	_, name := coverBeside(t.dir, t.e, savedType(img))
	if name == "" || len(img) > maxMetaImage {
		return nil
	}
	switch b.put(ctx, "cover", name, img, isCover) {
	case fileSaved:
		a.cache.reset()
		if a.o.Infos != nil { // 记下是 Aleph 放的，以后换资料时换得掉
			a.o.Infos.Change(t.kind, t.dir, t.e.Name, func(it *store.Info, had bool) ([]store.Person, bool) {
				if had {
					it.Wrote = append(it.Wrote, store.Wrote{Name: t.e.Name + "/" + name, Sum: sum(img)})
				}
				return nil, had
			})
		}
	case fileFailed:
		return errors.New("封面没有写成")
	}
	return nil
}
