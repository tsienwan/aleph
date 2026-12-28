package server

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

// Agent 在回答里交给你的文件（图片、PDF、PPT、表格……）。
//
// 文件在 Hermes 那台机器上，回答里只有路径，它的接口服务又没有下载文件的接口。能带出内容的只有一处：
// 单独问一句时（hermes.Ask），最终回答里的 MEDIA:<图片路径> 会换成图片内容，每张不超过 5 MB。所以这样取：
//   - 图片：让它原样回一行 MEDIA:<路径>，不用工具；
//   - 别的文件、隐藏目录里的图片（Hermes 不直接交出那里的）和前一步没取到的图片：让它运行一条固定的命令，
//     把文件分段复制到它自己的临时目录、每段的名字以 .png 结尾，再把命令的输出原样回来。这里按段拼回原来的内容，核对大小，再按实际内容认类型。
//
// 取来的存成附件，以后看的都是 Aleph 这一份，Hermes 清掉临时文件也不影响。
//
// 能取的只有这个会话的回答里写过的路径（takeMade 找出来、记在消息的 Made 里）：带 MEDIA 记号的什么类型都行，
// 只写了路径的限 madeExt 这些给人看的类型；放密钥的地方和系统目录都不取（okPath）。
// 页面只能说“取这条回答里的这一个”，不能自己给路径。

const (
	maxMade     = 10      // 一条回答最多认几个文件
	maxGuess    = 4       // 回答里没有 MEDIA 标记、只写了路径时，不超过这么多个才自动取；再多的多半是在列目录
	madePart    = 5000000 // 每段多大：Hermes 只换 5 MB 以内的
	madeTimeout = 4 * time.Minute
)

// madeGuide 告诉 Hermes 怎么把文件交给你。它的接口服务默认会对模型说“只写路径就行”，这里要更明确的记号。
const madeGuide = "这个界面能直接显示文件。你做好了要交给用户看的文件（图片、PDF、PPT、Word、表格、网页、文本等），" +
	"就在回答最后给每个文件单独写一行 MEDIA:/绝对路径，不用再讲路径在哪。只是提到、不打算交给用户的文件不要这样写。" +
	"网页做成单个 .html 文件，样式、脚本和图片都写在里面，不引用别处的文件和网址。"

// showExt 是图片、文档、音频和视频，madeExt 再加上给人看的文本和压缩包。
const (
	showExt = `png|jpe?g|gif|webp|bmp|avif|svg|pdf|pptx?|docx?|xlsx?|epub|mp3|wav|m4a|ogg|opus|flac|aac|mp4|m4v|webm|mov|mkv`
	madeExt = `(?:` + showExt + `|csv|tsv|md|markdown|txt|html?|zip)`
)

var (
	// 记号后面的路径：引号里的整个算；认得的扩展名可以带空格；别的到空白或标点为止
	mediaRe = regexp.MustCompile("(?i)[`\"'*_]{0,3}MEDIA:[ \\t]*(?:\"([^\"\\n]+)\"|'([^'\\n]+)'|`([^`\\n]+)`|((?:~/|/)[^\\n`\"'<>|]*?\\." + madeExt + ")\\b|((?:~/|/)[^\\s`\"'<>|()（）\\[\\]【】，。；、*]+))[`\"'*_]{0,3}")
	firstRe = regexp.MustCompile(`^\S+\.[A-Za-z][A-Za-z0-9]{0,9}[ \t]`)
	mdRe    = regexp.MustCompile(`(?i)(!?)\[([^\]\n]*)\]\(<?(?:file://|sandbox:)?((?:~/|/)[^)\n<>]*?\.` + madeExt + `)>?\)`)
	tickRe  = regexp.MustCompile("(?i)`((?:~/|/)[^`\\n]*?\\." + madeExt + ")`")
	bareRe  = regexp.MustCompile("(?i)(?:^|file://|[\\s`\"'(（\\[【：:，,、。*])((?:~/|/[^/\\s`\"'<>()（）\\[\\]【】，。；、|:*])[^\\s`\"'<>()（）\\[\\]【】，。；、|*]*?\\." + madeExt + ")\\b")
	extRe   = regexp.MustCompile(`(?i)\.` + madeExt + `$`)
	showRe  = regexp.MustCompile(`(?i)\.(?:` + showExt + `)$`)
	fenceRe = regexp.MustCompile("(?ms)^[ \\t]*(```|~~~).*?(?:^[ \\t]*(?:```|~~~)[ \\t]*$|\\z)")
	blankRe = regexp.MustCompile(`\n{3,}`)
)

// 不取的地方：系统目录、家目录里专门放密钥和登录信息的目录，还有名字一看就是密钥、登录信息的文件。
var (
	madeDenied = []string{"/etc", "/proc", "/sys", "/dev", "/boot", "/run", "/var/log", "/var/lib", "/var/run"}
	madeSecret = []string{".ssh", ".gnupg", ".aws", ".azure", ".gcloud", ".kube", ".docker", ".claude", ".codex", ".password-store", ".mozilla"}
	secretRe   = regexp.MustCompile(`(?i)^(?:\..*|id_(?:rsa|dsa|ecdsa|ed25519).*|(?:.*[._-])?(?:auth|credentials?|secrets?|token|cookies?)(?:\.(?:json|ya?ml|toml|txt|ini))?|tokens\.json|client_secret.*|.*\.(?:pem|key|p12|pfx|ppk|jks|keystore|kdbx|env|db|sqlite3?))$`)
	agentRe    = regexp.MustCompile(`(?i)/(?:\.hermes|opt/data)(?:/profiles/[^/]+)?/config\.ya?ml$`) // Hermes 自己的设置，里面可能有密钥
)

// okPath 报告一个路径能不能取：是绝对路径（或 ~/ 开头）、没有 .. 和多余的斜杠、不在上面那些地方。
// marked 是带 MEDIA 记号的，类型不限；只写了路径的限给人看的类型。
// 隐藏目录里只取图片、文档、音频和视频（工具的截图常在那里），不取文本：设置和密钥都是文本。
func okPath(p string, marked bool) bool {
	if len(p) > 1024 || !utf8.ValidString(p) || strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return false
	}
	full := p
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		full = "/~/" + rest
	}
	if !strings.HasPrefix(full, "/") || path.Clean(full) != full || full == "/" || !marked && !extRe.MatchString(full) {
		return false
	}
	for _, d := range madeDenied {
		if strings.HasPrefix(full, d+"/") {
			return false
		}
	}
	if secretRe.MatchString(path.Base(full)) || agentRe.MatchString(full) {
		return false
	}
	for _, s := range strings.Split(path.Dir(full), "/") {
		if slices.Contains(madeSecret, s) || hiddenDir(s) && !showRe.MatchString(full) {
			return false
		}
	}
	return true
}

// hiddenDir 报告一个目录名是不是隐藏的。.hermes 不算：它是 Hermes 自己的数据目录，做好的文件就放在里面。
func hiddenDir(name string) bool { return strings.HasPrefix(name, ".") && name != ".hermes" }

// takeMade 从回答里找出交给你的文件。返回去掉记号以后的文字、文件，以及要马上去取的路径。
// 记号总会去掉；指到不能取的地方时，那个文件标成 denied，页面上写明原因。
// 有 MEDIA 记号时只自动取带记号的；没有记号、只写了路径时，这一轮用过工具（worked）而且文件不多才自动取。
// 代码块里的不算。
func takeMade(text string, worked bool) (string, []store.Made, []string) {
	masked := fenceRe.ReplaceAllStringFunc(text, func(s string) string { return strings.Repeat(" ", len(s)) })
	type edit struct {
		from, to int
		with     string
	}
	type hit struct {
		at    int
		path  string
		media bool
	}
	var edits []edit
	var hits []hit
	// alone 把“这一行只有这个记号”的整行都算进去，去掉以后不留空行
	alone := func(from, to int) (int, int, bool) {
		a := strings.LastIndexByte(masked[:from], '\n') + 1
		b := len(masked)
		if i := strings.IndexByte(masked[to:], '\n'); i >= 0 {
			b = to + i + 1
		}
		return a, b, strings.Trim(masked[a:from], " \t-*•>") == "" && strings.TrimSpace(masked[to:b]) == ""
	}
	drop := func(from, to int, with string) {
		if a, b, ok := alone(from, to); ok && with == "" {
			from, to = a, b
		}
		edits = append(edits, edit{from, to, with})
	}
	for _, m := range mediaRe.FindAllStringSubmatchIndex(masked, -1) {
		for g := 2; g <= 10; g += 2 {
			if m[g] < 0 {
				continue
			}
			p, end := masked[m[g]:m[g+1]], m[1]
			if first := firstRe.FindString(p); g == 8 && first != "" { // “MEDIA:/a.json 和 /b.pdf”：第一个就是完整的
				p, end = first[:len(first)-1], m[g]+len(first)-1
			} else if g == 10 { // 句末的标点不是路径
				if q := strings.TrimRight(p, ".,:;!?_"); q != p {
					p, end = q, m[g]+len(q)
				}
			}
			p = strings.TrimSpace(p)
			_, _, own := alone(m[0], end)
			if g == 10 && !own && path.Ext(p) == "" || !strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "~/") {
				break // 在讲这个写法，不是真的交文件
			}
			hits = append(hits, hit{m[0], p, true})
			with := ""
			if !own {
				with = path.Base(p)
			}
			drop(m[0], end, with)
		}
	}
	for _, m := range mdRe.FindAllStringSubmatchIndex(masked, -1) {
		p := masked[m[6]:m[7]]
		if !okPath(p, false) {
			continue
		}
		hits = append(hits, hit{m[0], p, false})
		if masked[m[2]:m[3]] == "!" {
			drop(m[0], m[1], "")
		} else {
			drop(m[0], m[1], masked[m[4]:m[5]])
		}
	}
	for _, re := range []*regexp.Regexp{tickRe, bareRe} {
		for from := 0; from < len(masked); {
			m := re.FindStringSubmatchIndex(masked[from:])
			if m == nil {
				break
			}
			a, b := from+m[2], from+m[3]
			from = b
			// report.pdf.bak、a.txt-old 这种不是 a.txt
			if rest := masked[b:]; len(rest) > 1 && strings.ContainsRune(".-/", rune(rest[0])) && (rest[1] >= '0' && rest[1] <= '9' || rest[1]|0x20 >= 'a' && rest[1]|0x20 <= 'z') {
				continue
			}
			if p := masked[a:b]; okPath(p, false) {
				hits = append(hits, hit{a, p, false})
			}
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return a.at - b.at })
	var made []store.Made
	var marked, plain []string
	for _, h := range hits {
		if slices.ContainsFunc(made, func(x store.Made) bool { return x.Path == h.path }) {
			if h.media && okPath(h.path, true) && !slices.Contains(marked, h.path) {
				marked = append(marked, h.path)
			}
			continue
		}
		if len(made) == maxMade {
			continue
		}
		made = append(made, store.Made{Path: h.path, Name: path.Base(h.path)})
		if !okPath(h.path, h.media) {
			made[len(made)-1].State = "denied"
		} else if h.media {
			marked = append(marked, h.path)
		} else {
			plain = append(plain, h.path)
		}
	}
	auto := marked
	if len(marked) == 0 && worked && len(plain) <= maxGuess {
		auto = plain
	}
	slices.SortStableFunc(edits, func(a, b edit) int { return a.from - b.from })
	var out strings.Builder
	last := 0
	for _, e := range edits {
		if e.from < last {
			continue
		}
		out.WriteString(text[last:e.from])
		out.WriteString(e.with)
		last = e.to
	}
	if last == 0 {
		return text, made, auto
	}
	out.WriteString(text[last:])
	return strings.TrimSpace(blankRe.ReplaceAllString(out.String(), "\n\n")), made, auto
}

// madeKey 指一条回答里的一个文件。
type madeKey struct {
	chat string
	at   int64
	path string
}

// collect 在一轮结束时找出它交给你的文件，记进 v；返回的函数在回答记进聊天记录以后调用，去取该自动取的。
// 先占上“正在取”再存回答，页面读到这条回答时就知道要等。
func (c *chat) collect(v *RunView, at int64) func() {
	none := func() {}
	if ch, ok := c.o.Chats.Get(v.Chat); !ok || ch.Agent != "hermes" {
		return none
	}
	var auto []string
	v.Text, v.made, auto = takeMade(v.Text, len(v.Tools) > 0)
	if v.State != "completed" || len(auto) == 0 {
		return none
	}
	id := v.Chat
	auto = c.claim(id, at, auto)
	return func() { go c.fetchMade(id, at, auto, false) }
}

// claim 占上要取的几个文件，返回真的占到的（别处正在取的不重复取）。
func (c *chat) claim(id string, at int64, paths []string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, p := range paths {
		if k := (madeKey{id, at, p}); !c.fetching[k] {
			c.fetching[k] = true
			out = append(out, p)
		}
	}
	return out
}

// dress 补上存盘时没有的状态：正在取的标成 loading；取来过、但内容已经不在了的（比如从备份恢复的），当作还没取。
func (c *chat) dress(ch *store.Chat) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dressUp(ch)
}

// dressUp 就是 dress，调用方拿着 c.mu。
func (c *chat) dressUp(ch *store.Chat) {
	for i := range ch.Messages {
		for j := range ch.Messages[i].Made {
			m := &ch.Messages[i].Made[j]
			if m.File != nil {
				if _, ok := c.att.meta(m.File.ID); !ok {
					m.File = nil
				}
			}
			if c.fetching[madeKey{ch.ID, ch.Messages[i].At, m.Path}] {
				m.State = "loading"
			}
		}
	}
}

// madeList 返回一个会话里所有回答交出来的文件，页面等文件时用它看取来了没有。
func (c *chat) madeList(w http.ResponseWriter, r *http.Request) {
	ch, ok := c.o.Chats.Get(r.URL.Query().Get("chat"))
	if !ok {
		writeErr(w, http.StatusNotFound, "chat_not_found", "没有这个会话。")
		return
	}
	c.dress(&ch)
	type item struct {
		At   int64        `json:"at"`
		Made []store.Made `json:"made"`
	}
	out := []item{}
	for _, m := range ch.Messages {
		if len(m.Made) > 0 {
			out = append(out, item{m.At, m.Made})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": out})
}

const maxLibrary = 300 // 资料库最多列多少个文件

// library 是一个 Agent 的资料库：它在各个会话里交出来的文件，新的在前，同一个文件只列最近那次。
// agent 是哪一种，bot 是 Hermes 里智能体的编号，空的是 Hermes 自己。
func (c *chat) library(w http.ResponseWriter, r *http.Request) {
	type item struct {
		Chat  string     `json:"chat"`
		Title string     `json:"title"`
		At    int64      `json:"at"`
		Made  store.Made `json:"made"`
	}
	q := r.URL.Query()
	out := []item{}
	for _, x := range c.o.Chats.List() {
		if x.Agent != q.Get("agent") || x.Bot.ID() != q.Get("bot") {
			continue
		}
		ch, ok := c.o.Chats.Get(x.ID)
		if !ok {
			continue
		}
		c.dress(&ch)
		for i := len(ch.Messages) - 1; i >= 0; i-- {
			m := ch.Messages[i]
			for _, f := range m.Made {
				if f.State != "denied" {
					out = append(out, item{ch.ID, ch.Title, m.At, f})
				}
			}
		}
	}
	// 先按交出来的时间排好再去重：会话是按最近说话的时间列的，旧会话后来又说过话也不能让它的旧文件盖掉新的。
	slices.SortStableFunc(out, func(a, b item) int { return cmp.Compare(b.At, a.At) })
	seen := map[string]bool{}
	out = slices.DeleteFunc(out, func(x item) bool {
		old := seen[x.Made.Path]
		seen[x.Made.Path] = true
		return old
	})
	writeJSON(w, http.StatusOK, map[string]any{"files": out[:min(len(out), maxLibrary)]})
}

// madeFetch 去取一个文件。只认这个会话的回答里写过的，立即返回，取的结果从 madeList 看。
func (c *chat) madeFetch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Chat string `json:"chat"`
		At   int64  `json:"at"`
		Path string `json:"path"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ch, ok := c.o.Chats.Get(in.Chat)
	if !ok {
		writeErr(w, http.StatusNotFound, "chat_not_found", "没有这个会话。")
		return
	}
	known := slices.ContainsFunc(ch.Messages, func(m store.Message) bool {
		return m.Role == "assistant" && m.At == in.At && slices.ContainsFunc(m.Made, func(x store.Made) bool { return x.Path == in.Path && x.State != "denied" })
	})
	if !known {
		writeErr(w, http.StatusNotFound, "made_not_found", "这个会话的回答里没有这个文件。")
		return
	}
	if _, ok := c.client(); !ok {
		writeErr(w, http.StatusConflict, "hermes_not_connected", "还没有连接 Hermes。")
		return
	}
	if got := c.claim(in.Chat, in.At, []string{in.Path}); len(got) > 0 {
		go c.fetchMade(in.Chat, in.At, got, true)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

// fetchMade 把几个文件取来、存好、记进那条回答。full 为真是你点了“再取一次”，图片也直接用命令取。
func (c *chat) fetchMade(id string, at int64, paths []string, full bool) {
	c.grab.Lock()
	defer c.grab.Unlock()
	defer func() {
		c.mu.Lock()
		for _, p := range paths {
			delete(c.fetching, madeKey{id, at, p})
		}
		c.mu.Unlock()
	}()
	ch, ok := c.o.Chats.Get(id)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), madeTimeout)
	defer cancel()
	got, err := c.askFiles(ctx, ch, paths, full)
	if err != nil {
		log.Printf("取会话 %s 的文件：%v", id, err) // 只写会话编号，不写路径
	}
	list := make([]store.Made, len(paths))
	for i, p := range paths {
		m := store.Made{Path: p, Name: path.Base(p), State: got[i].state}
		if m.State == "" && len(got[i].data) > 0 {
			f, err := c.att.save(m.Name, fileType(m.Name, got[i].data), got[i].data)
			if err != nil {
				log.Printf("存会话 %s 的文件：%v", id, err)
				m.State = "failed"
			} else {
				m.File = &f
			}
		}
		list[i] = m
	}
	if err := c.o.Chats.SetMade(id, at, list); err != nil {
		for _, m := range list { // 会话在取的时候删掉了
			if m.File != nil {
				c.att.remove(m.File.ID)
			}
		}
	}
}

// got 是取一个文件的结果：state 为空而且有 data 就是取到了；两样都空是这一次没轮到（几个加起来太大）。
type got struct {
	state string
	data  []byte
}

// askFiles 让 Hermes 把几个文件的内容带出来，返回的和 paths 一一对应，没取到的是 failed。
// 图片先直接要，没要到的接着用命令再取一次；full 为真时一开始就用命令。
func (c *chat) askFiles(ctx context.Context, ch store.Chat, paths []string, full bool) ([]got, error) {
	list := slices.Repeat([]got{{state: "failed"}}, len(paths))
	pick := ch.Model
	cl, ok := c.topicClient(ctx, ch.Bot, ch.ProductionTarget)
	if !ok {
		return list, errors.New("还没有连接 Hermes")
	}
	ask := func(text string, n int) ([]got, error) {
		out, err := cl.Ask(ctx, hermes.Turn{Text: text, Session: "aleph-files-" + randomID("a_"), Provider: pick.Provider, Model: pick.Model, Effort: "none"}, "Aleph 取文件")
		if err != nil {
			return nil, err
		}
		return parseFiles(out, n), nil
	}
	if text := imagePrompt(paths); text != "" && !full {
		l, err := ask(text, len(paths))
		if err != nil {
			return list, err
		}
		list = l
	}
	var at []int
	var again []string
	for i, g := range list {
		if g.state == "failed" {
			at, again = append(at, i), append(again, paths[i])
		}
	}
	if len(again) == 0 {
		return list, nil
	}
	l, err := ask(copyPrompt(again), len(again))
	if err != nil {
		return list, err
	}
	for i, g := range l {
		list[at[i]] = g
	}
	return list, nil
}

var imageExtRe = regexp.MustCompile(`(?i)\.(?:png|jpe?g|gif|webp|bmp)$`)

// imagePrompt 是直接要图片的话。有一个不是图片、放在隐藏目录里、或者路径里有引号时返回空，改用 copyPrompt。
func imagePrompt(paths []string) string {
	var b strings.Builder
	b.WriteString("把图片交给显示它们的界面。不要调用任何工具，只回复下面几行，一个字都不要改，不要放进代码块，也不要加别的话：\n")
	for i, p := range paths {
		if !imageExtRe.MatchString(p) || strings.ContainsAny(p, "\"'`") || slices.ContainsFunc(strings.Split(p, "/"), hiddenDir) {
			return ""
		}
		fmt.Fprintf(&b, "\nFILE %d MEDIA:\"%s\"", i+1, p)
	}
	return b.String()
}

// copyPrompt 是让 Hermes 运行一条固定命令的话。命令只读原来的文件，分段复制到它自己的临时目录（Hermes 会定期清理那里）。
// 几个加起来最多取 maxAttachSize，轮不到的等你点了再取。
func copyPrompt(paths []string) string {
	var b strings.Builder
	b.WriteString("把文件交给显示它们的界面。只做这一件事：用终端工具原样运行下面这条命令（它只读这些文件，分段复制到临时目录），" +
		"然后把命令的输出原样作为回答，一个字都不要改，不要放进代码块，也不要加别的话。\n\n")
	fmt.Fprintf(&b, `d=$(mktemp -d "${TMPDIR:-/tmp}/aleph-XXXXXX"); n=0; t=0
give() {
  n=$((n+1))
  if [ ! -f "$1" ]; then echo "FILE $n gone"; return; fi
  s=$(($(wc -c <"$1")))
  if [ "$s" -gt %[1]d ]; then echo "FILE $n big"; return; fi
  if [ $((t+s)) -gt %[1]d ]; then echo "FILE $n later"; return; fi
  t=$((t+s)); echo "FILE $n $s"
  split -b %[2]d "$1" "$d/$n-"
  for p in "$d/$n-"*; do mv "$p" "$p.png"; echo "PART MEDIA:$p.png"; done
}
`, maxAttachSize, madePart)
	for _, p := range paths {
		fmt.Fprintf(&b, "give %s\n", shellPath(p))
	}
	return strings.TrimRight(b.String(), "\n")
}

// shellPath 把路径写成命令里的一个参数：单引号括起来，里面的什么都不会被展开；开头的 ~/ 换成家目录。
func shellPath(p string) string {
	home := ""
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		home, p = `"$HOME"/`, rest
	}
	return home + "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

// parseFiles 从 Hermes 的回答里拼出 n 个文件。每个文件以一行 FILE <序号> 开头，后面是大小或者没给的原因；
// 内容在同一行或后面几行的 data: 地址里。报了大小的要对得上，对不上（少了一段、被改过）就算没取成。
func parseFiles(out string, n int) []got {
	list := slices.Repeat([]got{{state: "failed"}}, n) // 没提到的就是没取成
	want := slices.Repeat([]int{-1}, n)                // 报的大小；-1 是没报
	later := make([]bool, n)
	cur := -1
	for line := range strings.Lines(out) {
		head := line
		if len(head) > 80 {
			head = head[:80]
		}
		head = strings.TrimLeft(head, " \t`*->")
		if rest, ok := strings.CutPrefix(head, "FILE "); ok {
			f := strings.Fields(rest)
			cur = -1
			if len(f) > 0 {
				if i, err := strconv.Atoi(f[0]); err == nil && i >= 1 && i <= n {
					cur = i - 1
				}
			}
			if cur < 0 {
				continue
			}
			list[cur], want[cur], later[cur] = got{}, -1, false
			if len(f) > 1 {
				switch size, err := strconv.Atoi(f[1]); {
				case err == nil:
					want[cur] = size
				case f[1] == "gone" || f[1] == "big":
					list[cur].state = f[1]
				case f[1] == "later":
					later[cur] = true
				}
			}
		}
		if cur < 0 || list[cur].state != "" {
			continue
		}
		_, enc, ok := strings.Cut(line, ";base64,")
		if !ok {
			continue
		}
		if i := strings.IndexByte(enc, ')'); i >= 0 {
			enc = enc[:i]
		}
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(enc))
		if err != nil || len(list[cur].data)+len(data) > maxAttachSize {
			list[cur] = got{state: "failed"}
			continue
		}
		list[cur].data = append(list[cur].data, data...)
	}
	for i := range list {
		if g := &list[i]; g.state == "" && !later[i] && (len(g.data) == 0 || want[i] >= 0 && want[i] != len(g.data)) {
			*g = got{state: "failed"}
		}
	}
	return list
}

// Office 文档和电子书都是压缩包，按里面有没有这个文件认是哪一种。
var zipParts = map[string]string{
	"word/document.xml":      "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"ppt/presentation.xml":   "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	"xl/workbook.xml":        "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"META-INF/container.xml": "application/epub+zip",
}

var textTypes = map[string]string{
	".md": "text/markdown", ".markdown": "text/markdown", ".csv": "text/csv", ".tsv": "text/tab-separated-values", ".svg": "image/svg+xml",
	".html": "text/html", ".htm": "text/html",
}

// fileType 按实际内容认类型，不信扩展名：扩展名只用来区分几种文本。认不出的当二进制，页面上只给下载。
// 类型只决定页面用哪种办法画，浏览器收到的响应头另由 serveAttachment 定，网页和 SVG 不会被当网页打开。
func fileType(name string, data []byte) string {
	t := strings.SplitN(http.DetectContentType(data), ";", 2)[0]
	ext := strings.ToLower(path.Ext(name))
	switch {
	case inlineImages[t] || inlineMedia[t] || t == "image/bmp" || t == "image/x-icon" || t == "application/pdf":
		if t == "video/mp4" && ext == ".m4a" {
			return "audio/mp4"
		}
		return t
	case t == "application/ogg":
		return "audio/ogg"
	case bytes.HasPrefix(data, []byte("fLaC")):
		return "audio/flac"
	case len(data) > 12 && string(data[4:8]) == "ftyp":
		switch brand := string(data[8:12]); {
		case brand == "avif" || brand == "avis":
			return "image/avif"
		case strings.HasPrefix(brand, "M4A") || strings.HasPrefix(brand, "M4B") || ext == ".m4a":
			return "audio/mp4"
		case strings.HasPrefix(brand, "hei") || strings.HasPrefix(brand, "mif"):
			return "application/octet-stream" // 手机的 HEIC 照片，浏览器画不了
		}
		return "video/mp4" // mov 也是同一种装法
	case len(data) > 2 && data[0] == 0xff && data[1]&0xe0 == 0xe0 && (ext == ".mp3" || ext == ".aac"): // 没有 ID3 头的 MP3、AAC
		return map[string]string{".mp3": "audio/mpeg", ".aac": "audio/aac"}[ext]
	case t == "application/zip":
		if z, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
			for _, f := range z.File {
				if typ := zipParts[f.Name]; typ != "" {
					return typ
				}
			}
		}
		return t
	}
	head := data[:min(len(data), 64<<10)]
	if strings.HasPrefix(t, "text/") && !bytes.Contains(head, []byte{0}) {
		if typ := textTypes[ext]; typ != "" {
			return typ
		}
		return "text/plain"
	}
	return "application/octet-stream"
}
