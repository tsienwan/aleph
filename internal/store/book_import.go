package store

import (
	"maps"
	"path"
	"slices"
)

// BookImports 只记录当前网盘的导入结果、书架显示名和收件箱，不保存临时文件或下载地址。
type BookImports struct {
	ComicTitles map[string]string    `json:"comic_titles,omitempty"` // 以网盘内的完整路径区分同名书。
	Inboxes     map[string]BookInbox `json:"inboxes,omitempty"`
	Files       []ImportedBook       `json:"files,omitempty"`
	Positions   []BookPosition       `json:"positions,omitempty"`
}

// BookPosition 保留已被其他版本替代的同名文件的阅读位置。换回原版时只认相同摘要。
type BookPosition struct {
	Drive    string   `json:"drive"`
	Digest   string   `json:"digest"`
	Position Progress `json:"position"`
}

type BookInbox struct {
	Drive    string `json:"drive"`
	Revision string `json:"revision,omitempty"`
	Dir      string `json:"dir"`
}

type ImportedBook struct {
	Drive    string `json:"drive"`
	Source   string `json:"source,omitempty"`
	Revision string `json:"revision,omitempty"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Volume   string `json:"volume,omitempty"`
	Path     string `json:"path"`
	Digest   string `json:"digest"`
	Size     int64  `json:"size"`
	Mtime    int64  `json:"mtime,omitempty"`
	Original string `json:"original,omitempty"`
	Modified int64  `json:"modified,omitempty"`
}

func (b BookImports) clone() BookImports {
	b.ComicTitles = maps.Clone(b.ComicTitles)
	b.Inboxes = maps.Clone(b.Inboxes)
	b.Files = slices.Clone(b.Files)
	b.Positions = slices.Clone(b.Positions)
	return b
}

// ComicTitle 只查当前书架上的一项，不为每张卡片复制整个配置。
func (s *Store) ComicTitle(dir, name string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.s.BookImports.ComicTitles) == 0 || !s.s.Lumibox.Libraries.Has("comic", dir) {
		return ""
	}
	return s.s.BookImports.ComicTitles[path.Join(dir, name)]
}

// Forget 更换图书来源时一并撤销这个来源的目录选择，不修改网盘上的任何文件。
func (b *BookImports) Forget(source string) {
	delete(b.Inboxes, source)
	b.Files = slices.DeleteFunc(b.Files, func(f ImportedBook) bool { return f.Source == source })
}

// RememberBook 每条记录只是去重线索，复用文件前仍须在网盘中核实。
func (st *State) RememberBook(f ImportedBook) {
	b := &st.BookImports
	for _, old := range slices.Backward(b.Files) {
		if old.Drive != f.Drive || old.Path != f.Path {
			continue
		}
		if old.Digest != f.Digest {
			st.switchBookPosition(old, f)
		}
		break
	}
	b.Files = slices.DeleteFunc(b.Files, func(old ImportedBook) bool {
		return old.Drive != f.Drive || old.Path == f.Path && (old.Source == f.Source || old.Digest != f.Digest)
	})
	const limit = 1024
	if len(b.Files) >= limit {
		b.Files = slices.Clone(b.Files[len(b.Files)-limit+1:])
	}
	b.Files = append(b.Files, f)
}

func (st *State) switchBookPosition(old, next ImportedBook) {
	// 同一路径已换成另一份内容，手动书名也不能沿用到新书。
	delete(st.BookImports.ComicTitles, next.Path)
	matches := func(p Progress) bool {
		return (p.Kind == "comic" || p.Kind == "novel") && p.Dir == path.Dir(next.Path) && p.Name == path.Base(next.Path)
	}
	archived := st.BookImports.Positions
	st.Progress = slices.DeleteFunc(st.Progress, func(p Progress) bool {
		if !matches(p) {
			return false
		}
		archived = append(archived, BookPosition{old.Drive, old.Digest, p})
		return true
	})
	archived = slices.DeleteFunc(archived, func(a BookPosition) bool {
		if a.Drive != next.Drive || a.Digest != next.Digest || !matches(a.Position) {
			return false
		}
		st.Progress = append(st.Progress, a.Position)
		return true
	})
	const limit = 128
	st.BookImports.Positions = archived[max(0, len(archived)-limit):]
}
