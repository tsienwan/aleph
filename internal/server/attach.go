package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 聊天里的图片和文件。
//
// Hermes 的接口服务不收文件，所以 Aleph 自己存下附件，在发给 Hermes 的消息里附上下载链接，
// Hermes 用自己的工具去下载或看图。这个链接不用登录，靠签名和过期时间保护：
// 编号是随机的，签名用的密钥只在这次运行的内存里，链接 24 小时后失效，Aleph 重启后也失效。
// 只有用户自己随消息发出去的附件才会有这种链接。

const (
	maxAttachSize  = 20 << 20 // 一个附件最大 20 MB
	maxAttachments = 10       // 一条消息最多带几个
	attachLinkTTL  = 24 * time.Hour
	orphanTTL      = 24 * time.Hour // 传了但一直没发出去的附件留多久
)

var attachIDRe = regexp.MustCompile(`^f_[0-9a-f]{24}$`)
var mimeRe = regexp.MustCompile(`^[\w.+-]+/[\w.+-]+$`)

// 浏览器可以直接显示的图片类型；别的一律按下载处理。
var inlineImages = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// 页面上可以直接播放的音频和视频。
var inlineMedia = map[string]bool{"video/mp4": true, "video/webm": true, "audio/mpeg": true, "audio/wave": true, "audio/ogg": true, "audio/flac": true, "audio/mp4": true, "audio/aac": true}

type attachments struct {
	dir string
	key []byte
	mu  sync.Mutex
}

func newAttachments(dataDir string) *attachments {
	key := make([]byte, 32)
	rand.Read(key)
	return &attachments{dir: filepath.Join(dataDir, "attachments"), key: key}
}

func (a *attachments) path(id string) string { return filepath.Join(a.dir, id) }

// meta 读一个附件的说明。编号不对或不存在时返回 false。
func (a *attachments) meta(id string) (store.Attachment, bool) {
	if !attachIDRe.MatchString(id) {
		return store.Attachment{}, false
	}
	b, err := os.ReadFile(a.path(id) + ".json")
	if err != nil {
		return store.Attachment{}, false
	}
	var m store.Attachment
	if json.Unmarshal(b, &m) != nil || m.ID != id {
		return store.Attachment{}, false
	}
	return m, true
}

func (a *attachments) remove(id string) {
	if attachIDRe.MatchString(id) {
		os.Remove(a.path(id))
		os.Remove(a.path(id) + ".json")
	}
}

// sweep 删掉传了但一天都没发出去的附件。used 是还在聊天记录里的附件编号。
func (a *attachments) sweep(used map[string]bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	entries, err := os.ReadDir(a.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || used[id] {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > orphanTTL {
			a.remove(id)
		}
	}
}

// sign 给附件生成不用登录的下载链接的签名。
func (a *attachments) sign(id string, exp int64) string {
	m := hmac.New(sha256.New, a.key)
	fmt.Fprintf(m, "%s|%d", id, exp)
	return hex.EncodeToString(m.Sum(nil))
}

// link 返回给 Agent 用的下载链接。base 是外面访问 Aleph 的地址。
func (a *attachments) link(base string, m store.Attachment) string {
	exp := time.Now().Add(attachLinkTTL).Unix()
	return fmt.Sprintf("%s/agent-files/%s/%s?exp=%d&sig=%s", strings.TrimRight(base, "/"), m.ID, url.PathEscape(m.Name), exp, a.sign(m.ID, exp))
}

// cleanType 定附件的类型：图片按内容认，别的用浏览器给的类型（格式不对就当二进制）。
func cleanType(head []byte, claimed string) string {
	if t := http.DetectContentType(head); inlineImages[t] {
		return t
	}
	claimed = strings.ToLower(strings.TrimSpace(strings.SplitN(claimed, ";", 2)[0]))
	if mimeRe.MatchString(claimed) && len(claimed) <= 100 && !inlineImages[claimed] {
		return claimed
	}
	return "application/octet-stream"
}

// upload 收一个附件：请求体就是文件内容，文件名在查询参数里。
func (c *chat) upload(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if !validName(name) || len(name) > 255 {
		writeErr(w, http.StatusBadRequest, "bad_name", "文件名不对：不能为空，不能带 / 或 \\。")
		return
	}
	if r.ContentLength < 0 {
		writeErr(w, http.StatusLengthRequired, "length_required", "上传要带上文件的大小。")
		return
	}
	if r.ContentLength > maxAttachSize {
		writeErr(w, http.StatusRequestEntityTooLarge, "file_too_large", "一个文件最大 20 MB。")
		return
	}
	at := c.att
	if err := os.MkdirAll(at.dir, 0o700); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	id := randomID("f_")
	tmp, err := os.CreateTemp(at.dir, ".up-*")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	defer os.Remove(tmp.Name())
	n, err := io.Copy(tmp, io.LimitReader(r.Body, maxAttachSize+1))
	if err == nil && n > maxAttachSize {
		err = errors.New("太大")
	}
	head := make([]byte, 512)
	if err == nil {
		k, _ := tmp.ReadAt(head, 0)
		head = head[:k]
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil || n == 0 {
		writeErr(w, http.StatusBadRequest, "upload_failed", "上传没有完成，或者文件是空的。")
		return
	}
	m := store.Attachment{ID: id, Name: name, Type: cleanType(head, r.Header.Get("Content-Type")), Size: n}
	b, _ := json.Marshal(m)
	if err := os.WriteFile(at.path(id)+".json", b, 0o600); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	if err := os.Rename(tmp.Name(), at.path(id)); err != nil {
		at.remove(id)
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"file": m})
}

// save 把已经在内存里的内容存成一个附件。
func (a *attachments) save(name, typ string, data []byte) (store.Attachment, error) {
	m := store.Attachment{ID: randomID("f_"), Name: name, Type: typ, Size: int64(len(data))}
	b, _ := json.Marshal(m)
	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		return m, err
	}
	err := os.WriteFile(a.path(m.ID), data, 0o600)
	if err == nil {
		err = os.WriteFile(a.path(m.ID)+".json", b, 0o600)
	}
	if err != nil {
		a.remove(m.ID)
	}
	return m, err
}

// serveAttachment 发出附件内容，响应头见 fileHeaders。
func serveAttachment(w http.ResponseWriter, r *http.Request, at *attachments, m store.Attachment) {
	f, err := os.Open(at.path(m.ID))
	if err != nil {
		writeErr(w, http.StatusNotFound, "file_not_found", "这个附件已经不在了。")
		return
	}
	defer f.Close()
	fileHeaders(w.Header(), m.Name, m.Type)
	http.ServeContent(w, r, "", time.Time{}, f)
}

// fileHeaders 设好发出一个文件的响应头：能显示的图片、能播放的音频和视频直接给，别的一律下载，并且不让浏览器把它当网页执行。
func fileHeaders(h http.Header, name, typ string) {
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cache-Control", "private, max-age=3600")
	disp := "attachment"
	if inlineImages[typ] || inlineMedia[typ] {
		h.Set("Content-Type", typ)
		disp = "inline"
	} else {
		h.Set("Content-Type", "application/octet-stream")
	}
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": name}))
}

// file 给 Aleph 自己的页面看附件（要登录）。
func (c *chat) file(w http.ResponseWriter, r *http.Request) {
	m, ok := c.att.meta(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "file_not_found", "这个附件已经不在了。")
		return
	}
	if m.Type == "text/html" && r.URL.Query().Has("page") {
		if data, err := os.ReadFile(c.att.path(m.ID)); err == nil {
			servePage(w, r, m.Name, data)
			return
		}
	}
	serveAttachment(w, r, c.att, m)
}

// agentFile 是给 Agent 的下载链接：不用登录，但要签名对、没过期。
func (c *chat) agentFile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q := r.URL.Query()
	exp, err := strconv.ParseInt(q.Get("exp"), 10, 64)
	sig, _ := hex.DecodeString(q.Get("sig"))
	want, _ := hex.DecodeString(c.att.sign(id, exp))
	if err != nil || time.Now().Unix() > exp || !hmac.Equal(sig, want) {
		http.Error(w, "链接无效或已经过期", http.StatusForbidden)
		return
	}
	m, ok := c.att.meta(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	serveAttachment(w, r, c.att, m)
}

// attachText 是发给 Agent 的消息末尾那段附件说明。
func attachText(base string, at *attachments, files []store.Attachment) string {
	if len(files) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n\n[附件] 用户随这条消息发了 %d 个文件。下面是只读的下载链接，24 小时内有效；图片可以直接用看图的工具打开链接：", len(files))
	for _, f := range files {
		fmt.Fprintf(&b, "\n- %s（%s，%s）：%s", f.Name, f.Type, humanSize(f.Size), at.link(base, f))
	}
	return b.String()
}
