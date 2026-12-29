// Package store 保存 Aleph 的设置：到各个服务的连接，和登录用的东西。
// 都写在数据目录的 config.json 里；令牌和动态码密钥加密后才落盘。
package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// migrations 把旧格式的 config.json 一步步改成当前格式：第 i 项把版本 i+1 改成 i+2。
// 改格式时只在末尾追加，不改已有的条目；运行时的其他代码只认识当前格式。
var migrations = []func(raw map[string]any){
	// 1 → 2：加上登录用的 auth。
	func(raw map[string]any) { raw["auth"] = map[string]any{} },
	// 2 → 3：加上观看进度。
	func(raw map[string]any) { raw["progress"] = []any{} },
	// 3 → 4：每类媒体的目录从一个变成多个；已有的进度记上它原来所在的目录。
	func(raw map[string]any) {
		lb, _ := raw["lumibox"].(map[string]any)
		libs, _ := lb["libraries"].(map[string]any)
		for kind, v := range libs {
			if s, _ := v.(string); s != "" {
				libs[kind] = []any{s}
			} else {
				libs[kind] = []any{}
			}
		}
		list, _ := raw["progress"].([]any)
		for _, v := range list {
			if p, ok := v.(map[string]any); ok {
				kind, _ := p["kind"].(string)
				if dirs, _ := libs[kind].([]any); len(dirs) > 0 {
					p["dir"] = dirs[0]
				}
			}
		}
	},
	// 4 → 5：加上到 Hostower 的连接。
	func(raw map[string]any) { raw["hostower"] = map[string]any{} },
	// 5 → 6：加上到 Hermes 的连接。
	func(raw map[string]any) { raw["hermes"] = map[string]any{} },
	// 6 → 7：加上到 OpenClaw 的连接。
	func(raw map[string]any) { raw["openclaw"] = map[string]any{} },
	// 7 → 8：加上收藏和联网查资料的设置。
	func(raw map[string]any) {
		raw["favorites"] = []any{}
		raw["meta"] = map[string]any{}
	},
	// 8 → 9：会话加上对外的编号，好在设置页列出、单个退出；以前的会话不知道是哪台设备、什么时候登录的。
	func(raw map[string]any) {
		au, _ := raw["auth"].(map[string]any)
		list, _ := au["sessions"].([]any)
		for _, v := range list {
			if x, ok := v.(map[string]any); ok {
				x["id"] = NewID()
			}
		}
	},
	// 9 → 10：加上漫画和小说的书签。
	func(raw map[string]any) { raw["bookmarks"] = []any{} },
	// 10 → 11：令牌限定的目录从一个变成一组（Lumibox 的令牌可以限定好几个目录）。
	func(raw map[string]any) {
		lb, _ := raw["lumibox"].(map[string]any)
		if lb == nil {
			return
		}
		scopes := []any{}
		if s, _ := lb["scope"].(string); s != "" {
			scopes = append(scopes, s)
		}
		lb["scopes"] = scopes
		delete(lb, "scope")
	},
	// 11 → 12：加上推送通知；默认四类事都推，还没有设备订阅。
	func(raw map[string]any) {
		raw["push"] = map[string]any{"events": []any{"approval", "agent", "agent_done", "download"}, "subs": []any{}}
	},
	// 12 → 13：加上到 Codex 节点的连接。
	func(raw map[string]any) { raw["codex"] = map[string]any{} },
	// 13 → 14：加上小葵聊天用的模型接口。
	func(raw map[string]any) { raw["sunny"] = map[string]any{} },
	// 14 → 15：加上让 Agent 查小葵记忆的密钥。
	func(raw map[string]any) { raw["recall"] = map[string]any{} },
	// 15 → 16：加上资源搜索、天气和小葵看图的模型；通知多了“追的有更新”和“下载完成”两类，已有的设置默认也推。
	func(raw map[string]any) {
		raw["indexer"] = map[string]any{}
		raw["weather"] = map[string]any{}
		if p, _ := raw["push"].(map[string]any); p != nil {
			events, _ := p["events"].([]any)
			p["events"] = append(events, "update", "download_done")
		}
	},
	// 16 → 17：加上升级方式；默认手动。
	func(raw map[string]any) { raw["update"] = map[string]any{} },
	// 17 → 18：加上选模型时列不列某一家服务；默认由 Aleph 判断。
	func(raw map[string]any) { raw["hermes_providers"] = map[string]any{} },
	// 18 → 19：加上每部剧的片头片尾和字幕偏移。进度里的 hidden 没有时就是 false，不用补。
	func(raw map[string]any) { raw["tweaks"] = []any{} },
	// 19 → 20：加上主机告警和自动备份到 Lumibox 的设置；通知多了“主机告警”和“新登录”两类，已有的设置默认也推。
	// 登录记录和恢复码在 auth 里，没有就是空的，不用补。
	func(raw map[string]any) {
		raw["alerts"] = map[string]any{"offline": true, "disk": 90, "mem": 95, "traffic": 90}
		raw["backup"] = map[string]any{}
		if p, _ := raw["push"].(map[string]any); p != nil {
			events, _ := p["events"].([]any)
			p["events"] = append(events, "host", "login")
		}
	},
	// 20 → 21：加上显不显示主机的开关；已经连着 Hostower 的开着，没连的收起来。
	func(raw map[string]any) {
		h, _ := raw["hostower"].(map[string]any)
		u, _ := h["url"].(string)
		raw["hosts"] = u != ""
	},
	// 21 → 22：加上连 Hostower 会话用的令牌。
	func(raw map[string]any) {
		if h, _ := raw["hostower"].(map[string]any); h != nil {
			h["chat_token"] = ""
		}
	},
	// 22 → 23：不再从主机页派任务（改在会话里跟助手说），那个 MCP 令牌用不到了，删掉。
	func(raw map[string]any) {
		if h, _ := raw["hostower"].(map[string]any); h != nil {
			delete(h, "mcp_token")
		}
	},
	// 23 → 24：加上让 Agent 找资源的密钥和它可以存到的目录；默认关着。
	func(raw map[string]any) { raw["agent_res"] = map[string]any{} },
	// 24 → 25：给当前连接一个随机编号。任务记录只保存编号，不保存令牌或它的摘要。
	func(raw map[string]any) {
		if l, _ := raw["lumibox"].(map[string]any); l != nil {
			if u, _ := l["url"].(string); u != "" {
				l["connection"] = NewID()
			}
		}
	},
	// 25 → 26：现有授权保留自己的历史和明确的自动保存能力，新建授权另行分配编号。
	func(raw map[string]any) {
		if a, ok := raw["agent_res"].(map[string]any); ok {
			a["primary_id"], a["mode"], a["limit"], a["revision"], a["name"] = "legacy", "auto", 10, NewID(), "原有授权"
		}
	},
	// 26 → 27：可以把新授权固定到 Hostower 的某个助手。旧授权都手动管理，不能按名字猜目标。
	func(raw map[string]any) {
		a, _ := raw["agent_res"].(map[string]any)
		grants, _ := a["grants"].([]any)
		for _, item := range grants {
			g, _ := item.(map[string]any)
			delete(g, "target")
		}
	},
	// 27 → 28：每份资源授权可指定分类推荐目录。旧授权保留原来的目录，不替用户指定偏好。
	func(raw map[string]any) {
		a, _ := raw["agent_res"].(map[string]any)
		delete(a, "preferred")
		grants, _ := a["grants"].([]any)
		for _, item := range grants {
			g, _ := item.(map[string]any)
			delete(g, "preferred")
		}
	},
	// 28 → 29：旧授权保留手动或面板身份，绝不按名称自动变成直连授权。
	func(raw map[string]any) {
		delete(raw, "resource_links")
		delete(raw, "link_pending")
		a, _ := raw["agent_res"].(map[string]any)
		grants, _ := a["grants"].([]any)
		for _, item := range grants {
			g, _ := item.(map[string]any)
			t, _ := g["target"].(map[string]any)
			delete(t, "kind")
			delete(t, "endpoint")
			delete(t, "identity")
		}
	},
	// 29 → 30：原来的 Hermes 连接仍属手动配置，只有在本机验证后才可以接管。
	func(raw map[string]any) { delete(raw, "hermes_binding") },
	// 30 → 31：主动沟通逐个开启，已有助手不会自行启用。
	func(raw map[string]any) { delete(raw, "proactive") },
	// 31 → 32：旧设置没有资源订阅，不根据旧收藏推断网盘身份。
	func(raw map[string]any) {
		delete(raw, "resource_follows")
		raw["resource_epoch"] = NewID()
		list, _ := raw["favorites"].([]any)
		for _, item := range list {
			f, _ := item.(map[string]any)
			delete(f, "connection")
		}
	},
	// 32 → 33：原有自动下载授权不包含通过会话免确认创建订阅的权限。
	func(raw map[string]any) { delete(raw, "chat_follow_permits") },
	// 33 → 34：旧订阅继续自动识别保存名，不把搜索条件或未确认的字段当成用户指定的存法。
	func(raw map[string]any) {
		list, _ := raw["resource_follows"].([]any)
		for _, item := range list {
			f, _ := item.(map[string]any)
			delete(f, "save_title")
			delete(f, "save_year")
			delete(f, "folder_style")
		}
	},
	// 34 → 35：图书账号由所有者单独连接，旧设置不能预置这份凭据。
	func(raw map[string]any) { delete(raw, "book_account") },
	// 35 → 36：自定义技能只由本机所有者创建，旧配置不能预置。
	func(raw map[string]any) { delete(raw, "custom_skills") },
	// 36 → 37：仅允许从本机凭据设置新建，不接受旧文件中的同名字段。
	func(raw map[string]any) { delete(raw, "custom_credentials") },
	// 37 → 38：来源站会话须由所有者单独登录，不从旧配置或 OPDS 账号推断。
	func(raw map[string]any) { delete(raw, "book_site") },
	// 38 → 39：移除来源站登录，解密前清除已保存的网站会话，保留独立的 OPDS 账号。
	func(raw map[string]any) { delete(raw, "book_site") },
	// 39 → 40：沿用已配置的目录及其加密账号，不从旧配置引入其他平台或目录权限。
	migrateBookSources,
	// 40 → 41：漫画显示名只能来自当前连接上的手动编辑。
	func(raw map[string]any) {
		if books, ok := raw["book_imports"].(map[string]any); ok {
			delete(books, "comic_titles")
		}
	},
	// 41 → 42：隐藏目录只能由本实例的所有者设置。
	func(raw map[string]any) {
		if l, ok := raw["lumibox"].(map[string]any); ok {
			delete(l, "hidden")
		}
	},
	// 42 → 43：转换缓存默认沿用本实例的启动参数。
	func(raw map[string]any) { delete(raw, "remux_cache_gib") },
	// 43 → 44：发布账号与本机的创作页登录目录一一对应。
	func(raw map[string]any) { delete(raw, "creator_accounts") },
}

var formatVersion = len(migrations) + 1

// Libraries 是三类媒体各自在 Lumibox 里的目录，每类可以有好几个（比如分散在几个网盘里），合在一起算一个库；空表示还没选。
type Libraries struct {
	Video []string `json:"video"`
	Comic []string `json:"comic"`
	Novel []string `json:"novel"`
}

// Of 返回某一类媒体的目录。
func (l Libraries) Of(kind string) []string {
	switch kind {
	case "video":
		return l.Video
	case "comic":
		return l.Comic
	case "novel":
		return l.Novel
	}
	return nil
}

// Has 判断 dir 是不是某一类媒体选定的目录之一。
func (l Libraries) Has(kind, dir string) bool {
	return dir != "" && slices.Contains(l.Of(kind), dir)
}

// Lumibox 是到 Lumibox 的连接。URL 为空表示没有连接。Token 落盘时是密文。
type Lumibox struct {
	Connection string    `json:"connection,omitempty"` // 换地址、换令牌或断开以后重新连接都会换编号
	URL        string    `json:"url"`
	Token      string    `json:"token"`
	User       string    `json:"user"`   // 令牌属于谁（连接时从 Lumibox 读到的）
	Scopes     []string  `json:"scopes"` // 令牌限定的目录，可以有好几个；空表示不限
	ReadOnly   bool      `json:"read_only"`
	Libraries  Libraries `json:"libraries"`
	Hidden     []string  `json:"hidden,omitempty"`
}

// Root 是浏览文件、搜索时的起点：令牌只限定一个目录时从那里开始，否则从根目录开始
// （限定了好几个目录时，Lumibox 在根目录下只列出这几个目录和通往它们的上层）。
func (l Lumibox) Root() string {
	if len(l.Scopes) == 1 {
		return l.Scopes[0]
	}
	return "/"
}

// Hostower 是到 Hostower 的连接。URL 为空表示没有连接；两个令牌各管一件事，落盘时都是密文：
// MetricsToken 是 Hostower 的指标令牌（htm_…），只能读 /metrics，用来看主机状态；
// ChatToken 是 Hostower 的会话令牌（htc_…），用来看和接着说“助手”里的会话。没填的那一个对应的功能就不可用。
type Hostower struct {
	URL          string `json:"url"`
	MetricsToken string `json:"metrics_token"`
	ChatToken    string `json:"chat_token"`
}

// Hermes 是到 Hermes Agent 接口服务的连接。
type Hermes = AgentConn

// HermesBinding 只记录部署工具在本机核实过的绑定。已有的手动连接继续用原地址，
// 解除时只移除这份记录。密钥仍只在 Hermes 里加密保存一份。
type HermesBinding struct {
	ID       string `json:"id"`
	Instance string `json:"instance"`
	Base     string `json:"base"`
	Endpoint string `json:"endpoint"`
	Manual   bool   `json:"manual,omitempty"`
}

// AgentConn 是到一个 Agent 接口服务的连接。URL 为空表示没有连接；Key 落盘时是密文。
type AgentConn struct {
	URL string `json:"url"`
	Key string `json:"key"`
	// Host 是它在 Hostower 里哪台主机上：设了就和那边的同一个助手合成一个，选 Agent 时只列一次。空的是没合并。
	Host string `json:"host,omitempty"`
}

// after 是把连接从 old 换成 c 时要存的样子：地址没变、又没另外说是哪台主机时，合并照旧。
func (c AgentConn) after(old AgentConn) AgentConn {
	if c.Host == "" && c.URL == old.URL {
		c.Host = old.Host
	}
	return c
}

// Sunny 是小葵聊天用的模型接口（OpenAI 兼容）。URL 为空表示没有接，她只说固定的台词；Key 落盘时是密文。
// InPrice、OutPrice 是每百万 token 多少元，Daily 是一天最多花多少元；价格不知道（都是 0）时按 token 数封顶。
type Sunny struct {
	URL      string  `json:"url"`
	Key      string  `json:"key"`
	Model    string  `json:"model"`
	InPrice  float64 `json:"in_price"`
	OutPrice float64 `json:"out_price"`
	Daily    float64 `json:"daily"`
	// 看片、看书和她自己开口时用的模型，和上面同一个接口；空着就都用 Model。
	LightModel    string  `json:"light_model"`
	LightInPrice  float64 `json:"light_in_price"`
	LightOutPrice float64 `json:"light_out_price"`
	// Eye 是替她看漫画画面的模型；没有时她看不到画面。
	Eye Eye `json:"eye"`
}

// Eye 是一个能看图的模型接口，可以和聊天的是同一家，也可以是另一家。Model 为空表示没有接；Key 落盘时是密文。
type Eye struct {
	URL      string  `json:"url"`
	Key      string  `json:"key"`
	Model    string  `json:"model"`
	InPrice  float64 `json:"in_price"`
	OutPrice float64 `json:"out_price"`
}

// Indexer 是到资源索引（Prowlarr、Jackett 或别的 Torznab 接口）的连接。URL 为空表示没有接；Key 落盘时是密文。
type Indexer struct {
	URL  string `json:"url"`
	Key  string `json:"key"`
	Kind string `json:"kind"` // prowlarr | torznab
}

// BookAccount 是所有者的只读图书连接，不授予助手访问权。账号和密码落盘前加密。
type BookAccount struct {
	URL      string `json:"url"` // HTTPS 入口，可含目录路径
	User     string `json:"user"`
	Password string `json:"password"`
	Revision string `json:"revision"` // 每次设置时重新生成的公开编号
}

// Weather 是小葵看哪里的天气。Place 为空表示没有选。坐标只留两位小数，查天气够用了。
type Weather struct {
	Place string  `json:"place"`
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
}

// Light 是看片、看书和她自己开口时该用的模型。
func (s Sunny) Light() Sunny {
	if s.LightModel != "" {
		s.Model, s.InPrice, s.OutPrice = s.LightModel, s.LightInPrice, s.LightOutPrice
	}
	return s
}

// Passkey 是一个登记过的 Passkey。ID 和 PublicKey 是不带填充的 URL 安全 base64。
type Passkey struct {
	ID        string `json:"id"`
	PublicKey string `json:"public_key"`
	Name      string `json:"name"`
	SignCount uint32 `json:"sign_count"`
	CreatedAt int64  `json:"created_at"`
}

// Session 是一个登录会话。只保存会话令牌的 SHA-256，拿到这个文件也冒充不了会话。
// ID 是对外的编号（设置页里列出、单个退出时用），和令牌没有关系，看到它也冒充不了会话。
type Session struct {
	ID       string `json:"id"`
	Hash     string `json:"hash"`
	Expires  int64  `json:"expires"`
	Created  int64  `json:"created"`   // 登录的时间；迁移来的旧会话是 0
	LastUsed int64  `json:"last_used"` // 最近一次用它访问的时间，粗略到几分钟
	Device   string `json:"device"`    // 从浏览器的 User-Agent 归纳出的设备和浏览器，例如“iPhone · Safari”；认不出时为空
	Method   string `json:"method"`    // password（密码加动态码，含首次设置）| passkey | bill（仅随手记账）
}

// NewID 生成一个随机的对外编号（会话、书签用）。
func NewID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return fmt.Sprintf("%x", b)
}

// Login 是一条登录记录：成功的一条一次；连着输错的合成一条，N 是错了几次。
type Login struct {
	ID      string `json:"id"`
	At      int64  `json:"at"`
	OK      bool   `json:"ok"`
	N       int    `json:"n,omitempty"`
	Device  string `json:"device"`            // 和 Session 的 Device 一样，归纳出来的
	From    string `json:"from,omitempty"`    // 从哪个地址来的
	Method  string `json:"method,omitempty"`  // password | passkey | recovery | bill
	Session string `json:"session,omitempty"` // 成功的那次开出来的会话编号
}

// Auth 是登录用的东西。Password 为空表示还没有做首次设置。TOTPSecret 落盘时是密文。
type Auth struct {
	Password   string    `json:"password"`    // 密码的哈希
	TOTPSecret string    `json:"totp"`        // 动态码密钥
	TOTPLast   int64     `json:"totp_last"`   // 上次用掉的动态码的时间步，同一个码不能用两次
	UserHandle string    `json:"user_handle"` // Passkey 里代表所有者的随机编号
	Passkeys   []Passkey `json:"passkeys"`
	Sessions   []Session `json:"sessions"`
	Recovery   []string  `json:"recovery,omitempty"` // 还没用掉的恢复码，只存 SHA-256
	Log        []Login   `json:"log,omitempty"`      // 登录记录，新的在前
	LogSeen    int64     `json:"log_seen,omitempty"` // 这之前的登录已经看过了，铃铛里不再提
}

// Alerts 是主机告警：离线提不提醒，磁盘、内存、流量用到百分之几提醒（0 是不提醒）。
type Alerts struct {
	Offline bool `json:"offline"`
	Disk    int  `json:"disk"`
	Mem     int  `json:"mem"`
	Traffic int  `json:"traffic"`
}

// CloudBackup 是每天自动存一份加密备份到 Lumibox。Dir 为空表示没开；Password 是备份口令，落盘时是密文。
type CloudBackup struct {
	Dir      string `json:"dir"`
	Password string `json:"password"`
	Last     int64  `json:"last"`            // 上次成功的时间
	Error    string `json:"error,omitempty"` // 上次失败的原因；成功后清掉
}

// Progress 是一项媒体看到哪里了。Lumibox 自己的进度接口不认令牌，所以进度存在 Aleph 这边。
// Pos 和 Total 的单位随类型不同：视频是秒，漫画是页，小说是分块后的位置。
type Progress struct {
	Kind    string  `json:"kind"`
	Dir     string  `json:"dir"`  // 在哪个库目录里
	Name    string  `json:"name"` // 库目录下的名字
	Part    string  `json:"part"` // 哪一集、哪一话；单个文件时为空
	Pos     float64 `json:"pos"`
	Total   float64 `json:"total"`
	Updated int64   `json:"updated"`
	Hidden  bool    `json:"hidden,omitempty"` // 从“继续看”里拿掉了；位置还留着，再打开看又会出现
}

// Tweak 是一部剧的播放微调，每一集都用：片头有多长、片尾从结束前多少秒开始、字幕晚多少秒出来（早就是负的）。单位都是秒。
type Tweak struct {
	Dir   string  `json:"dir"`
	Name  string  `json:"name"`
	Intro float64 `json:"intro"`
	Outro float64 `json:"outro"`
	Sub   float64 `json:"sub"`
}

// Favorite 是收藏的一项媒体。
type Favorite struct {
	Connection string `json:"connection,omitempty"`
	Kind       string `json:"kind"`
	Dir        string `json:"dir"`
	Name       string `json:"name"`
	Added      int64  `json:"added"`
}

// Bookmark 是漫画或小说里的一个书签。Pos 和 Progress 的 Pos 一样：漫画是页码（从 1 开始），小说是分块后的位置。
// Note 是加书签时那里的一小段文字（小说）或者为空（漫画），只用来在列表里认出是哪儿。
type Bookmark struct {
	ID    string  `json:"id"`
	Kind  string  `json:"kind"`
	Dir   string  `json:"dir"`
	Name  string  `json:"name"`
	Part  string  `json:"part"`
	Pos   float64 `json:"pos"`
	Total float64 `json:"total"`
	Note  string  `json:"note"`
	Added int64   `json:"added"`
}

// MetaConf 是联网查封面和简介的设置。TMDBKey 是所有者自己在 TMDB 申请的 API 密钥，落盘时是密文；
// Bangumi 和 Open Library 不要密钥。
type MetaConf struct {
	TMDBKey string `json:"tmdb_key"`
}

// Push 是推送通知的设置。Key 是 VAPID 私钥（P-256 的 d，base64url），落盘时是密文；第一次有设备订阅时生成。
// Events 是要推送哪几类事：approval（Hostower 待批准）、agent（Agent 等你确认）、agent_done（Agent 回答完了）、
// update（追的有更新）、download（下载失败）、download_done（下载完成）。
type Push struct {
	Key    string    `json:"key"`
	Events []string  `json:"events"`
	Subs   []PushSub `json:"subs"`
}

// PushSub 是一台订阅了通知的设备（浏览器给的推送地址和加密用的公钥）。Lang 是订阅时界面的语言，通知按它写。
// Session 是它在哪个登录里（会话的编号）：让那个登录退出时，通知也要一起停。没有记的是还不知道，那台设备下次打开 Aleph 时补上。
type PushSub struct {
	ID       string `json:"id"`
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
	Lang     string `json:"lang"`
	Name     string `json:"name"`
	Added    int64  `json:"added"`
	Session  string `json:"session,omitempty"`
}

// State 是全部设置。Progress 按最近看的排在前面，Favorites 按收藏的先后、新的在前。
type State struct {
	CreatorAccounts   []CreatorAccount   `json:"creator_accounts,omitempty"`
	Version           int                `json:"version"`
	RemuxCacheGiB     int                `json:"remux_cache_gib,omitempty"` // 零表示继承本实例的启动参数
	Lumibox           Lumibox            `json:"lumibox"`
	Hostower          Hostower           `json:"hostower"`
	Hosts             bool               `json:"hosts"` // 显不显示主机：关着时页签、Hostower 的设置、告警和审批提醒都收起来，也不去问 Hostower
	Hermes            Hermes             `json:"hermes"`
	HermesBinding     HermesBinding      `json:"hermes_binding,omitzero"`
	Proactive         []Proactive        `json:"proactive,omitempty"`
	ResourceLinks     []ResourceLink     `json:"resource_links,omitempty"`
	LinkPending       []LinkOperation    `json:"link_pending,omitempty"`
	Providers         map[string]bool    `json:"hermes_providers"` // 选模型时列不列 Hermes 的某一家服务；没设过的由 Aleph 判断
	OpenClaw          AgentConn          `json:"openclaw"`         // 到 OpenClaw 网关的连接，Key 是网关令牌
	Codex             AgentConn          `json:"codex"`            // 到 Aleph 节点（跑 Codex）的连接，Key 是节点的访问密钥
	Sunny             Sunny              `json:"sunny"`            // 小葵聊天用的模型
	Recall            Recall             `json:"recall"`           // 让 Agent 查小葵的记忆
	Auth              Auth               `json:"auth"`
	Progress          []Progress         `json:"progress"`
	Favorites         []Favorite         `json:"favorites"`
	Meta              MetaConf           `json:"meta"`
	Bookmarks         []Bookmark         `json:"bookmarks"` // 新加的在前
	Push              Push               `json:"push"`
	Indexer           Indexer            `json:"indexer"` // 找外部资源用的索引
	BookSources       []BookSource       `json:"book_sources,omitempty"`
	BookEpoch         string             `json:"book_epoch,omitempty"`
	BookImports       BookImports        `json:"book_imports,omitzero"`
	CustomSkills      string             `json:"custom_skills,omitempty"`      // 所有者编写的文本技能，整份 JSON 加密落盘
	CustomCredentials string             `json:"custom_credentials,omitempty"` // 自定义凭据，包含名称和地址在内整份加密
	ResourceEpoch     string             `json:"resource_epoch,omitempty"`
	ChatFollowPermits []ChatFollowPermit `json:"chat_follow_permits,omitempty"`
	ResourceFollows   []ResourceFollow   `json:"resource_follows,omitempty"`
	AgentRes          AgentRes           `json:"agent_res"` // 让 Agent 找资源、存进网盘
	Weather           Weather            `json:"weather"`   // 小葵看哪里的天气
	Update            Upgrade            `json:"update"`
	Tweaks            []Tweak            `json:"tweaks"` // 每部剧的片头片尾和字幕偏移，新改的在前
	Alerts            Alerts             `json:"alerts"` // 主机告警
	Backup            CloudBackup        `json:"backup"` // 自动备份到 Lumibox
}

// fresh 是新装的设置：推送默认每类事都推，主机告警都开着（和迁移里给旧设置补的一样）。
func fresh() State {
	return State{
		Version: formatVersion,
		Push:    Push{Events: []string{"approval", "agent", "agent_done", "download", "update", "download_done", "host", "login"}},
		Alerts:  Alerts{Offline: true, Disk: 90, Mem: 95, Traffic: 90},
	}
}

// secrets 是设置里落盘时要加密的那几项。
func (s *State) secrets() []*string {
	all := []*string{&s.Lumibox.Token, &s.Auth.TOTPSecret, &s.Hostower.MetricsToken, &s.Hostower.ChatToken, &s.Hermes.Key, &s.OpenClaw.Key,
		&s.Meta.TMDBKey, &s.Push.Key, &s.Codex.Key, &s.Sunny.Key, &s.Sunny.Eye.Key, &s.Indexer.Key, &s.Backup.Password,
		&s.CustomSkills, &s.CustomCredentials}
	for i := range s.BookSources {
		all = append(all, &s.BookSources[i].User, &s.BookSources[i].Password)
	}
	for i := range s.ResourceLinks {
		all = append(all, &s.ResourceLinks[i].Key)
	}
	return all
}

// upgrade 读一份带版本号的 JSON：旧格式按 steps 一步步改成当前格式，再解到 into 里。what 是它叫什么，写在出错的说明里。
// 返回它原来的版本。
func upgrade(b []byte, what string, steps []func(map[string]any), into any) (int, error) {
	current := len(steps) + 1
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return 0, fmt.Errorf("%s损坏：%w", what, err)
	}
	v, _ := raw["version"].(float64)
	from := int(v)
	if from < 1 || from > current {
		return 0, fmt.Errorf("%s的版本是 %d，这个程序只认识到 %d", what, from, current)
	}
	for i := from; i < current; i++ {
		steps[i-1](raw)
	}
	raw["version"] = current
	b, _ = json.Marshal(raw)
	if err := json.Unmarshal(b, into); err != nil {
		return 0, fmt.Errorf("%s损坏：%w", what, err)
	}
	return from, nil
}

// Upgrade 是升级方式。
type Upgrade struct {
	Auto bool `json:"auto"` // 有新版本时自己升级；默认只提示
}

// Store 是打开的设置。可以并发使用。
type Store struct {
	path       string
	aead       cipher.AEAD
	mem        cipher.AEAD // 小葵的记忆另用一把钥匙
	snap       cipher.AEAD // 本机快照也另用一把
	production []byte      // 制作会话的目标和输入摘要，只在本机核对
	ledger     ledgerStore // 账本与设置分开加密、加锁
	mu         sync.RWMutex
	s          State

	noHosts bool // 部署时禁用了主机，见 DisableHosts
}

// Open 打开数据目录里的设置，目录不存在时创建。
// secret 是加密用的口令；为空时用数据目录里的 key 文件（第一次自动生成）。
// key 文件和设置放在一起，只能防住设置文件单独泄露；要真正分开保管，请提供 secret。
func Open(dir, secret string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建数据目录：%w", err)
	}
	material := []byte(secret)
	if secret == "" {
		keyPath := filepath.Join(dir, "key")
		b, err := os.ReadFile(keyPath)
		if errors.Is(err, os.ErrNotExist) {
			b = make([]byte, 32)
			rand.Read(b)
			err = os.WriteFile(keyPath, b, 0o600)
		}
		if err != nil {
			return nil, fmt.Errorf("读写密钥文件：%w", err)
		}
		material = b
	}
	derive := func(info string) (cipher.AEAD, error) {
		key, err := hkdf.Key(sha256.New, material, nil, info, 32)
		if err != nil {
			return nil, err
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, err
		}
		return cipher.NewGCM(block)
	}
	aead, err := derive("aleph config v1")
	if err != nil {
		return nil, err
	}
	mem, err := derive("aleph sunny memory v1")
	if err != nil {
		return nil, err
	}
	snap, err := derive("aleph snapshot v1")
	if err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "config.json"), aead: aead, mem: mem, snap: snap, s: fresh()}
	if s.production, err = hkdf.Key(sha256.New, material, nil, "aleph production v1", 32); err != nil {
		return nil, err
	}
	if s.ledger.key, err = derive("aleph ledger v1"); err != nil {
		return nil, err
	}

	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读设置：%w", err)
	}
	s.s = State{}
	from, err := upgrade(b, "设置文件", migrations, &s.s)
	if err != nil {
		return nil, err
	}
	s.s.AgentRes.trimPreferred()
	for _, f := range s.s.secrets() {
		if *f, err = s.open(*f); err != nil {
			break
		}
	}
	if err != nil {
		return nil, errors.New("解不开保存的密文：加密口令或 key 文件和保存时的不一样")
	}
	if from != formatVersion {
		if err := s.save(s.s); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// ProductionTag 把制作会话固定到选定的连接和助手。签名不随备份转移。
func (s *Store) ProductionTag(fields ...string) string {
	b, _ := json.Marshal(fields)
	h := hmac.New(sha256.New, s.production)
	h.Write(b)
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func clone(s State) State {
	s.CreatorAccounts = slices.Clone(s.CreatorAccounts)
	s.ChatFollowPermits = slices.Clone(s.ChatFollowPermits)
	s.ResourceFollows = slices.Clone(s.ResourceFollows)
	for i := range s.ResourceFollows {
		f := &s.ResourceFollows[i]
		f.Review = slices.Clone(f.Review)
		f.Results, f.Seen, f.Done = slices.Clone(f.Results), slices.Clone(f.Seen), slices.Clone(f.Done)
	}
	s.Proactive = slices.Clone(s.Proactive)
	s.Auth.Passkeys = slices.Clone(s.Auth.Passkeys)
	s.Auth.Sessions = slices.Clone(s.Auth.Sessions)
	s.Auth.Recovery = slices.Clone(s.Auth.Recovery)
	s.Auth.Log = slices.Clone(s.Auth.Log)
	s.Progress = slices.Clone(s.Progress)
	s.Favorites = slices.Clone(s.Favorites)
	s.Bookmarks = slices.Clone(s.Bookmarks)
	s.Tweaks = slices.Clone(s.Tweaks)
	s.Push.Events = slices.Clone(s.Push.Events)
	s.Push.Subs = slices.Clone(s.Push.Subs)
	s.Providers = maps.Clone(s.Providers)
	s.ResourceLinks = slices.Clone(s.ResourceLinks)
	s.BookSources = slices.Clone(s.BookSources)
	s.BookImports = s.BookImports.clone()
	s.LinkPending = slices.Clone(s.LinkPending)
	s.AgentRes = s.AgentRes.clone()
	s.Lumibox.Scopes = slices.Clone(s.Lumibox.Scopes)
	s.Lumibox.Hidden = slices.Clone(s.Lumibox.Hidden)
	s.Lumibox.Libraries = Libraries{slices.Clone(s.Lumibox.Libraries.Video), slices.Clone(s.Lumibox.Libraries.Comic), slices.Clone(s.Lumibox.Libraries.Novel)}
	return s
}

// Dir 是数据目录（设置文件所在的目录）。
func (s *Store) Dir() string { return filepath.Dir(s.path) }

// Get 返回全部设置的一份副本。
func (s *Store) Get() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := clone(s.s)
	if s.noHosts {
		st.Hosts, st.Hostower = false, Hostower{}
	}
	return st
}

// DisableHosts 在部署时禁用主机（启动参数 -no-hosts），启动时调一次。之后从这里读不到 Hostower 的地址和令牌，
// 所以没有哪个功能能去问它；已经存着的连接留在盘上，去掉这个参数就回来。
func (s *Store) DisableHosts() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noHosts = true
}

// HostsDisabled 说主机是不是在部署时禁用了。
func (s *Store) HostsDisabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.noHosts
}

// Update 修改设置并写盘；写盘失败时内存里的设置不变。
func (s *Store) Update(fn func(*State)) error {
	return s.UpdateChecked(func(st *State) error { fn(st); return nil })
}

// UpdateChecked 把最后一次核对和写入放在同一把锁下。返回错误时不改变内存和磁盘。
func (s *Store) UpdateChecked(fn func(*State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := clone(s.s)
	if err := fn(&next); err != nil {
		return err
	}
	// 撤销、断开资源搜索、换网盘等路径都要记下待清理的工具，不能留下无法再配对的助手。
	for _, old := range s.s.AgentRes.Grants {
		if old.Target.Kind != "" && !slices.ContainsFunc(next.AgentRes.Grants, func(x ResourceGrant) bool { return x.ID == old.ID }) {
			next.LinkPending = append(next.LinkPending, LinkOperation{Target: old.Target, Transaction: NewID() + NewID(), Action: "disconnect", Grant: old.ID, Mode: old.Mode, Hash: old.Hash})
		}
	}
	next.AgentRes.trimPreferred()
	// 即使断开后填回相同的索引地址和令牌，也需要重新核对订阅。
	if next.Indexer != s.s.Indexer {
		next.ResourceEpoch = NewID()
	}
	invalidateFollows(s.s, &next)
	// 换地址、换凭据、解除绑定后不能沿用旧授权。同名的新连接也要重新开启。
	if len(next.Proactive) > 0 {
		direct := s.s.Hermes.URL != next.Hermes.URL || s.s.Hermes.Key != next.Hermes.Key || s.s.HermesBinding != next.HermesBinding
		remote := s.s.Hostower.URL != next.Hostower.URL || s.s.Hostower.ChatToken != next.Hostower.ChatToken
		next.Proactive = slices.DeleteFunc(next.Proactive, func(p Proactive) bool {
			return p.Host == "" && direct || p.Host != "" && (remote || p.Host == next.Hermes.Host)
		})
	}
	next.Version = formatVersion
	if err := s.save(next); err != nil {
		return err
	}
	s.s = next
	return nil
}

// ResetLogin 清掉登录用的一切，回到首次设置（启动参数 -reset-login）。通知也不再发给以前的设备，让 Agent 找资源的密钥也作废：
// 会这样从头来过的，多半是怀疑有别人进来过。
func (s *Store) ResetLogin() error {
	return s.Update(func(st *State) {
		st.Auth, st.Push.Subs, st.AgentRes = Auth{}, nil, AgentRes{Dirs: st.AgentRes.Dirs}
		st.ChatFollowPermits = nil
		st.ResourceFollows = nil
		st.Proactive = nil
	})
}

// CheckSession 只认网页会话。即便摘要相同，受限的记账登录也不能拿到网页权限。
// 每个接口请求都要查一次，所以直接在锁里查，不像 Get 那样复制整份设置。
func (s *Store) CheckSession(hash string, now int64) (lastUsed int64, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, x := range s.s.Auth.Sessions {
		if x.Method != "bill" && x.Hash == hash && x.Expires > now {
			return x.LastUsed, true
		}
	}
	return 0, false
}

// BillSession 只查询受限的记账登录，核对时不用复制其他设置。
func (s *Store) BillSession(hash string, now int64) (Session, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.billSessionLocked(hash, now)
}

func (s *Store) billSessionLocked(hash string, now int64) (Session, bool) {
	for _, x := range s.s.Auth.Sessions {
		if x.Method == "bill" && x.Expires > now && subtle.ConstantTimeCompare([]byte(x.Hash), []byte(hash)) == 1 {
			return x, true
		}
	}
	return Session{}, false
}

// SessionID 返回哈希为 hash 的会话的对外编号。
func (s *Store) SessionID(hash string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, x := range s.s.Auth.Sessions {
		if x.Hash == hash {
			return x.ID, true
		}
	}
	return "", false
}

// Lumibox 返回到 Lumibox 的连接设置。
func (s *Store) Lumibox() Lumibox {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.s.Lumibox
}

// SetLumibox 保存到 Lumibox 的连接设置。换地址或令牌以后，不能沿用上一条连接的任务和 Agent 目录。
func (s *Store) SetLumibox(lb Lumibox) error {
	return s.Update(func(st *State) {
		lb.Connection = st.Lumibox.Connection
		// 刷新令牌、探测权限不能清除隐藏列表，也不能把目录带给另一网盘。
		lb.Hidden = nil
		if lb.URL != "" && lb.URL == st.Lumibox.URL && lb.User == st.Lumibox.User {
			lb.Hidden = st.Lumibox.Hidden
		}
		if st.Lumibox.URL != lb.URL || st.Lumibox.Token != lb.Token || st.Lumibox.User != lb.User {
			st.AgentRes.keepSearchOnly()
			st.BookImports = BookImports{}
			lb.Connection = ""
		}
		if lb.URL != "" && lb.Connection == "" {
			lb.Connection = NewID()
		}
		st.Lumibox = lb
	})
}

// Hostower 返回到 Hostower 的连接设置。
func (s *Store) Hostower() Hostower {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.noHosts {
		return Hostower{}
	}
	return s.s.Hostower
}

// Watched 返回后台要去问的那个 Hostower：没有连接、或者主机收起来了，就是空的。
func (s *Store) Watched() Hostower {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.s.Hosts || s.noHosts {
		return Hostower{}
	}
	return s.s.Hostower
}

// SetHostower 保存到 Hostower 的连接设置。
func (s *Store) SetHostower(h Hostower) error {
	return s.Update(func(st *State) { st.Hostower = h })
}

// Hermes 返回到 Hermes 的连接设置。
func (s *Store) Hermes() Hermes {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.s.Hermes
}

var ErrHermesInUse = errors.New("请先在“资源搜索”中撤销此连接下的助手授权，等 Hermes 完成清理后再试。")

// DirectHermesInUse 也计算暂未送达的清理请求，换路后这些请求就无法完成。
func (st *State) DirectHermesInUse() bool {
	direct := func(t ResourceTarget) bool { return t.Kind == "plugin" && t.Host == "direct" }
	return slices.ContainsFunc(st.AgentRes.Grants, func(g ResourceGrant) bool { return direct(g.Target) }) ||
		slices.ContainsFunc(st.LinkPending, func(op LinkOperation) bool { return direct(op.Target) })
}

// SetHermes 保存到 Hermes 的连接设置。手动换地址或密钥后，部署工具不能再撤销新连接。
func (s *Store) SetHermes(h Hermes) error {
	return s.UpdateChecked(func(st *State) error {
		if st.Hermes.URL != h.URL || st.Hermes.Key != h.Key {
			if st.HermesBinding.ID != "" && st.DirectHermesInUse() {
				return ErrHermesInUse
			}
			st.HermesBinding = HermesBinding{}
		}
		if st.Hermes.URL != h.URL {
			st.Providers = nil
		}
		st.Hermes = h.after(st.Hermes)
		return nil
	})
}

// HermesProviders 返回选模型时列不列某一家服务的设置。
func (s *Store) HermesProviders() map[string]bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return maps.Clone(s.s.Providers)
}

// SetHermesProvider 设定选模型时列不列某一家服务。
func (s *Store) SetHermesProvider(id string, show bool) error {
	return s.Update(func(st *State) {
		if st.Providers == nil {
			st.Providers = map[string]bool{}
		}
		st.Providers[id] = show
	})
}

// OpenClaw 返回到 OpenClaw 的连接设置。
func (s *Store) OpenClaw() AgentConn {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.s.OpenClaw
}

// SetOpenClaw 保存到 OpenClaw 的连接设置。
func (s *Store) SetOpenClaw(c AgentConn) error {
	return s.Update(func(st *State) { st.OpenClaw = c.after(st.OpenClaw) })
}

// Codex 返回到 Codex 节点的连接设置。
func (s *Store) Codex() AgentConn {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.s.Codex
}

// SetCodex 保存到 Codex 节点的连接设置。
func (s *Store) SetCodex(c AgentConn) error {
	return s.Update(func(st *State) { st.Codex = c.after(st.Codex) })
}

// AgentHosts 是直接连着的几种 Agent 各自和 Hostower 里哪台主机上的合并了；没合并的是空的，没连着的不在里面。
func (s *Store) AgentHosts() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[string]string{}
	for kind, c := range s.s.agents() {
		if c.URL != "" {
			out[kind] = c.Host
		}
	}
	return out
}

// SetAgentHost 把直接连着的这种 Agent 和 Hostower 里 host 上的合并；host 为空是分开。没连着这种时返回 false。
func (s *Store) SetAgentHost(kind, host string) (bool, error) {
	if h, ok := s.AgentHosts()[kind]; !ok || h == host {
		return ok, nil
	}
	return true, s.Update(func(st *State) { st.agents()[kind].Host = host })
}

// agents 按种类取直接连着的几个 Agent；种类的叫法和 Hostower 里一样。
func (s *State) agents() map[string]*AgentConn {
	return map[string]*AgentConn{"hermes": &s.Hermes, "openclaw": &s.OpenClaw, "codex": &s.Codex}
}

// Sunny 返回小葵聊天用的模型接口。
func (s *Store) Sunny() Sunny {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.s.Sunny
}

// SetSunny 保存小葵聊天用的模型接口。
func (s *Store) SetSunny(v Sunny) error {
	return s.Update(func(st *State) { st.Sunny = v })
}

// Recall 是让 Agent 查小葵记忆用的密钥：只存它的 SHA-256，空着就是关着。
type Recall struct {
	Hash    string `json:"hash"`
	Created int64  `json:"created"`
}

func (s *Store) Recall() Recall {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.s.Recall
}

func (s *Store) SetRecall(v Recall) error {
	return s.Update(func(st *State) { st.Recall = v })
}

// AgentRes 是让 Agent 找资源、存进网盘的设置：密钥只存它的 SHA-256，空着就是关着；Dirs 是它可以存到的目录，nil 是还没选过。
type AgentRes struct {
	Grants []ResourceGrant `json:"grants,omitempty"`
	// 原有的一组授权保留原来的管理接口。换钥不改变任务归属。
	PrimaryID string            `json:"primary_id,omitempty"`
	Name      string            `json:"name,omitempty"`
	Mode      string            `json:"mode,omitempty"`
	Revision  string            `json:"revision,omitempty"`
	Limit     int               `json:"limit,omitempty"`
	Hash      string            `json:"hash"`
	Created   int64             `json:"created"`
	Dirs      []string          `json:"dirs"`
	Preferred map[string]string `json:"preferred,omitempty"`
}

func (s *Store) AgentRes() AgentRes {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.s.AgentRes.clone()
}

// save 把设置写到盘上（见 writeAtomic），断电也不会留下半个文件。
func (s *Store) save(st State) error {
	st.ResourceLinks = slices.Clone(st.ResourceLinks)
	st.BookSources = slices.Clone(st.BookSources)
	for _, f := range st.secrets() {
		*f = s.seal(*f)
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(s.path, b); err != nil {
		return fmt.Errorf("写设置：%w", err)
	}
	return nil
}

// writeAtomic 把 b 写成 path：先写到旁边的临时文件、落盘（Sync），再改名替换。
// 改名之前内容已经在盘上，所以断电或进程被杀时，path 要么是旧的完整内容，要么是新的完整内容。
// 调用方各自持有自己的锁，同一个 path 不会被同时写。
func writeAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// memoryFile 是小葵的记忆文件的外层：正文整个加密，外面只看得到格式版本。
type memoryFile struct {
	Version int    `json:"version"`
	Cipher  string `json:"cipher"`
}

const memoryAAD = "sunny-memory:1"

// ReadMemory 读出小葵的记忆（解密后的内容）；还没有时是空的。
func (s *Store) ReadMemory() ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(s.Dir(), "sunny-memory.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f memoryFile
	if err := json.Unmarshal(b, &f); err != nil || f.Version != 1 {
		return nil, errors.New("小葵的记忆文件损坏，或者是更新的版本写的")
	}
	raw, err := base64.StdEncoding.DecodeString(f.Cipher)
	n := s.mem.NonceSize()
	if err != nil || len(raw) < n {
		return nil, errors.New("小葵的记忆文件损坏")
	}
	plain, err := s.mem.Open(nil, raw[:n], raw[n:], []byte(memoryAAD))
	if err != nil {
		return nil, errors.New("解不开小葵的记忆：加密口令或 key 文件和保存时的不一样")
	}
	return plain, nil
}

// WriteMemory 加密后写下小葵的记忆。
func (s *Store) WriteMemory(plain []byte) error {
	nonce := make([]byte, s.mem.NonceSize())
	rand.Read(nonce)
	b, err := json.Marshal(memoryFile{Version: 1, Cipher: base64.StdEncoding.EncodeToString(s.mem.Seal(nonce, nonce, plain, []byte(memoryAAD)))})
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(s.Dir(), "sunny-memory.json"), b)
}

func (s *Store) seal(plain string) string {
	if plain == "" {
		return ""
	}
	nonce := make([]byte, s.aead.NonceSize())
	rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, []byte(plain), nil))
}

func (s *Store) open(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	b, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(b) < s.aead.NonceSize() {
		return "", errors.New("密文格式不对")
	}
	n := s.aead.NonceSize()
	plain, err := s.aead.Open(nil, b[:n], b[n:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
