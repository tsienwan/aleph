package server

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsienwan/aleph/internal/kindle"
)

// 图片名必须写明卷或话。数字目录可用作分组，纯数字图片名只代表页码。
const chapterNumber = `[0-9０-９零〇一二两兩三四五六七八九十百千]{1,8}`

var (
	comicUnit   = regexp.MustCompile(`(?i)(第\s*` + chapterNumber + `(?:[.．][0-9０-９])?\s*[话話章回卷巻])|(?:^|[^a-z])((?:chapter|ch|volume|vol)[ ._#-]*[0-9０-９]{1,6}(?:\.[0-9０-９])?)(?:[^a-z0-9０-９]|$)`)
	comicFolder = regexp.MustCompile(`^(?:[0-9０-９]{1,6}|[卷巻]\s*` + chapterNumber + `|` + chapterNumber + `[话話章回卷巻])$`)
)

// namedChapters 沿用阅读器已经排好的页序。只保留同级至少两个不同分组，
// 跳过包裹整本书的目录。相同的章节来回交错时，无法确定边界，放弃这一级。
func namedChapters(names []string) []kindle.Chapter {
	type group struct {
		last  string
		count int
		mixed bool
	}
	type mark struct {
		kindle.Chapter
		parent *mark
		group  *group
	}
	var marks []*mark
	seen := map[string]*mark{}
	groups := map[string]*group{}
	budget := 8 << 20
	for i, raw := range names {
		budget -= len(raw)
		if budget < 0 || i >= 65536 {
			return nil
		}
		if len(raw) > 2048 || !utf8.ValidString(raw) || strings.ContainsAny(raw, "<>") || strings.Contains(raw, "://") ||
			strings.IndexFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
			continue
		}
		name := strings.ReplaceAll(raw, `\`, "/")
		if strings.Count(name, "/") > 16 || strings.HasPrefix(name, "/") || strings.Contains("/"+name, "/.") || strings.Contains(name, "//") {
			continue
		}
		var parent *mark
		prefix := ""
		for {
			part, rest, dir := strings.Cut(name, "/")
			name = rest
			title := strings.TrimSpace(part)
			groupID := prefix
			if dir {
				prefix += part + "/"
				if len(title) > 512 || (!comicFolder.MatchString(title) && !comicUnit.MatchString(title)) {
					continue
				}
			} else {
				stem, _ := splitExt(part)
				m := comicUnit.FindStringSubmatch(stem)
				if m == nil {
					break
				}
				title = m[1] + m[2] // 只取明确的标记，避免把书名、页码和发行信息带进目录
				groupID += "\x00"
			}
			g := groups[groupID]
			if g == nil {
				g = &group{}
				groups[groupID] = g
			}
			key := groupID + "\x00" + title
			m := seen[key]
			if m == nil {
				if len(marks) >= 4096 {
					return nil
				}
				m = &mark{Chapter: kindle.Chapter{Title: title, Page: i + 1}, parent: parent, group: g}
				marks = append(marks, m)
				seen[key] = m
				g.count++
			} else if g.last != title {
				g.mixed = true
			}
			g.last = title
			parent = m
			if !dir {
				break
			}
		}
	}
	var out []kindle.Chapter
	for _, m := range marks {
		if m.group.count < 2 || m.group.mixed {
			continue
		}
		for p := m.parent; p != nil; p = p.parent {
			if p.group.count > 1 && !p.group.mixed {
				m.Depth++
			}
		}
		out = append(out, m.Chapter)
	}
	return out
}
