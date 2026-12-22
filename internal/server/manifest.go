package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"
)

// 装到桌面以后，长按（右键）图标出现的快捷入口。清单是浏览器自己来取的，拿不到页面里选的语言，
// 所以按浏览器的语言写；和通知的标题一样，这几个词直接写在这里。
var shortcutText = map[string][4]string{
	"zh":    {"和 Agent 新对话", "搜索", "继续看视频", "主机"},
	"zh-TW": {"和 Agent 新對話", "搜尋", "繼續看影片", "主機"},
	"en":    {"New Agent chat", "Search", "Continue watching", "Hosts"},
	"ja":    {"Agent と新しい会話", "検索", "動画の続き", "ホスト"},
	"ko":    {"Agent와 새 대화", "검색", "영상 이어 보기", "호스트"},
	"fr":    {"Nouvelle discussion", "Rechercher", "Reprendre une vidéo", "Hôtes"},
	"de":    {"Neuer Agent-Chat", "Suchen", "Weiterschauen", "Hosts"},
}

var shortcutURL = [4]string{"/agent?c=new", "/search", "/media?kind=video", "/hosts"}

// headerLang 从 Accept-Language 里挑第一种认得的语言，都不认得时用英文。
func headerLang(header string) string {
	for _, part := range strings.Split(header, ",") {
		tag, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		low := strings.ToLower(tag)
		if strings.HasPrefix(low, "zh") {
			if strings.Contains(low, "tw") || strings.Contains(low, "hk") || strings.Contains(low, "mo") || strings.Contains(low, "hant") {
				return "zh-TW"
			}
			return "zh"
		}
		if base, _, _ := strings.Cut(low, "-"); shortcutText[base] != [4]string{} {
			return base
		}
	}
	return "en"
}

// manifest 发应用清单，加上这种语言的快捷入口。hosts 是要不要带上“主机”。读不出来时返回 false，由调用方原样发送。
func manifest(w http.ResponseWriter, r *http.Request, root fs.FS, name string, hosts bool) bool {
	raw, err := fs.ReadFile(root, name)
	if err != nil {
		return false
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	lang := headerLang(r.Header.Get("Accept-Language"))
	var list []map[string]any
	for i, text := range shortcutText[lang] {
		if shortcutURL[i] == "/hosts" && !hosts {
			continue
		}
		list = append(list, map[string]any{
			"name": text, "url": shortcutURL[i],
			"icons": []map[string]string{{"src": "/icon-192.png", "sizes": "192x192", "type": "image/png"}},
		})
	}
	m["shortcuts"] = list
	out, err := json.Marshal(m)
	if err != nil {
		return false
	}
	w.Header().Set("Content-Type", preTypes[".webmanifest"])
	w.Header().Set("Vary", "Accept-Language, Cookie")
	w.Write(out)
	return true
}
