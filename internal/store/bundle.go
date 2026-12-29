package store

import (
	"archive/zip"
	"bytes"
	"cmp"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// 备份：把设置、进度、收藏、书签、聊天、草稿、足迹、小葵的记忆和联网查来的资料打成一个包，整个加密。
//   - 带走的备份用你设的口令加密，换一台服务器也能恢复；
//   - 本机快照用这台机器的加密口令（ALEPH_KEY 或 key 文件）加密，每天一份，手滑删错、升级出问题时用。
//
// 里面没有：转换好的视频、封面缓存（都能重新生成）、聊天附件（可能很大）。
// 登录用的密码、动态码、Passkey 和会话不在恢复的范围里：恢复之后还是用现在的方式登录，免得把自己锁在外面。
// 收通知的设备跟着登录走，也不在里面。

const (
	bundleMagic  = "ALEPH-BACKUP-1\n"
	bundleIters  = 600_000
	bundleFormat = 1
	// bundleImages 是备份里图片一共最多多大。只放取不回来的（以前存的，没记网址）和封面；别的照片恢复以后看到哪张取哪张。
	bundleImages = 64 << 20
	// MaxBundle 是恢复时最多接受多大的文件，解开以后也不超过它的两倍。
	MaxBundle = 128 << 20
)

// ErrPassword 表示口令不对，或者文件坏了（加密之后这两种分不出来）。
var ErrPassword = errors.New("口令不对，或者这个文件坏了")

// ErrNotBackup 表示这不是 Aleph 的备份。
var ErrNotBackup = errors.New("这不是 Aleph 的备份文件")

// Data 是备份涉及的各份数据。Memory 为空时不备份小葵的记忆。
type Data struct {
	Store   *Store
	Chats   *Chats
	Drafts  *Drafts
	News    *News
	Infos   *Infos
	History *History
	// CheckMemory 看看备份里小葵的记忆读不读得懂，SetMemory 换成它。都是空的时候不管记忆。
	CheckMemory func([]byte) error
	SetMemory   func([]byte) error
}

type manifest struct {
	Format int    `json:"format"`
	App    string `json:"app"`
	At     int64  `json:"at"`
}

// Contents 是一份备份里有什么，恢复之前给你看一眼。
type Contents struct {
	At        int64  `json:"at"`
	App       string `json:"app"`
	Chats     int    `json:"chats"`
	Drafts    int    `json:"drafts"`
	Progress  int    `json:"progress"`
	Favorites int    `json:"favorites"`
	Bookmarks int    `json:"bookmarks"`
	Works     int    `json:"works"`
	Memories  bool   `json:"memories"`
	Services  int    `json:"services"`
}

// Packed 是解开并且全部读懂了的一份备份。
type Packed struct {
	Contents
	config  State
	chats   chatFile
	drafts  draftFile
	news    *newsState
	history *historyState
	memory  []byte
	infos   map[string]Info
	people  map[string]Person
	images  map[string][]byte
}

// Pack 把现在的数据打成一个（还没加密的）包。
func (d Data) Pack(app string, images bool, now time.Time) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	var err error
	put := func(name string, b []byte, e error) {
		if err == nil {
			err = e
		}
		if err != nil {
			return
		}
		var w io.Writer
		if w, err = z.Create(name); err == nil {
			_, err = w.Write(b)
		}
	}
	js := func(name string, v any) {
		b, e := json.Marshal(v)
		put(name, b, e)
	}
	js("manifest.json", manifest{Format: bundleFormat, App: app, At: now.Unix()})
	st := d.Store.Get()
	st.CreatorAccounts = nil // 发布账号与本机专用浏览器目录绑定。
	// 登录用的东西、推送的私钥和收通知的设备不进备份：恢复时用不上，留着只多一处可能泄露的地方
	st.Auth, st.Recall, st.AgentRes = Auth{}, Recall{}, AgentRes{}
	st.BookSources, st.BookEpoch, st.BookImports = nil, "", BookImports{}
	st.CustomSkills, st.CustomCredentials = "", ""
	st.ChatFollowPermits = nil
	st.ResourceFollows, st.ResourceEpoch = nil, ""
	st.ResourceLinks, st.LinkPending = nil, nil
	st.Proactive = nil
	if st.HermesBinding.ID != "" {
		st.Hermes, st.HermesBinding, st.Providers = Hermes{}, HermesBinding{}, nil
	}
	st.Push = Push{Events: st.Push.Events}
	st.Backup = CloudBackup{Dir: st.Backup.Dir, Password: st.Backup.Password}
	js("config.json", st)
	d.Chats.mu.Lock()
	chats := d.Chats.f
	chats.Chats = slices.Clone(chats.Chats)
	for i := range chats.Chats {
		chats.Chats[i].forgetProduction()
		if !slices.ContainsFunc(chats.Chats[i].Messages, func(m Message) bool { return m.ContactRef != "" }) {
			continue
		}
		chats.Chats[i].Messages = slices.Clone(chats.Chats[i].Messages)
		chats.Chats[i].ClearContactRefs()
	}
	js("chats.json", chats)
	d.Chats.mu.Unlock()
	d.Drafts.mu.Lock()
	js("drafts.json", d.Drafts.f)
	d.Drafts.mu.Unlock()
	if d.News != nil {
		d.News.mu.Lock()
		news := d.News.s
		news.Charges = nil
		news.Deliveries = nil // 本机投递凭据不随备份迁移
		js("news.json", news)
		d.News.mu.Unlock()
	}
	if d.History != nil {
		d.History.mu.Lock()
		js("history.json", d.History.s)
		d.History.mu.Unlock()
	}
	if mem, e := d.Store.ReadMemory(); e == nil && len(mem) > 0 {
		put("memory.json", mem, nil)
	}
	if d.Infos != nil {
		d.Infos.mu.RLock()
		js("meta/people.json", filePeople(d.Infos.people))
		js("meta/index.json", d.Infos.file(d.Infos.m))
		if images {
			err = d.Infos.eachImage(bundleImages, func(name string, b []byte) error {
				put("meta/"+name, b, nil)
				return err
			})
		}
		d.Infos.mu.RUnlock()
	}
	if err == nil {
		err = z.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("打包备份：%w", err)
	}
	return buf.Bytes(), nil
}

// eachImage 依次给出要备份的图片，一共不超过 limit：没有网址、取不回来的在前（先封面，再照片），然后是别的封面。
func (s *Infos) eachImage(limit int64, fn func(name string, b []byte) error) error {
	rank := func(im Image) int {
		switch {
		case im.URL == "" && im.Cover:
			return 0
		case im.URL == "":
			return 1
		}
		return 2
	}
	names := []string{}
	for name, im := range s.used {
		if im.URL == "" || im.Cover {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(rank(s.used[a]), rank(s.used[b])), cmp.Compare(a, b))
	})
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil {
			continue // 还没取到的
		}
		if limit -= int64(len(b)); limit < 0 {
			return nil
		}
		if err := fn(name, b); err != nil {
			return err
		}
	}
	return nil
}

// Unpack 解开一个包，每一份都按现在的格式读一遍；有一份读不懂就整个不认，不会恢复到一半才发现。
func Unpack(b []byte) (*Packed, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, ErrNotBackup
	}
	files := map[string][]byte{}
	left := int64(2 * MaxBundle)
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			return nil, ErrNotBackup
		}
		c, err := io.ReadAll(io.LimitReader(r, left+1))
		r.Close()
		if left -= int64(len(c)); err != nil || left < 0 {
			return nil, ErrNotBackup
		}
		files[f.Name] = c
	}
	var m manifest
	if json.Unmarshal(files["manifest.json"], &m) != nil || m.Format < 1 {
		return nil, ErrNotBackup
	}
	if m.Format > bundleFormat {
		return nil, errors.New("这份备份是更新的版本做的，先把 Aleph 升级再恢复")
	}
	p := &Packed{Contents: Contents{At: m.At, App: m.App}, images: map[string][]byte{}}
	if _, err := upgrade(files["config.json"], "备份里的设置", migrations, &p.config); err != nil {
		return nil, err
	}
	if _, err := upgrade(files["chats.json"], "备份里的聊天记录", chatMigrations, &p.chats); err != nil {
		return nil, err
	}
	for i := range p.chats.Chats {
		p.chats.Chats[i].forgetProduction()
		p.chats.Chats[i].ClearContactRefs()
	}
	if _, err := upgrade(files["drafts.json"], "备份里的草稿", draftMigrations, &p.drafts); err != nil {
		return nil, err
	}
	if c := files["news.json"]; c != nil {
		p.news = &newsState{}
		if _, err := upgrade(c, "备份里的更新记录", newsMigrations, p.news); err != nil {
			return nil, err
		}
		p.news.fill()
	}
	if c := files["history.json"]; c != nil {
		p.history = &historyState{}
		if _, err := upgrade(c, "备份里的足迹", historyMigrations, p.history); err != nil {
			return nil, err
		}
		p.history.fill()
		p.Works = len(p.history.Works)
	}
	if c := files["meta/index.json"]; c != nil {
		if p.infos, _, err = parseInfos(c, "备份里的资料"); err != nil {
			return nil, err
		}
	}
	if c := files["meta/people.json"]; c != nil {
		if p.people, err = parsePeople(c, "备份里的人物库"); err != nil {
			return nil, err
		}
	}
	for name, c := range files {
		if img, ok := strings.CutPrefix(name, "meta/"); ok && ImageName.MatchString(img) {
			p.images[img] = c
		}
	}
	p.memory = files["memory.json"]
	p.Memories = len(p.memory) > 0
	p.Chats, p.Drafts = len(p.chats.Chats), len(p.drafts.Drafts)
	p.Progress, p.Favorites, p.Bookmarks = len(p.config.Progress), len(p.config.Favorites), len(p.config.Bookmarks)
	for _, u := range []string{p.config.Lumibox.URL, p.config.Hostower.URL, p.config.Hermes.URL, p.config.OpenClaw.URL, p.config.Codex.URL, p.config.Sunny.URL, p.config.Indexer.URL} {
		if u != "" {
			p.Services++
		}
	}
	return p, nil
}

// MarkFiles 把这一份里的会话用着的附件编号记进 out。
func (p *Packed) MarkFiles(out map[string]bool) { markFiles(p.chats.Chats, out) }

// Check 在动手恢复之前再看一遍 Unpack 看不懂的部分，免得换到一半才发现有一样读不了。
func (d Data) Check(p *Packed) error {
	if d.CheckMemory != nil && len(p.memory) > 0 {
		if err := d.CheckMemory(p.memory); err != nil {
			return fmt.Errorf("备份里的记忆读不懂：%w", err)
		}
	}
	return nil
}

// Restore 把现在的数据换成备份里的。登录方式、会话、登录记录、收通知的设备和给 Agent 用的两把密钥（查记忆、找资源）保持现在的：
// 备份之后关掉的密钥、退出的设备，不能因为恢复又生效。
func (d Data) Restore(p *Packed) error {
	locked := d.Store.HostsDisabled()
	if err := d.Store.Update(func(st *State) {
		was := *st
		*st = clone(p.config)
		// 各实例的磁盘容量不同，不把备份来源的保留额度带到当前实例。
		st.RemuxCacheGiB = was.RemuxCacheGiB
		st.CreatorAccounts = was.CreatorAccounts
		st.Auth, st.Recall, st.AgentRes = was.Auth, was.Recall, was.AgentRes
		st.BookSources, st.BookEpoch = was.BookSources, was.BookEpoch
		st.BookImports = BookImports{}
		if st.Lumibox.Connection == was.Lumibox.Connection && st.Lumibox.URL == was.Lumibox.URL &&
			st.Lumibox.Token == was.Lumibox.Token && st.Lumibox.User == was.Lumibox.User {
			st.BookImports = was.BookImports
		}
		st.CustomSkills, st.CustomCredentials = was.CustomSkills, was.CustomCredentials
		st.ResourceLinks, st.LinkPending = was.ResourceLinks, was.LinkPending
		// 不导入后台搜索和自动保存授权。保留本机规则，但需要重新选择当前连接。
		st.ChatFollowPermits = nil
		st.ResourceFollows, st.ResourceEpoch = was.ResourceFollows, NewID()
		// 不从备份恢复主动发送权限。更换历史后由用户重新开启。
		st.Proactive = nil
		// 不从备份导入部署关系，也不覆盖本机已有的绑定。
		if was.HermesBinding.ID != "" || st.HermesBinding.ID != "" {
			st.Hermes, st.Providers = was.Hermes, was.Providers
		}
		st.HermesBinding = was.HermesBinding
		if st.Indexer.URL == "" || st.Indexer != was.Indexer {
			st.AgentRes = AgentRes{}
		} else if st.Lumibox.URL != was.Lumibox.URL || st.Lumibox.Token != was.Lumibox.Token || st.Lumibox.User != was.Lumibox.User {
			st.AgentRes.keepSearchOnly()
		}
		st.Push.Key, st.Push.Subs = was.Push.Key, was.Push.Subs
		if locked { // 部署时禁用了主机：备份里的 Hostower 令牌不带进来
			st.Hosts, st.Hostower = was.Hosts, was.Hostower
			for _, c := range st.agents() {
				c.Host = ""
			}
		}
	}); err != nil {
		return err
	}
	if err := d.Chats.replace(p.chats.Chats); err != nil {
		return err
	}
	d.Drafts.mu.Lock()
	err := d.Drafts.save(p.drafts.Drafts)
	d.Drafts.mu.Unlock()
	if err != nil {
		return err
	}
	if d.News != nil && p.news != nil {
		d.News.mu.Lock()
		pending, charges := d.News.s.Deliveries, d.News.s.Charges
		d.News.s = *p.news
		d.News.s.Deliveries, d.News.s.Charges = pending, charges
		d.News.s.Renames = []Rename{} // 备份那时候正在改的名字早就有结果了，任务编号也对不上了
		err = d.News.save()
		d.News.mu.Unlock()
		if err != nil {
			return err
		}
	}
	if d.History != nil && p.history != nil {
		d.History.mu.Lock()
		d.History.s = *p.history
		err = d.History.save()
		d.History.mu.Unlock()
		if err != nil {
			return err
		}
	}
	if d.Infos != nil && p.infos != nil {
		if err := d.Infos.replace(p.infos, p.people, p.images); err != nil {
			return err
		}
	}
	if d.SetMemory != nil && len(p.memory) > 0 {
		return d.SetMemory(p.memory)
	}
	return nil
}

func (c *Chats) replace(list []Chat) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if list == nil {
		list = []Chat{}
	}
	return c.save(list)
}

// replace 换成备份里的资料，先等正在取的做完。备份里没有的图片，盘上有就接着用，没有的看到时按网址重取。
// 备份里的人并进现在的人物库，先写下去再换索引：在哪一步断电都不会有找不到人的作品，多出来的人留给每天的清理。
func (s *Infos) replace(m map[string]Info, people map[string]Person, images map[string][]byte) error {
	s.busy.Lock()
	defer s.busy.Unlock()
	for name, b := range images {
		if err := s.PutImage(name, b); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all := maps.Clone(people)
	for ref, now := range s.people {
		was, ok := all[ref]
		if !ok || now.Read > was.Read { // 生平是哪边新用哪边的
			if now.Photo == "" {
				now.Photo = was.Photo
			}
			was = now
		}
		if all == nil {
			all = map[string]Person{}
		}
		all[ref] = was
	}
	if all == nil {
		all = map[string]Person{}
	}
	return s.commit(m, all)
}

func bundleKey(password string, salt []byte) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, password, salt, bundleIters, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// SealBundle 用口令加密一个包：魔数、16 字节的盐、12 字节的 nonce，后面是密文（AES-256-GCM，魔数和盐一起校验）。
func SealBundle(plain []byte, password string) ([]byte, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	aead, err := bundleKey(password, salt)
	if err != nil {
		return nil, err
	}
	head := append([]byte(bundleMagic), salt...)
	nonce := make([]byte, aead.NonceSize())
	rand.Read(nonce)
	return aead.Seal(append(bytes.Clone(head), nonce...), nonce, plain, head), nil
}

// OpenBundle 用口令解开 SealBundle 的结果。
func OpenBundle(b []byte, password string) ([]byte, error) {
	n := len(bundleMagic) + 16
	if len(b) < n+12 || !bytes.HasPrefix(b, []byte(bundleMagic)) {
		return nil, ErrNotBackup
	}
	aead, err := bundleKey(password, b[len(bundleMagic):n])
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, b[n:n+12], b[n+12:], b[:n])
	if err != nil {
		return nil, ErrPassword
	}
	return plain, nil
}

// SealSnapshot、OpenSnapshot 是本机快照用的：钥匙来自这台机器的加密口令。
func (s *Store) SealSnapshot(plain []byte) []byte {
	nonce := make([]byte, s.snap.NonceSize())
	rand.Read(nonce)
	return s.snap.Seal(nonce, nonce, plain, nil)
}

func (s *Store) OpenSnapshot(b []byte) ([]byte, error) {
	n := s.snap.NonceSize()
	if len(b) < n {
		return nil, ErrNotBackup
	}
	plain, err := s.snap.Open(nil, b[:n], b[n:], nil)
	if err != nil {
		return nil, errors.New("解不开这份快照：加密口令或 key 文件和存的时候不一样")
	}
	return plain, nil
}

// WriteFile 把 b 整个写成 path，断电也不会留下半个文件。给快照用。
func WriteFile(path string, b []byte) error { return writeAtomic(path, b) }
