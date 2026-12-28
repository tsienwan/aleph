package server

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/lumibox"
)

func validFanartName(name string) bool {
	return validName(name) && !strings.HasPrefix(name, ".") && len(name) <= 255 &&
		utf8.ValidString(name) && strings.IndexFunc(name, unicode.IsControl) < 0
}

// fanartName 只在作品独占的目录内用固定文件名。散放电影的横图必须带完整片名。
func fanartName(e lumibox.Entry, ctype string) string {
	ext := imageExtOf[ctype]
	if ext == "" || !validFanartName(e.Name) {
		return ""
	}
	if e.IsDir {
		return "fanart." + ext
	}
	stem, x := splitExt(e.Name)
	name := stem + "-fanart." + ext
	if !videoExt[x] || !validFanartName(name) {
		return ""
	}
	return name
}

// fanartConflict 避免把横图当成另一部散片的封面，例如同时有“雾港.mkv”和“雾港-fanart.mkv”。
// 仅扩展名不同的同名视频在片库里合成一项，可以共用横图。
func fanartConflict(entries []lumibox.Entry, e lumibox.Entry) bool {
	if e.IsDir {
		return false
	}
	stem, _ := splitExt(e.Name)
	fanart, backdrop := stem+"-fanart", stem+"-backdrop"
	for _, other := range entries {
		s, ext := splitExt(other.Name)
		if other.IsDir {
			s = other.Name
		} else if !videoExt[ext] && !comicExt[ext] && !novelExt[ext] {
			continue
		}
		if strings.EqualFold(s, stem) {
			if other.IsDir || videoExt[ext] && s != stem {
				return true
			}
			continue
		}
		if strings.EqualFold(s, fanart) || strings.EqualFold(s, backdrop) {
			return true
		}
	}
	return false
}

// fanartRank 固定名字只在文件夹内有效。散片不能借用公共目录的 fanart.jpg。
func fanartRank(e, image lumibox.Entry) int {
	stem, ext := splitExt(image.Name)
	if image.IsDir || !imageExt[ext] || !validFanartName(image.Name) {
		return 0
	}
	title := e.Name
	if !e.IsDir {
		title, _ = splitExt(title)
	}
	switch {
	case e.IsDir && strings.EqualFold(stem, "fanart"):
		return 4
	case e.IsDir && strings.EqualFold(stem, "backdrop"):
		return 3
	case strings.EqualFold(stem, title+"-fanart"):
		return 2
	case strings.EqualFold(stem, title+"-backdrop"):
		return 1
	}
	return 0
}

// findFanart 在实际存放横图的那一层查找，选择顺序不受网盘列目录的顺序影响。
func findFanart(entries []lumibox.Entry, e lumibox.Entry) (lumibox.Entry, bool) {
	_, ext := splitExt(e.Name)
	if !validFanartName(e.Name) || !e.IsDir && !videoExt[ext] || fanartConflict(entries, e) {
		return lumibox.Entry{}, false
	}
	var best lumibox.Entry
	rank := 0
	for _, entry := range entries {
		if r := fanartRank(e, entry); r > rank || r > 0 && r == rank && entry.Name < best.Name {
			best, rank = entry, r
		}
	}
	return best, rank > 0
}
