package server

import (
	"log"
	"path"
	"strings"

	"github.com/tsienwan/aleph/internal/memory"
	"github.com/tsienwan/aleph/internal/store"
)

func within(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

// renamed 在改名以后把所有按名字记着的东西换到新名字上：进度、收藏、书签、片头片尾、资料和封面、足迹、追更、下载计划、小葵的记忆。
// 详情页和文件页的改名都走这里。调用者持有 linkMu，并已核实 cfg 是执行此次改名的连接。
func (a *lb) renamed(cfg store.Lumibox, moves []store.Move) {
	a.cache.reset()
	if len(moves) == 0 {
		return
	}
	if err := a.o.Store.Renamed(moves...); err != nil {
		log.Printf("改名后更新进度和收藏：%v", err)
	}
	for _, m := range moves {
		if a.o.Infos != nil {
			if err := a.o.Infos.Renamed(m.Dir, m.Old, m.New); err != nil {
				log.Printf("改名后更新封面和简介：%v", err)
			}
		}
		if a.foot != nil && a.foot.h != nil {
			if err := a.foot.h.Renamed(m.Dir, m.Old, m.New); err != nil {
				log.Printf("改名后更新足迹：%v", err)
			}
		}
	}
	if a.news != nil {
		if err := a.news.Renamed(cfg.Connection, moves...); err != nil {
			log.Printf("改名后更新追更记录：%v", err)
		}
	}
	if a.onRename != nil {
		if err := a.onRename(workMoves(cfg.Libraries, moves)); err != nil {
			log.Printf("改名后更新小葵的记忆：%v", err)
		}
	}
}

// workMoves 把改名换算成小葵那边的编号：她只记着作品位置算出来的编号（见 workKey），看不出是哪个目录。
func workMoves(l store.Libraries, moves []store.Move) []memory.Moved {
	var out []memory.Moved
	for _, m := range moves {
		for _, kind := range []string{"video", "comic", "novel"} {
			for _, lib := range l.Of(kind) {
				if lib == m.Dir {
					out = append(out, memory.Moved{Work: workKey(kind, lib, m.Old), ToWork: workKey(kind, lib, m.New)})
					// 也可能是并进系列的一话：是哪个系列的不知道，名字的每一段开头都算一个
					for i := range m.Old {
						if i > 0 {
							out = append(out, memory.Moved{Work: workKey(kind, lib, m.Old[:i]), Part: seriesMark + m.Old, ToPart: seriesMark + m.New})
						}
					}
				} else if within(m.Dir, lib) {
					rel := strings.TrimPrefix(strings.TrimPrefix(m.Dir, strings.TrimSuffix(lib, "/")), "/")
					name, at, _ := strings.Cut(rel, "/")
					out = append(out, memory.Moved{Work: workKey(kind, lib, name), Part: path.Join(at, m.Old), ToPart: path.Join(at, m.New)})
				}
			}
		}
	}
	return out
}
