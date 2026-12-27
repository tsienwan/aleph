package server

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 只看当前所有者发出的原文。宽松识别仅能预填卡片，免确认须整句命中，
// 不能从例子、否定句、引用、助手回复或工具输出推断长期下载意愿。
var (
	followTitle     = regexp.MustCompile(`《([^《》]{1,100})》`)
	followBare      = regexp.MustCompile(`(?:追更|订阅|追番|追剧)\s*([^，,。！!?？《》]{1,100})`)
	followFolder    = regexp.MustCompile(`(?:下载到|保存到|存到|放到|下到|保存至|下载至)\s*([^，,。！!?？、;；]+)`)
	followSeason    = regexp.MustCompile(`第\s*([1-9][0-9]?)\s*季`)
	followStart     = regexp.MustCompile(`从\s*第?\s*([1-9][0-9]{0,4})\s*[话集]`)
	followFrequency = regexp.MustCompile(`每\s*(6|12|24|72)\s*小时`)
	followPixels    = regexp.MustCompile(`(?i)(4K|2160p|1080p|720p)`)
	followEnglish   = regexp.MustCompile(`(?i)^(?:please )?(?:follow|subscribe to)\s*《([^《》]+)》(?:,?\s*automatically download new episodes to ([^,.!?]+))?[.!]?$`)
	followExplicit  = regexp.MustCompile(`^(?:请)?(?:帮我|给我|为我)?(?:追更|订阅|追番|追剧)\s*《[^《》]+》\s*(?:年番|第\s*[1-9][0-9]?\s*季)?\s*[，,]?\s*(?:有新(?:的)?(?:一)?集(?:就)?|有更新(?:就)?|更新后)?自动(?:下载|保存)到\s*[\p{L}\p{N}._ /-]+(?:目录|文件夹)\s*[。！!]?$`)
)

type followIntent struct {
	action, title, folder, keyword            string
	season, from, quality, interval           int
	auto, manual, annual, explicit, delegated bool
	grants                                    map[string]string
	permits                                   map[string]string
}

func parseFollowIntent(text string) *followIntent {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > 300 || strings.IndexFunc(text, unicode.IsControl) >= 0 ||
		unsafeFolder.MatchString(text) || strings.Count(text, "《") > 1 || strings.Contains(text, "不要") || strings.Contains(text, "不用") ||
		strings.Contains(text, "示例") || strings.Contains(text, "比如") || strings.Contains(text, "假如") {
		return nil
	}
	cmd := &followIntent{}
	if m := followEnglish.FindStringSubmatch(text); m != nil && names.Key(m[1]) != "" {
		return &followIntent{action: "create", title: strings.TrimSpace(m[1]), folder: strings.TrimSpace(m[2]), auto: m[2] != ""}
	}
	rest := text
	if m := followTitle.FindStringSubmatch(text); m != nil {
		cmd.title = strings.TrimSpace(m[1])
		rest = strings.Replace(text, m[0], "", 1)
	} else if m := followBare.FindStringSubmatch(text); m != nil {
		cmd.title = strings.TrimSpace(strings.TrimSuffix(strings.Split(m[1], "年番")[0], "的订阅"))
	}
	// 目录名本身可能含有季数、分辨率、检查间隔等字样，不参与指令解释。
	if m := followFolder.FindStringSubmatch(rest); m != nil {
		cmd.folder = strings.TrimSpace(m[1])
		rest = strings.Replace(rest, m[0], strings.TrimSuffix(m[0], m[1]), 1)
	}
	contains := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(rest, p) })
	}
	switch {
	case contains("取消订阅", "取消追更", "取消追番", "退订", "停止追更", "删除订阅", "不追了"):
		cmd.action = "delete"
	case contains("暂停追更", "暂停订阅", "暂停追番", "暂停更新"):
		cmd.action = "pause"
	case contains("恢复订阅", "恢复追更", "继续追更", "继续追番"):
		cmd.action = "resume"
	case contains("改成", "改到", "改为", "修改订阅", "调整订阅", "改一下", "补齐", "补集"):
		cmd.action = "edit"
	case contains("追到", "更新到", "订阅列表", "订阅了", "在追哪些", "在追什么", "查看订阅", "追更进度"):
		cmd.action = "status"
	case contains("追更", "订阅", "追番", "追剧"):
		cmd.action = "create"
	default:
		return nil
	}
	if cmd.action == "status" && !strings.Contains(text, "《") && contains("订阅列表", "在追哪些", "在追什么", "查看订阅") {
		cmd.title = ""
	}
	if names.Key(cmd.title) == "" && !(cmd.action == "status" && contains("订阅列表", "在追哪些", "在追什么", "查看订阅")) {
		return nil
	}
	number := func(re *regexp.Regexp) int {
		if m := re.FindStringSubmatch(rest); m != nil {
			v, _ := strconv.Atoi(m[1])
			return v
		}
		return 0
	}
	cmd.season, cmd.from, cmd.interval = number(followSeason), number(followStart), number(followFrequency)
	cmd.annual = contains("年番", "连续集数") && cmd.season <= 1
	if q := strings.ToLower(followPixels.FindString(rest)); q != "" {
		cmd.quality = map[string]int{"4k": 2160, "2160p": 2160, "1080p": 1080, "720p": 720}[q]
	}
	if contains("中文字幕") {
		cmd.keyword = "中文"
	}
	cmd.manual = contains("不自动", "只提醒", "改成提醒", "改为提醒")
	cmd.auto = contains("自动下载", "自动保存", "自动下到") && !cmd.manual
	cmd.delegated = contains("委派", "转交", "交给", "让", "请找", "@")
	cmd.explicit = cmd.action == "create" && cmd.auto && !cmd.delegated && cmd.folder != "" && followExplicit.MatchString(text)
	return cmd
}

func (s *followService) intent(st store.State, text string) *followIntent {
	if s == nil {
		return nil
	}
	cmd := parseFollowIntent(text)
	if cmd == nil {
		return nil
	}
	cmd.grants = map[string]string{}
	cmd.permits = map[string]string{}
	for _, grant := range st.AgentRes.Grants {
		g, key := s.scope(st, grant.ID)
		if key != "" {
			cmd.grants[g.ID] = key
			if cmd.explicit {
				cmd.permits[g.ID] = chatPermit(st, g, key)
			}
		}
	}
	if len(cmd.grants) == 0 {
		return nil
	}
	return cmd
}

func followDestination(dirs []string, folder string) string {
	// “目录”或“文件夹”也可能是名字的一部分。只尝试去掉一个后缀；
	// 原文和去后缀各能匹配不同授权时，不替用户选。
	short := folder
	for _, suffix := range []string{"目录", "文件夹"} {
		if name, ok := strings.CutSuffix(folder, suffix); ok {
			short = strings.TrimSpace(name)
			break
		}
	}
	var dest string
	for _, d := range dirs {
		if d == "/" || folder != "" && d != folder && path.Base(d) != folder && d != short && path.Base(d) != short {
			continue
		}
		if dest != "" {
			return ""
		}
		dest = d
	}
	return dest
}
