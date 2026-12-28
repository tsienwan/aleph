package server

import (
	"path"
	"slices"
	"sort"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// BookLabels 只为书架比对提供导入时确认的书名和卷次，不改变原有标题、封面和续读入口。
type BookLabels struct {
	BookTitle   string   `json:"book_title,omitempty"`
	BookVolumes []string `json:"book_volumes,omitempty"`
}

type importedDirectory map[string]*store.ImportedBook

// 一次按目录和文件名索引导入记录，视频和未导入过的书架都不建立索引。
func indexImportedBooks(st *store.State, c *lumibox.Client, kind string) map[string]importedDirectory {
	cfg := st.Lumibox
	if kind != "comic" && kind != "novel" || len(st.BookImports.Files) == 0 || !c.Matches(cfg.URL, cfg.Token) {
		return nil
	}
	byDir := make(map[string]importedDirectory)
	for i := range st.BookImports.Files {
		f := &st.BookImports.Files[i]
		if f.Kind != kind || f.Size <= 0 || f.Mtime <= 0 || f.Title == "" ||
			!(importConnection{f.Drive, f.Source, f.Revision}).matches(*st) {
			continue
		}
		dir, name := path.Dir(f.Path), path.Base(f.Path)
		if !cfg.Libraries.Has(kind, dir) || !importPath(cfg, dir) || !validName(name) || path.Join(dir, name) != f.Path {
			continue
		}
		if byDir[dir] == nil {
			byDir[dir] = make(importedDirectory)
		}
		byDir[dir][name] = f // 同一文件重复导入时以最近一次确认的标签为准
	}
	return byDir
}

// 只认本次列出的相同文件版本，不为卷次提示额外下载书籍或遍历子目录。
// 合并多个格式和系列时，若各文件的书名互相矛盾，就不把卷号归给其中任何一本。
func (d importedDirectory) labels(entries []lumibox.Entry, g grouping) map[string]*BookLabels {
	if len(d) == 0 {
		return nil
	}
	aliases := make(map[string]string)
	for name, alts := range g.alts {
		for _, alt := range alts {
			if d[alt] != nil {
				aliases[alt] = name
			}
		}
	}
	out := make(map[string]*BookLabels)
	for _, e := range entries {
		f := d[e.Name]
		if f == nil || e.IsDir || f.Size != e.Size || f.Mtime != e.Mtime {
			continue
		}
		name := e.Name
		if series := g.series[name]; series != "" {
			name = series
		} else if alt := aliases[name]; alt != "" {
			name = alt
		}
		labels, seen := out[name]
		if !seen {
			labels = &BookLabels{BookTitle: f.Title}
			out[name] = labels
		}
		if labels == nil || labels.BookTitle != f.Title {
			out[name] = nil
			continue
		}
		if f.Volume != "" {
			labels.BookVolumes = append(labels.BookVolumes, f.Volume)
		}
	}
	for _, labels := range out {
		if labels != nil && len(labels.BookVolumes) > 1 {
			v := labels.BookVolumes
			sort.Slice(v, func(i, j int) bool { return naturalLess(v[i], v[j]) })
			labels.BookVolumes = slices.Compact(v)
		}
	}
	return out
}
