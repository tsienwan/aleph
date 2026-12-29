package server

// 演示数据：只在用 -demo 启动时返回，用来在没有连接任何服务的情况下检查界面。
// 标题、主机名都是虚构的；没有封面图片，界面会按标题生成占位封面。

// Item 是媒体库里的一项。Cover 为空时界面生成占位封面。
type Item struct {
	ID          string  `json:"id"`
	Dir         string  `json:"dir"`  // 在哪个库目录里
	Kind        string  `json:"kind"` // video | comic | novel
	Title       string  `json:"title"`
	CustomTitle bool    `json:"custom_title,omitempty"` // 漫画的手动书名，不再自动精简。
	Subtitle    string  `json:"subtitle"`
	Cover       string  `json:"cover"`
	Backdrop    string  `json:"backdrop,omitempty"` // 影视横图，没有时仍用 Cover
	Progress    float64 `json:"progress"`           // 0 到 1；0 表示还没开始
	Added       int64   `json:"added,omitempty"`    // Lumibox 给的修改时间，只用来排“最近添加”
	Folder      bool    `json:"folder,omitempty"`   // 在网盘中是文件夹
	Multiple    bool    `json:"multiple,omitempty"` // 已确认有多集或多部视频
	Favorite    bool    `json:"favorite,omitempty"`
	BookAuthor  string  `json:"book_author,omitempty"` // 同名的书按作者区分。
	Finished    bool    `json:"finished,omitempty"`    // 单个分卷文件是否已读完。
	Next        bool    `json:"next,omitempty"`        // 上一集看完了，Subtitle 是接着要看的那一集
	*BookLabels
}

var demoItems = []Item{
	{ID: "v1", Kind: "video", Title: "深海纪录", Subtitle: "第 3 集 · 剩 18 分钟", Progress: 0.58},
	{ID: "v2", Kind: "video", Title: "大雄兔", Subtitle: "2008 · 电影"},
	{ID: "v3", Kind: "video", Title: "风之谷地", Subtitle: "12 集"},
	{ID: "v4", Kind: "video", Title: "群星", Subtitle: "8 集", Progress: 0.2},
	{ID: "v5", Kind: "video", Title: "沙丘之歌", Subtitle: "电影"},
	{ID: "v6", Kind: "video", Title: "极地来信", Subtitle: "6 集"},
	{ID: "v7", Kind: "video", Title: "雨林深处的回声", Subtitle: "纪录片 · 4 集"},
	{ID: "c1", Kind: "comic", Title: "星港漫游", Subtitle: "第 12 话 · 14 / 32 页", Progress: 0.44},
	{ID: "c2", Kind: "comic", Title: "猫与旧书店", Subtitle: "共 48 话"},
	{ID: "c3", Kind: "comic", Title: "机械花园", Subtitle: "共 21 话", Progress: 0.1},
	{ID: "c4", Kind: "comic", Title: "夏日铁道", Subtitle: "共 9 话"},
	{ID: "c5", Kind: "comic", Title: "北境骑士团", Subtitle: "共 63 话"},
	{ID: "n1", Kind: "novel", Title: "长夜行", Subtitle: "第 86 章 · 62%", Progress: 0.62},
	{ID: "n2", Kind: "novel", Title: "渡口", Subtitle: "共 24 章"},
	{ID: "n3", Kind: "novel", Title: "灯塔看守人的最后一个冬天", Subtitle: "共 31 章", Progress: 0.3},
	{ID: "n4", Kind: "novel", Title: "山中杂记", Subtitle: "共 112 篇"},
}

var demoInbox = []InboxItem{
	{ID: "approval:demo-1", Kind: "approval", Title: "重启 nginx，让新配置生效", Detail: "web-1", Level: "L2", Link: "/agent"},
	{ID: "agent:demo-2", Kind: "agent", Title: "清理旧备份", Detail: "删掉 /srv/backup 下 30 天前的备份", Link: "/agent"},
	{ID: "download:demo-3", Kind: "download", Title: "https://example.com/big-buck-bunny-4k.mkv", Detail: "连接超时", Link: "/downloads"},
	{ID: "update:demo-4", Kind: "update", Title: "星港漫游", Detail: "第 13 话", Count: 2, Link: "/downloads"},
	{ID: "download_done:demo-5", Kind: "download_done", Title: "Sintel.2010.1080p", Link: "/downloads"},
}

func demoByKind(kind string) []Item {
	out := []Item{}
	for _, it := range demoItems {
		if it.Kind == kind {
			out = append(out, it)
		}
	}
	return out
}

func inProgress(items []Item) []Item {
	out := []Item{}
	for _, it := range items {
		if it.Progress > 0 {
			out = append(out, it)
		}
	}
	return out
}
