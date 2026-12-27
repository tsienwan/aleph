package store

// Contact 是单个 Hermes 助手的主动沟通偏好。检查间隔以分钟计，免打扰使用用户保存的时区。
type Contact struct {
	Enabled    bool   `json:"enabled"`
	Interval   int    `json:"interval"`
	DailyLimit int    `json:"dailyLimit"`
	QuietStart string `json:"quietStart"`
	QuietEnd   string `json:"quietEnd"`
	Timezone   string `json:"timezone"`
	Followup   bool   `json:"followup"`
	Recommend  bool   `json:"recommend"`
	Chat       bool   `json:"chat"`
}

// Proactive 按实际路由、实例与助手身份绑定，不能只靠显示名或 profile。检查与计数随设置原子落盘。
type Proactive struct {
	Contact
	Host     string `json:"host,omitempty"` // 空为直连，非空为 Hostower 真名
	Profile  string `json:"profile,omitempty"`
	Target   string `json:"target"` // 对端签发的身份与本机连接路径的摘要，不含密钥
	Revision string `json:"revision"`
	Next     int64  `json:"next"`
	Day      string `json:"day,omitempty"`
	Sent     int    `json:"sent,omitempty"`
	Last     string `json:"last,omitempty"` // 上一条主动消息的摘要，避免重复
}
