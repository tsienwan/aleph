package store

import (
	"errors"
	"maps"
	"path"
	"slices"
	"strings"
)

// MediaPaths 是同一条网盘连接下的完整路径。按路径段匹配，删“第1卷”不会碰到“第10卷”。
type MediaPaths map[string]bool

func (p MediaPaths) Covers(file string) bool {
	for file != "" && file != "." && file != "/" {
		if p[file] {
			return true
		}
		file = path.Dir(file)
	}
	return false
}

// MediaPart 还原文件所在的位置。并排收录的一话与系列目录同级，季目录在作品内部。
func MediaPart(dir, name, part string) string {
	if sibling, ok := strings.CutPrefix(part, SeriesMark); ok {
		return path.Join(dir, sibling)
	}
	return path.Join(dir, name, part)
}

func (p MediaPaths) Matches(dir, name, part string) bool {
	return p.Covers(path.Join(dir, name)) || part != "" && p.Covers(MediaPart(dir, name, part))
}

// 只取媒体路径，不复制聊天、账户等与目录核对无关的设置。
func (s *Store) MediaFiles(connection string) MediaPaths {
	s.mu.RLock()
	defer s.mu.RUnlock()
	files := MediaPaths{}
	st := &s.s
	if st.Lumibox.Connection != connection {
		return files
	}
	add := func(dir, name, part string) {
		files[path.Join(dir, name)] = true
		if part != "" {
			files[MediaPart(dir, name, part)] = true
		}
	}
	for _, x := range st.Progress {
		add(x.Dir, x.Name, x.Part)
	}
	for _, x := range st.Bookmarks {
		add(x.Dir, x.Name, x.Part)
	}
	for _, x := range st.Favorites {
		if x.Visible(connection) {
			add(x.Dir, x.Name, "")
		}
	}
	for _, x := range st.Tweaks {
		add(x.Dir, x.Name, "")
	}
	for file := range st.BookImports.ComicTitles {
		files[file] = true
	}
	for _, x := range st.BookImports.Files {
		if x.Drive == connection {
			files[x.Path] = true
		}
	}
	for _, x := range st.BookImports.Positions {
		if x.Drive == connection {
			add(x.Position.Dir, x.Position.Name, x.Position.Part)
		}
	}
	return files
}

// ForgetMedia 将进度、收藏和导入记录在一次设置写入中清理。保留目录、收件箱、订阅和其他连接。
func (s *Store) ForgetMedia(connection string, gone MediaPaths) error {
	unchanged := errors.New("没有对应的媒体记录")
	err := s.UpdateChecked(func(st *State) error {
		if st.Lumibox.Connection != connection {
			return unchanged
		}
		b := &st.BookImports
		size := func() int {
			return len(st.Progress) + len(st.Bookmarks) + len(st.Favorites) + len(st.Tweaks) + len(b.ComicTitles) + len(b.Files) + len(b.Positions)
		}
		before := size()
		match := func(x Progress) bool { return gone.Matches(x.Dir, x.Name, x.Part) }
		st.Progress = slices.DeleteFunc(st.Progress, match)
		st.Bookmarks = slices.DeleteFunc(st.Bookmarks, func(x Bookmark) bool { return gone.Matches(x.Dir, x.Name, x.Part) })
		st.Favorites = slices.DeleteFunc(st.Favorites, func(x Favorite) bool {
			return x.Visible(connection) && gone.Matches(x.Dir, x.Name, "")
		})
		st.Tweaks = slices.DeleteFunc(st.Tweaks, func(x Tweak) bool { return gone.Matches(x.Dir, x.Name, "") })
		maps.DeleteFunc(b.ComicTitles, func(file, _ string) bool { return gone.Covers(file) })
		b.Files = slices.DeleteFunc(b.Files, func(x ImportedBook) bool { return x.Drive == connection && gone.Covers(x.Path) })
		b.Positions = slices.DeleteFunc(b.Positions, func(x BookPosition) bool { return x.Drive == connection && match(x.Position) })
		if size() == before {
			return unchanged
		}
		return nil
	})
	if err == unchanged {
		return nil
	}
	return err
}

// 清掉作品对封面和人物的引用，共用图片由 Sweep 统一判断能否回收。
func (s *Infos) ForgetMedia(connection string, gone MediaPaths) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.m)
	maps.DeleteFunc(next, func(_ string, x Info) bool {
		return (x.Connection == "" || x.Connection == connection) && gone.Matches(x.Dir, x.Name, "")
	})
	if len(next) == len(s.m) {
		return nil
	}
	return s.commit(next, nil)
}

// 每日总时长不含作品信息。删掉单集时也不影响系列其余部分的足迹。
func (h *History) ForgetMedia(gone MediaPaths) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	before := len(h.s.Works)
	h.s.Works = slices.DeleteFunc(h.s.Works, func(x Seen) bool { return gone.Matches(x.Dir, x.Name, "") })
	if len(h.s.Works) == before {
		return nil
	}
	return h.save()
}

// ForgetMedia 只移除相应作品和集数的更新提醒，下载任务和授权记录独立保留。
func (n *News) ForgetMedia(gone MediaPaths) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	before := len(n.s.Updates)
	n.s.Updates = slices.DeleteFunc(n.s.Updates, func(x Update) bool { return gone.Matches(x.Dir, x.Name, x.Part) })
	changed := len(n.s.Updates) != before
	for key, parts := range n.s.Known {
		_, dir, name := splitKey(key)
		if gone.Matches(dir, name, "") {
			delete(n.s.Known, key)
			changed = true
			continue
		}
		kept := slices.DeleteFunc(parts, func(part string) bool { return gone.Covers(MediaPart(dir, name, part)) })
		if len(kept) != len(parts) {
			n.s.Known[key] = kept
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return n.save()
}
