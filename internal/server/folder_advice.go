package server

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 动漫是保存偏好，命名仍按照电影、剧集的规则。漫画和小说以解析器结果为准。
// “异国漫游”“夏日漫步”里也有“国漫”“日漫”，只认单独标出来的类别。
var animeTag = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:anime|animation|ova|oad)(?:$|[^a-z0-9])|动漫|動漫|动画|動畫|番剧|番劇|新番|アニメ|애니메이션|(?:^|[^\pL\pN])(?:国漫|國漫|日漫)(?:$|[^\pL\pN])`)

func saveKind(g names.Guess, title string, cats []int) string {
	if g.Doubt(names.DoubtKind) {
		return ""
	}
	switch g.Kind {
	case names.Movie, names.Series:
		if slices.Contains(cats, 5070) || animeTag.MatchString(title) {
			return "anime"
		}
	case names.Comic, names.Novel:
	default:
		return ""
	}
	return string(g.Kind)
}

var destinationNames = map[string]string{
	"movie": "电影", "series": "剧集", "anime": "动漫", "comic": "漫画", "novel": "小说",
}

func folderKind(dir string) string {
	switch strings.ToLower(strings.TrimSpace(path.Base(dir))) {
	case "电影", "電影", "影片", "movie", "movies", "film", "films", "映画", "영화", "filme":
		return "movie"
	case "剧", "劇", "剧集", "劇集", "电视剧", "電視劇", "tv", "tv shows", "tv series", "shows", "series", "séries", "serien", "ドラマ", "드라마":
		return "series"
	case "动漫", "動漫", "动画", "動畫", "番剧", "番劇", "新番", "日漫", "国漫", "國漫", "anime", "animation", "アニメ", "애니메이션":
		return "anime"
	case "漫画", "漫畫", "comic", "comics", "manga", "マンガ", "만화", "bd":
		return "comic"
	case "小说", "小說", "novel", "novels", "小説", "소설", "romans", "romane":
		return "novel"
	}
	return ""
}

// 只在当前允许展示的目录里选。相同优先级下多个候选不猜；不把其他已知类型的目录当作通用目录。
func recommendFolder(kind string, allowed []string, preferred map[string]string, libs store.Libraries) string {
	if destinationNames[kind] == "" {
		return ""
	}
	if d := preferred[kind]; d != "" && slices.Contains(allowed, d) {
		return d
	}
	best, score := "", 0
	for _, d := range allowed {
		if d == "" || d == "/" || cleanDir(d) != d {
			continue
		}
		category := folderKind(d)
		video, comic, novel := slices.Contains(libs.Video, d), slices.Contains(libs.Comic, d), slices.Contains(libs.Novel, d)
		matching := video
		if kind == "comic" {
			matching = comic
		} else if kind == "novel" {
			matching = novel
		}
		if (video || comic || novel) && !matching {
			continue
		}
		rank := 0
		switch {
		case category == kind:
			rank = 2
		case category == "" && matching:
			rank = 1
		default:
			continue
		}
		if rank > score {
			score, best = rank, d
		} else if rank == score && d != best {
			best = ""
		}
	}
	return best
}

// libraryRecommendations 只用于登录后在网页上直接搜索。每种类型只在对应媒体库内找，
// 不借用助手授权里的目录。整页共用一份，未识别或有多个同等候选时不指定。
func libraryRecommendations(libs store.Libraries) map[string]string {
	out := make(map[string]string, len(destinationNames))
	for kind := range destinationNames {
		dirs := libs.Video
		if kind == "comic" || kind == "novel" {
			dirs = libs.Of(kind)
		}
		if dst := recommendFolder(kind, dirs, nil, libs); dst != "" {
			out[kind] = dst
		}
	}
	return out
}

// 先在完整授权中判断是否有唯一推荐，再判断该路径能否交给助手。
// 隐去一条敏感路径不应让另一条目录成为新的推荐。
func safeRecommendation(kind string, g store.ResourceGrant, st store.State) string {
	d := recommendFolder(kind, g.Dirs, g.Preferred, st.Lumibox.Libraries)
	if !resourceDirAllowed(st.Lumibox, d) || len(displayFolders([]string{d}, st.Indexer.Key, st.Lumibox.Token)) == 0 {
		return ""
	}
	return d
}

func folderAdvice(kind string, g store.ResourceGrant, st store.State) string {
	label := destinationNames[kind]
	if label == "" {
		return " · 类型未确定，请选择目录"
	}
	if d := safeRecommendation(kind, g, st); d != "" {
		encoded, _ := json.Marshal(d)
		return " · " + label + " · 推荐目录 " + string(encoded)
	}
	return " · " + label + " · 请用户选择目录"
}
