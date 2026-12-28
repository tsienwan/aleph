package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 详情页的改名：一部作品的文件夹改名时，里面以旧名字开头的文件（视频、字幕、封面）和旁边同系列的“第几话”一起改；
// 作品是单个文件时，同名的字幕、封面、别的格式一起改。只碰这部作品自己的东西，别的一概不动。
// 漫画、小说的文件夹叫“书名 (作者)”，里面的卷和话只写书名：“星港漫游 (林某)/星港漫游 Vol.01.cbz”。
//
// 改名交给 Lumibox 在后台做：对象存储上改名等于复制，一部片可能要很久。进行到哪里记在 news.json 里，Aleph 重启以后接着等。
// 做完不听它说的，自己重新列一遍目录：新名字在、旧名字不在的才算改成，进度、收藏这些只跟着真的改成了的走。

const (
	renameTitleMax = 90               // 片名最多多少字节，和 names.Clean 截断的长度一样：太长的直接说，不悄悄截掉
	renameEvery    = 30 * time.Second // 隔多久看一次有没有没跟完的
	renameLost     = 24 * time.Hour   // 任务已经结束、目录一直读不到时，最多等多久
)

// 测试里会改短。
var (
	renameWait   = 8 * time.Second        // 请求里最多等多久
	renamePoll   = 300 * time.Millisecond // 多久问一次进度
	renameSilent = 30 * time.Second       // 交出去没有回话时，至少等多久才看结果
)

// renames 记着哪几次改名已经有人在跟，免得后台循环和请求各跟一遍。
type renames struct {
	start sync.Mutex // 查完能不能改、到记下来之间拿着：连点两次不会都交出去

	mu   sync.Mutex
	busy map[string]bool
}

func (x *renames) claim(id string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.busy[id] {
		return false
	}
	if x.busy == nil {
		x.busy = map[string]bool{}
	}
	x.busy[id] = true
	return true
}

func (x *renames) free(id string) {
	x.mu.Lock()
	delete(x.busy, id)
	x.mu.Unlock()
}

var (
	yearRe     = regexp.MustCompile(`^(?:19|20)\d\d$`)
	yearTailRe = regexp.MustCompile(` \((?:19|20)\d\d\)$`)
)

// startsWith 报告 name 是不是以 prefix 开头、而且后面不是字母、汉字或数字：“群星渡口外传”不算以“群星渡口”开头。
func startsWith(name, prefix string) bool {
	rest, ok := strings.CutPrefix(name, prefix)
	next, _ := utf8.DecodeRuneInString(rest)
	return ok && prefix != "" && !unicode.IsLetter(next) && !unicode.IsDigit(next)
}

// retitled 把以旧名字开头的文件名换成新名字开头。swaps 是旧名字和对应的新名字，长的在前；都对不上时 ok 是 false。
func retitled(name string, swaps [][2]string) (string, bool) {
	for _, s := range swaps {
		if startsWith(name, s[0]) {
			return s[1] + name[len(s[0]):], true
		}
	}
	return "", false
}

// sidecarExt 是跟着视频改名的附属文件：它们的名字是“视频名.语言.扩展名”。
var sidecarExt = set("srt", "ass", "ssa", "vtt", "sub", "idx", "sup", "mka", "nfo")

// ownNames 是媒体库软件认的固定名字，不带扩展名。作品正好叫这个名字时，它们也不跟着改。
var ownNames = set("movie", "tvshow", "season", "poster", "folder", "cover", "fanart", "backdrop", "banner", "logo")

func ownFile(e lumibox.Entry) bool {
	stem, ext := splitExt(strings.ToLower(e.Name))
	return !e.IsDir && (ext == "nfo" || imageExt[ext]) && ownNames[stem]
}

// renamePlan 算出要改哪些名字。siblings 是作品所在的目录，inside 是作品里面的各个目录（键是相对作品的路径，最外层是空的），
// was 是资料里的片名。author 只有漫画、小说有，写了作者就不写年份。新名字已经被占着的那几个不改，记在 Kept 里。
func renamePlan(t target, title, year, author, was string, siblings []lumibox.Entry, inside map[string][]lumibox.Entry) store.Rename {
	r := store.Rename{Kind: t.kind, Dir: t.dir, Old: t.e.Name}
	book := t.kind != "video"
	name := title
	switch {
	case book && author != "":
		name = names.WorkFolder(title, author)
	case year != "":
		name += " (" + year + ")"
	}
	// put 记下一处；from 是相对路径，taken 是它那一层现在有的名字
	put := func(list *[]store.Pair, from, to string, taken []lumibox.Entry) {
		switch {
		case path.Base(from) == to:
		case len(to) > 255 || slices.ContainsFunc(taken, func(e lumibox.Entry) bool { return e.Name != path.Base(from) && strings.EqualFold(e.Name, to) }) ||
			slices.ContainsFunc(*list, func(p store.Pair) bool { return path.Dir(p.From) == path.Dir(from) && strings.EqualFold(p.To, to) }):
			r.Kept = append(r.Kept, store.Kept{Name: from, Code: "exists"})
		default:
			*list = append(*list, store.Pair{From: from, To: to})
		}
	}
	image := func(rest string) bool { // “作品名.jpg”“作品名-poster.jpg”
		stem, ext := splitExt("x" + rest)
		return imageExt[ext] && (stem == "x" || stem == "x"+posterSuffix)
	}
	if !t.e.IsDir {
		stem, _ := splitExt(t.e.Name)
		r.New = name + t.e.Name[len(stem):]
		moveFanart := !book && !fanartConflict(siblings, t.e)
		conflict := moveFanart && fanartConflict(siblings, lumibox.Entry{Name: r.New})
		for _, e := range siblings {
			if moveFanart && fanartRank(t.e, e) > 0 {
				// 保留横图标签和原扩展名，例如“雾港-Fanart.PNG”。
				to := name + e.Name[strings.LastIndexByte(e.Name, '-'):]
				if conflict {
					r.Kept = append(r.Kept, store.Kept{Name: e.Name, Code: "exists"})
				} else {
					put(&r.Beside, e.Name, to, siblings)
				}
				continue
			}
			rest, ok := strings.CutPrefix(e.Name, stem)
			if !ok || e.IsDir || e.Name == t.e.Name || rest == "" {
				continue
			}
			s, ext := splitExt(e.Name)
			// 本片恰好叫“雾港-fanart”时，同名图片也可能属于“雾港”，不能贸然改名。
			if !book && s == stem && imageExt[ext] && slices.ContainsFunc(siblings, func(other lumibox.Entry) bool {
				_, x := splitExt(other.Name)
				return !other.IsDir && videoExt[x] && fanartRank(other, e) > 0
			}) {
				continue
			}
			format := s == stem && kindExts[t.kind][ext] // 同名的别的格式
			if format || image(rest) || rest[0] == '.' && sidecarExt[ext] {
				put(&r.Beside, e.Name, name+rest, siblings)
			}
		}
		return r
	}
	r.New = name
	swaps := [][2]string{{t.e.Name, name}, {yearTailRe.ReplaceAllString(t.e.Name, ""), title}, {was, title}}
	if book {
		swaps = append(swaps, [2]string{workTitle(t.e.Name), title})
	}
	slices.SortStableFunc(swaps, func(a, b [2]string) int { return len(b[0]) - len(a[0]) })
	// 旧文件夹名里没写年份时，里面的集也不加：标准的集名是“片名 S01E02.mkv”，电影才是“片名 (年份).mkv”
	episode := func(dir, file string) bool {
		stem, _ := splitExt(file)
		_, _, ok := episodeOf(t.e.Name, file)
		ok = ok && stem != t.e.Name // 片名自己带数字的，“群星渡口2”不是第 2 集
		return t.kind == "video" && (ok || dir != "") && !yearTailRe.MatchString(t.e.Name)
	}
	// 书名后面什么都没有的是整本，和文件夹同名；后面还写着卷、话、番外的只用书名
	bookFile := func(e lumibox.Entry) (string, bool) {
		stem, ext := e.Name, ""
		if !e.IsDir {
			stem, _ = splitExt(e.Name)
			ext = e.Name[len(stem):]
		}
		for _, s := range swaps {
			if !startsWith(stem, s[0]) {
				continue
			}
			rest := stem[len(s[0]):]
			if copyRe.ReplaceAllString(rest, "") == "" {
				return name + rest + ext, true
			}
			return title + rest + ext, true
		}
		return "", false
	}
	dirs := []string{}
	for d := range inside {
		dirs = append(dirs, d)
	}
	slices.Sort(dirs)
	for _, d := range dirs {
		for _, e := range inside[d] {
			if e.IsDir && t.kind != "comic" || strings.HasPrefix(e.Name, ".") || ownFile(e) {
				continue
			}
			to, ok := retitled(e.Name, swaps)
			if book {
				to, ok = bookFile(e)
			}
			if ok && startsWith(e.Name, t.e.Name) && episode(d, e.Name) {
				to = title + e.Name[len(t.e.Name):]
			}
			if ok {
				put(&r.Inside, path.Join(d, e.Name), to, inside[d])
			}
		}
	}
	series := groupEntries(t.kind, siblings).series
	for _, e := range siblings {
		rest, _ := strings.CutPrefix(e.Name, t.e.Name)
		if series[e.Name] == t.e.Name || !e.IsDir && rest != e.Name && rest != "" && image(rest) {
			put(&r.Beside, e.Name, name+rest, siblings)
		}
	}
	return r
}

// taken 报告新名字是不是已经被别的作品占着：同名的，或者（单个文件时）去掉扩展名以后同名的，那样会和它合成一项。
func taken(t target, r store.Rename, siblings []lumibox.Entry) bool {
	stem := r.New
	if !t.e.IsDir {
		stem, _ = splitExt(r.New)
	}
	return slices.ContainsFunc(siblings, func(e lumibox.Entry) bool {
		if e.Name == t.e.Name || slices.ContainsFunc(r.Beside, func(p store.Pair) bool { return p.From == e.Name }) {
			return false
		}
		s, ext := splitExt(e.Name)
		return strings.EqualFold(e.Name, r.New) || !t.e.IsDir && (e.IsDir && strings.EqualFold(e.Name, stem) || kindExts[t.kind][ext] && strings.EqualFold(s, stem))
	})
}

// sendRename 把一次改名交给 Lumibox，返回任务编号。文件夹和它里面的名字合在一对里：对象存储上只复制一遍。
func sendRename(ctx context.Context, c *lumibox.Client, r store.Rename) (int64, error) {
	pair := func(p store.Pair) lumibox.Rename { return lumibox.Rename{From: p.From, To: p.To} }
	main := lumibox.Rename{From: r.Old, To: r.New}
	for _, p := range r.Inside {
		main.Inside = append(main.Inside, pair(p))
	}
	pairs := []lumibox.Rename{}
	if r.Old != r.New || len(main.Inside) > 0 {
		pairs = append(pairs, main)
	}
	for _, p := range r.Beside {
		pairs = append(pairs, pair(p))
	}
	return c.BatchRename(ctx, r.Dir, pairs)
}

// renameView 是给页面看的一次改名。name 是这部作品现在叫什么。
func (a *lb) renameView(r store.Rename) map[string]any {
	// 任务结束到页面来问之间也可能切换连接。保留原记录，但不让旧结果引导页面打开另一台上的同名文件。
	if cfg := a.o.Store.Lumibox(); r.URL != cfg.URL || r.Connection == "" || r.Connection != cfg.Connection {
		r.State, r.Error, r.Detail, r.Kept = "failed", "rename_changed", "", nil
	}
	name := r.Old
	if r.State == "done" || r.State == "partial" {
		name = r.New
	}
	kept := r.Kept
	if kept == nil || r.State == "running" {
		kept = []store.Kept{}
	}
	out := map[string]any{"id": r.ID, "state": r.State, "kind": r.Kind, "dir": r.Dir, "name": name, "to": r.New, "kept": kept}
	if r.Error != "" {
		out["error"] = map[string]string{"code": r.Error, "message": renameErrors[r.Error], "detail": r.Detail}
	}
	return out
}

var renameErrors = map[string]string{
	"rename_failed":  "没改成，名字还是原来的。",
	"rename_both":    "没改完：新旧两个名字现在都在，里面都可能有东西。到文件页看看，留一个。",
	"rename_gone":    "找不到了：新旧两个名字都不在，可能在别处改过或删掉了。",
	"rename_unread":  "Lumibox 一直读不到，不知道改成了没有。",
	"rename_changed": "Lumibox 连接已更换，请确认当前连接和文件名。",
}

// renameConnection 在查完目录和准备提交时都要核实一次；改名不能沿用另一个连接查到的文件。
func (a *lb) renameConnection(w http.ResponseWriter, c *lumibox.Client, connection string) bool {
	if a.currentConnection(c, connection) {
		return true
	}
	writeErr(w, http.StatusConflict, "rename_changed", renameErrors["rename_changed"])
	return false
}

// renameJob 读一次改名的请求，算出要改哪些名字；busy 是新名字已经有别的作品在用。不对时已经写好响应。
func (a *lb) renameJob(ctx context.Context, w http.ResponseWriter, r *http.Request) (t target, job store.Rename, busy, ok bool) {
	var in struct {
		Kind  string `json:"kind"`
		Dir   string `json:"dir"`
		Name  string `json:"name"`
		Title string `json:"title"`
		Year  string `json:"year"`

		Author string `json:"author"` // 漫画、小说的作者；空着就只写书名
	}
	if !readJSON(w, r, &in) {
		return
	}
	cfg := a.o.Store.Lumibox()
	if cfg.URL == "" {
		writeErr(w, http.StatusConflict, "not_connected", "还没有连接 Lumibox。")
		return
	}
	title, year := names.Clean(in.Title), strings.TrimSpace(in.Year)
	if title == "" || len(strings.TrimSpace(in.Title)) > renameTitleMax {
		writeErr(w, http.StatusBadRequest, "bad_work_title", "写个名字，最多三十个字左右。")
		return
	}
	if year != "" && !yearRe.MatchString(year) {
		writeErr(w, http.StatusBadRequest, "bad_year", "年份写四位数，不知道就空着。")
		return
	}
	t, err := a.lookupIn(ctx, cfg, in.Kind, in.Dir, in.Name)
	if err != nil {
		a.notFoundOrFail(w, err)
		return
	}
	if a.editable(w, t.full) == "" {
		return
	}
	siblings, err := a.list(ctx, t.c, t.dir)
	inside := map[string][]lumibox.Entry{}
	if err == nil && t.e.IsDir {
		inside, err = a.insideOf(ctx, t)
	}
	if err != nil {
		fail(w, err)
		return
	}
	if !a.renameConnection(w, t.c, cfg.Connection) {
		return
	}
	was := ""
	if a.o.Infos != nil {
		info, _ := a.o.Infos.Get(t.kind, t.dir, t.e.Name)
		was = names.Clean(info.Title)
	}
	author := names.Author(in.Author)
	job = renamePlan(t, title, year, author, was, siblings, inside)
	job.Connection = cfg.Connection
	if len(job.New) > 255 {
		writeErr(w, http.StatusBadRequest, "bad_work_title", "写个名字，最多三十个字左右。")
		return
	}
	job.Title, job.Year = lineText(in.Title, 200), year
	if t.kind != "video" {
		job.Author = author
	}
	return t, job, taken(t, job, siblings), true
}

// titleRenamePreview 是改名弹窗里的“会改成”：和真的改用同一套算法，什么都不动。
func (a *lb) titleRenamePreview(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	_, job, busy, ok := a.renameJob(ctx, w, r)
	if !ok {
		return
	}
	state, n := "ok", len(job.Inside)+len(job.Beside)
	switch {
	case busy:
		state = "exists"
	case job.Old == job.New && n == 0:
		state = "same"
	}
	writeJSON(w, http.StatusOK, map[string]any{"to": job.New, "state": state, "files": n, "kept": len(job.Kept)})
}

// titleRename 给一部作品改名。改得快的当场给结果，慢的先回 running，页面再用编号来问。
func (a *lb) titleRename(w http.ResponseWriter, r *http.Request) {
	if a.news == nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "更新记录的文件读不了，看看日志。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	a.cache.reset() // 重名要照现在的目录查
	t, job, busy, ok := a.renameJob(ctx, w, r)
	if !ok {
		return
	}
	if busy {
		writeErr(w, http.StatusConflict, "rename_exists", "已经有一部叫这个名字的，换一个。")
		return
	}
	c := t.c
	job.ID, job.URL, job.Started, job.State = store.NewID(), c.URL(), time.Now().Unix(), "running"
	if job.Old == job.New && len(job.Inside)+len(job.Beside) == 0 {
		a.linkMu.Lock()
		defer a.linkMu.Unlock()
		if !a.renameConnection(w, c, job.Connection) {
			return
		}
		a.retitle(job)
		if job.State = "done"; len(job.Kept) > 0 {
			job.State = "partial"
		}
		writeJSON(w, http.StatusOK, a.renameView(job))
		return
	}
	if len(job.Inside) > 0 {
		info, err := c.Token(ctx)
		if err != nil {
			fail(w, err)
			return
		}
		if info.RenameInside == 0 {
			writeErr(w, http.StatusConflict, "rename_old", "现在的 Lumibox 还不能连里面的文件一起改名，先更新 Lumibox。只改文件夹的名字可以去文件页。")
			return
		}
	}
	if !a.bookRename(ctx, w, t, job) {
		return
	}
	var err error
	job.Task, err = sendRename(ctx, c, job)
	var le *lumibox.Error
	if errors.As(err, &le) && le.Status < 500 { // 明说不收的
		a.jobs.free(job.ID)
		if err := a.news.DropRename(job.ID); err != nil {
			log.Printf("去掉没收下的改名：%v", err)
		}
		fail(w, err)
		return
	}
	// 没有回话的（err 不空，或者是中间的代理报的错）不知道收下了没有：当作收下了，照实际的名字看结果
	if err := a.news.PutRename(job); err != nil {
		log.Printf("记下改名的任务：%v", err)
	}
	done := make(chan store.Rename, 1)
	go func(r store.Rename) {
		defer a.jobs.free(r.ID)
		done <- a.trackRename(context.Background(), c, r)
	}(job)
	select {
	case job = <-done:
	case <-time.After(renameWait):
	case <-r.Context().Done():
	}
	writeJSON(w, http.StatusOK, a.renameView(job))
}

// bookRename 查一遍能不能改，能就在交出去之前先记下来：交出去以后断电也知道有这回事。不能改时已经写好响应。
func (a *lb) bookRename(ctx context.Context, w http.ResponseWriter, t target, job store.Rename) bool {
	a.jobs.start.Lock()
	defer a.jobs.start.Unlock()
	if !a.canRename(ctx, w, t.c, t.full) {
		return false
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if !a.renameConnection(w, t.c, job.Connection) || a.editable(w, t.full) == "" {
		return false
	}
	a.jobs.claim(job.ID) // 先占住再记，后台循环不会抢先去跟
	if err := a.news.PutRename(job); err != nil {
		a.jobs.free(job.ID)
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return false
	}
	return true
}

// titleRenameState 是一次改名现在怎么样了。
func (a *lb) titleRenameState(w http.ResponseWriter, r *http.Request) {
	if a.news != nil {
		for _, x := range a.news.Renames() {
			if x.ID == r.PathValue("id") {
				writeJSON(w, http.StatusOK, a.renameView(x))
				return
			}
		}
	}
	writeErr(w, http.StatusNotFound, "not_found", "没有这次改名，可能已经过去很久了。")
}

// insideOf 列出一部作品里要跟着改名的那几个目录：最外层，视频还有各个季文件夹。
func (a *lb) insideOf(ctx context.Context, t target) (map[string][]lumibox.Entry, error) {
	top, err := a.list(ctx, t.c, t.full)
	if err != nil {
		return nil, err
	}
	out := map[string][]lumibox.Entry{"": top}
	for _, e := range top {
		if _, ok := names.ReadSeasonFolder(e.Name); ok && e.IsDir && t.kind == "video" {
			if out[e.Name], err = a.list(ctx, t.c, path.Join(t.full, e.Name)); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// canRename 看 full 现在能不能改名：正在改的、有下载正往里存的都要等一等，不然下载会按旧名字再建一个文件夹。
// 不能改时已经写好响应。
func (a *lb) canRename(ctx context.Context, w http.ResponseWriter, c *lumibox.Client, full string) bool {
	if a.renaming(full) {
		writeErr(w, http.StatusConflict, "rename_busy", "上一次改名还没做完，等一会儿再改。")
		return false
	}
	if a.incoming(ctx, c, full) {
		writeErr(w, http.StatusConflict, "rename_downloading", "有下载正往里面存，等它下完再改名。")
		return false
	}
	return true
}

// renaming 报告 full（或者它里面、它外面那一层）是不是正在改名。
func (a *lb) renaming(full string) bool {
	if a.news == nil {
		return false
	}
	cfg := a.o.Store.Lumibox()
	return slices.ContainsFunc(a.news.Renames(), func(r store.Rename) bool {
		if r.Ended > 0 || r.URL != cfg.URL || r.Connection == "" || r.Connection != cfg.Connection {
			return false
		}
		names := []string{r.Old, r.New}
		for _, p := range r.Beside {
			names = append(names, p.From, p.To)
		}
		return slices.ContainsFunc(names, func(n string) bool {
			p := path.Join(r.Dir, n)
			return within(full, p) || within(p, full)
		})
	})
}

// incoming 报告有没有下载正往 full 里存。任务列表读不到时当作有：说不准的时候不改。
func (a *lb) incoming(ctx context.Context, c *lumibox.Client, full string) bool {
	if a.news == nil {
		return false
	}
	plans := a.plansFor(c.URL())
	for id, p := range plans {
		if p.Done && !p.Watch || !within(p.Path(), full) {
			delete(plans, id)
		}
	}
	if len(plans) == 0 {
		return false
	}
	ts, err := c.Tasks(ctx)
	if err != nil {
		return true
	}
	// 列表只含最近的一批任务。慢下载可能还在跑，必须像整理资料时一样按编号再查。
	for key, p := range plans {
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			continue
		}
		t, state := findTask(ctx, c, ts, id, p)
		if state == taskUnknown || state == taskThere && taskAlive(t) {
			return true
		}
	}
	return false
}

func taskAlive(t lumibox.Task) bool {
	return t.State == "waiting" || t.State == "running" || t.State == "paused"
}

// watchRename 重启后按记录里的地址恢复，绝不把旧任务编号拿到另一个 Lumibox 上问。
func (a *lb) watchRename(ctx context.Context, r store.Rename) store.Rename {
	cfg := a.o.Store.Lumibox()
	return a.trackRename(ctx, lumibox.New(cfg.URL, cfg.Token), r)
}

// trackRename 始终跟着交出任务的连接。ctx 结束时没做完的留着，下次启动接着跟。
func (a *lb) trackRename(ctx context.Context, c *lumibox.Client, r store.Rename) store.Rename {
	wait := renamePoll
	for {
		if r.URL == "" || r.URL != c.URL() || !a.currentConnection(c, r.Connection) {
			return a.endRename(r, "failed", "rename_changed", "")
		}
		step, cancel := context.WithTimeout(ctx, time.Minute)
		t, over := a.renameTask(step, c, &r)
		if !a.currentConnection(c, r.Connection) {
			cancel()
			return a.endRename(r, "failed", "rename_changed", "")
		}
		if over {
			if out, ok := a.settleRename(step, c, r, t); ok {
				cancel()
				return out
			}
			if time.Since(time.Unix(r.Started, 0)) > renameLost {
				cancel()
				return a.endRename(r, "failed", "rename_unread", "")
			}
		}
		cancel()
		select {
		case <-ctx.Done():
			return r
		case <-time.After(wait):
		}
		wait = min(wait*3/2, 5*time.Second)
	}
}

// renameTask 问一次任务的进度；over 是已经结束了，或者早就不在了。
func (a *lb) renameTask(ctx context.Context, c *lumibox.Client, r *store.Rename) (t lumibox.Task, over bool) {
	if r.Task == 0 {
		// 交出去时没有回话，不知道是哪个任务：等到没有改名的任务在跑了，再照实际的名字看结果
		ts, err := c.Tasks(ctx)
		busy := slices.ContainsFunc(ts, func(x lumibox.Task) bool { return x.Kind == "rename" && taskAlive(x) })
		return t, err == nil && !busy && time.Since(time.Unix(r.Started, 0)) > renameSilent
	}
	t, err := c.Task(ctx, r.Task)
	var le *lumibox.Error
	switch {
	case errors.As(err, &le) && le.Status == http.StatusNotFound:
		return lumibox.Task{}, true
	case err != nil:
		return t, false
	case r.Created == 0:
		r.Created = t.CreatedAt
		if err := a.news.PutRename(*r); err != nil {
			log.Printf("记下改名的任务：%v", err)
		}
	case r.Created != t.CreatedAt: // 任务清空以后编号给了别的任务
		return lumibox.Task{}, true
	}
	return t, !taskAlive(t)
}

// settleRename 重新列一遍目录，看哪些真的改成了，记录只跟着这些走。目录读不到时 ok 是 false，过一会儿再来。
func (a *lb) settleRename(ctx context.Context, c *lumibox.Client, r store.Rename, t lumibox.Task) (store.Rename, bool) {
	read := func(dir string) (map[string]bool, error) {
		if err := a.acquire(ctx); err != nil {
			return nil, err
		}
		defer a.release()
		entries, err := c.List(ctx, dir)
		names := map[string]bool{}
		for _, e := range entries {
			names[e.Name] = true
		}
		var le *lumibox.Error
		if errors.As(err, &le) && le.Status == http.StatusNotFound {
			return names, nil
		}
		return names, err
	}
	why := func(name string) string {
		for _, f := range t.Failures {
			if strings.HasSuffix(f.Path, "/"+name) {
				return f.Error
			}
		}
		return t.Error
	}
	beside, err := read(r.Dir)
	if err != nil {
		return r, false
	}
	moved := beside[r.New] && (r.Old == r.New || !beside[r.Old])
	both := beside[r.New] && beside[r.Old] && r.Old != r.New
	now := r.Old
	if moved {
		now = r.New
	}
	var moves []store.Move
	kept := slices.Clone(r.Kept)
	if !both { // 两个都在时不知道哪些文件在哪边，记录都留在旧的上
		dirs := map[string]map[string]bool{}
		for _, p := range r.Inside {
			d := path.Dir(p.From) // 最外层是“.”
			if dirs[d] == nil {
				if dirs[d], err = read(path.Join(r.Dir, now, d)); err != nil {
					return r, false
				}
			}
			if from := path.Base(p.From); dirs[d][p.To] && !dirs[d][from] {
				moves = append(moves, store.Move{Dir: path.Join(r.Dir, r.Old, d), Old: from, New: p.To})
			} else {
				kept = append(kept, store.Kept{Name: p.From, Code: "failed", Detail: why(p.From)})
			}
		}
	}
	for _, p := range r.Beside {
		if beside[p.To] && !beside[p.From] {
			moves = append(moves, store.Move{Dir: r.Dir, Old: p.From, New: p.To})
		} else {
			kept = append(kept, store.Kept{Name: p.From, Code: "failed", Detail: why(p.From)})
		}
	}
	if moved && r.Old != r.New {
		moves = append(moves, store.Move{Dir: r.Dir, Old: r.Old, New: r.New}) // 最后换作品自己的：前面几条里写的都是旧名字
	}
	// 列目录时可能已经换了连接。核实之后到进度、资料、下载计划全记好之前，不让设置切到另一边。
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	cfg := a.o.Store.Lumibox()
	if r.URL != c.URL() || r.Connection == "" || r.Connection != cfg.Connection || !c.Matches(cfg.URL, cfg.Token) {
		return a.endRename(r, "failed", "rename_changed", ""), true
	}
	a.renamed(cfg, moves)
	if moved {
		a.retitle(r)
	}
	r.Kept = kept
	switch {
	case both:
		return a.endRename(r, "failed", "rename_both", why(r.Old)), true
	case !moved && !beside[r.Old]:
		return a.endRename(r, "failed", "rename_gone", why(r.Old)), true
	case !moved:
		return a.endRename(r, "failed", "rename_failed", why(r.Old)), true
	case len(kept) > 0:
		return a.endRename(r, "partial", "", ""), true
	}
	return a.endRename(r, "done", "", ""), true
}

// retitle 把资料里的标题换成所有者写的：页面上的标题跟着变。来源和编号不动。
func (a *lb) retitle(r store.Rename) {
	if a.o.Infos == nil || r.Title == "" {
		return
	}
	if err := a.o.Infos.Retitle(r.Kind, r.Dir, r.New, r.Title, r.Year, r.Author); err != nil {
		log.Printf("改名以后换资料里的标题：%v", err)
	}
}

func (a *lb) endRename(r store.Rename, state, code, detail string) store.Rename {
	r.State, r.Error, r.Detail, r.Ended = state, code, detail, time.Now().Unix()
	if err := a.news.PutRename(r); err != nil {
		log.Printf("记下改名的结果：%v", err)
	}
	return r
}

// renameLoop 接着跟没做完的改名：Aleph 重启过，或者那时候 Lumibox 连不上。
func (a *lb) renameLoop(ctx context.Context) {
	if a.news == nil {
		return
	}
	for {
		for _, r := range a.news.Renames() {
			if r.Ended == 0 && a.jobs.claim(r.ID) {
				go func() {
					defer a.jobs.free(r.ID)
					a.watchRename(ctx, r)
				}()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(renameEvery):
		}
	}
}
