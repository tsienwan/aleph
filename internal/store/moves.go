package store

import (
	"cmp"
	"maps"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

// 改名以后跟着换的那几样，和两样还没做完的事：正在改的名字、交给 Lumibox 的下载要存成什么。后两样也放在 news.json 里。

// Move 是目录 Dir 里的 Old 改名成了 New。
type Move struct{ Dir, Old, New string }

// Visible 保留未指定连接的收藏在媒体页的显示。查重需要可靠来源，另外核对非空连接编号。
func (f Favorite) Visible(connection string) bool {
	return f.Connection == "" || f.Connection == connection
}

// under 报告 p 是不是 dir/name 本身或者在它里面，是的话返回换成新名字以后的路径。
func (m Move) under(p string) (string, bool) {
	from := path.Join(m.Dir, m.Old)
	if rest, ok := strings.CutPrefix(p+"/", from+"/"); ok {
		return path.Join(m.Dir, m.New, rest), true
	}
	return p, false
}

// Pair 是一对改名。From 可以带着里面的文件夹（“Season 01/旧名.mkv”），To 只是新名字，还在原来那一层。
type Pair struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Kept 是没改成的一个。Code 是 exists（新名字已经有了）或 failed，Detail 是 Lumibox 给的原因。
type Kept struct {
	Name   string `json:"name"`
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

// Rename 是从详情页发起的一次改名。改名由 Lumibox 在后台做，对象存储上要很久，所以记下来，重启以后接着等它的结果。
type Rename struct {
	Connection string `json:"connection,omitempty"` // 提交时的连接编号，重启后也要核对
	ID         string `json:"id"`
	URL        string `json:"url"` // 是哪个 Lumibox 的
	Kind       string `json:"kind"`
	Dir        string `json:"dir"`
	Old        string `json:"old"`
	New        string `json:"new"`
	Inside     []Pair `json:"inside,omitempty"` // 文件夹里面跟着改的
	Beside     []Pair `json:"beside,omitempty"` // 旁边跟着改的：同系列的“第几话”、字幕、封面
	// 所有者写的名字，改成以后资料里的也换成它
	Title  string `json:"title,omitempty"`
	Year   string `json:"year,omitempty"`
	Author string `json:"author,omitempty"`
	Task   int64  `json:"task"` // Lumibox 的任务编号；0 是交出去时没有回话
	// Created 是 Lumibox 说这个任务什么时候建的：清空任务以后编号会重用，只看编号会认错
	Created int64  `json:"created"`
	Started int64  `json:"started"`
	Ended   int64  `json:"ended,omitempty"`
	State   string `json:"state"` // running | done | partial | failed
	Kept    []Kept `json:"kept,omitempty"`
	Error   string `json:"error,omitempty"` // 失败的代码
	Detail  string `json:"detail,omitempty"`
}

// Plan 是一个交给 Lumibox 的下载要存成什么。Dst 是选的目录，Folder 是在它里面建的那一层，不建的时候是空的。
type Plan struct {
	// 仅用于向原网盘核对任务和原始路径，不是令牌。改名时保持初始的目标路径。
	ReceiptID  string `json:"receipt_id,omitempty"`
	ReceiptDst string `json:"receipt_dst,omitempty"`
	Connection string `json:"connection,omitempty"` // 同一地址换了令牌也不能沿用
	URL        string `json:"url"`                  // 提交时连接的 Lumibox。换了地址，即使编号和目录都一样也不动
	Retries    int    `json:"retries,omitempty"`    // Lumibox 已经重试了几次
	Watch      bool   `json:"watch,omitempty"`      // 取消或只存进了一部分，留意用户从 Lumibox 直接重试
	Created    int64  `json:"created"`              // Lumibox 说这个任务什么时候建的：编号会重用，要两样都对得上。0 是刚交出去、还没问到
	Dst        string `json:"dst"`
	Folder     string `json:"folder"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Author     string `json:"author,omitempty"` // 漫画、小说的作者
	Year       int    `json:"year,omitempty"`
	Season     *int   `json:"season,omitempty"` // 没有季是 nil，和第 0 季分得开
	SeasonTo   *int   `json:"season_to,omitempty"`
	Episode    *int   `json:"episode,omitempty"`
	EpisodeTo  *int   `json:"episode_to,omitempty"`
	Point      int    `json:"point,omitempty"`
	Source     string `json:"source,omitempty"`
	ID         string `json:"id,omitempty"`
	Lang       string `json:"lang,omitempty"`
	Agent      bool   `json:"agent,omitempty"`
	Tries      int    `json:"tries,omitempty"`
	Done       bool   `json:"done,omitempty"`  // 下完以后要做的都做了，或者不用做了
	Ready      bool   `json:"ready,omitempty"` // 下好了，文件夹里认得出是哪一集、哪一卷
}

// Path 是这个下载存到哪个文件夹。
func (p Plan) Path() string { return path.Join(p.Dst, p.Folder) }

const renamesKeep = 24 * time.Hour // 做完的改名留多久，给页面查结果

// PutRename 记下一次改名，或者更新它的进度。做完太久的顺手清掉。
func (n *News) PutRename(r Rename) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	old := time.Now().Add(-renamesKeep).Unix()
	next := slices.DeleteFunc(slices.Clone(n.s.Renames), func(x Rename) bool { return x.ID == r.ID || x.Ended > 0 && x.Ended < old })
	n.s.Renames = append(next, r)
	return n.save()
}

// DropRename 去掉一次改名：Lumibox 没收下，等于没有过。
func (n *News) DropRename(id string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.s.Renames = slices.DeleteFunc(slices.Clone(n.s.Renames), func(x Rename) bool { return x.ID == id })
	return n.save()
}

// Renames 返回记着的改名，先发起的在前。
func (n *News) Renames() []Rename {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.s.Renames)
}

// SetPlan 记下（或更新）一个下载任务的计划，只留最新的那些。
func (n *News) SetPlan(task int64, p Plan) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.setPlan(task, p)
	return n.save()
}

func (n *News) setPlan(task int64, p Plan) {
	n.s.Plans[strconv.FormatInt(task, 10)] = p
	at := func(p Plan) int64 { // 还没问到什么时候建的，是刚交出去的
		if p.Created == 0 {
			return math.MaxInt64
		}
		return p.Created
	}
	keepNewest(n.s.Plans, func(a, b Plan) int { return cmp.Compare(at(a), at(b)) })
}

// UpdatePlan 只改刚才读到的那份。等网络时可能发生了改名、重试或删除，旧结果不能盖过新计划。
func (n *News) UpdatePlan(task int64, was, next Plan) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	k := strconv.FormatInt(task, 10)
	if p, ok := n.s.Plans[k]; !ok || p != was {
		return nil
	}
	if next != was {
		n.s.Plans[k] = next
		return n.save()
	}
	return nil
}

// DropPlan 去掉一个下载计划：新来的任务用了以前的编号，或者这个任务删掉了。
func (n *News) DropPlan(tasks ...int64) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	was := len(n.s.Plans)
	for _, id := range tasks {
		delete(n.s.Plans, strconv.FormatInt(id, 10))
	}
	if len(n.s.Plans) == was {
		return nil
	}
	return n.save()
}

// Plans 返回记着的下载计划，键是 Lumibox 的任务编号。
func (n *News) Plans() map[string]Plan {
	n.mu.Lock()
	defer n.mu.Unlock()
	return maps.Clone(n.s.Plans)
}

// Renamed 在改名以后把追更记录、没看的更新、下载计划换到新名字上，一次写盘。
// 改的是里面的某一集时追更不用管：总数没变，不会提醒。
func (n *News) Renamed(connection string, moves ...Move) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	hit := false
	for _, m := range moves {
		for _, kind := range []string{"video", "comic", "novel"} {
			if ids, ok := n.s.Known[followKey(kind, m.Dir, m.Old)]; ok {
				delete(n.s.Known, followKey(kind, m.Dir, m.Old))
				n.s.Known[followKey(kind, m.Dir, m.New)] = ids
				hit = true
			}
		}
		for i := range n.s.Updates {
			if u := &n.s.Updates[i]; u.Dir == m.Dir && u.Name == m.Old {
				u.Name, hit = m.New, true
			}
		}
		for k, p := range n.s.Plans {
			if p.Connection != connection {
				continue
			}
			was := p
			if p.Folder == m.Old && p.Dst == m.Dir {
				p.Folder = m.New
			} else {
				p.Dst, _ = m.under(p.Dst)
			}
			if p != was {
				n.s.Plans[k], hit = p, true
			}
		}
	}
	if !hit {
		return nil
	}
	return n.save()
}

// Renamed 在改名以后把作品（和它里面的东西）的进度、收藏、书签、播放微调换到新名字上，一次写盘：几百集一起改也只写一次。
// 让 Agent 存到的目录也跟着换：不然它存到旧名字那里，以后别的文件夹叫了那个名字，它就能存进去了。
func (s *Store) Renamed(moves ...Move) error {
	return s.Update(func(st *State) {
		for _, m := range moves {
			fix := renamer(m)
			st.BookImports.renameFiles(st.Lumibox.Connection, m)
			for key, title := range st.BookImports.ComicTitles {
				if next, ok := m.under(key); ok {
					delete(st.BookImports.ComicTitles, key)
					st.BookImports.ComicTitles[next] = title
				}
			}
			st.Progress = moved(st.Progress, func(p *Progress) bool { return fix(&p.Dir, &p.Name, &p.Part) },
				func(p Progress) [4]string { return [4]string{p.Kind, p.Dir, p.Name, p.Part} })
			st.Favorites = moved(st.Favorites, func(f *Favorite) bool { return f.Visible(st.Lumibox.Connection) && fix(&f.Dir, &f.Name, nil) },
				func(f Favorite) [4]string { return [4]string{f.Kind, f.Dir, f.Name, f.Connection} })
			st.Tweaks = moved(st.Tweaks, func(t *Tweak) bool { return fix(&t.Dir, &t.Name, nil) },
				func(t Tweak) [4]string { return [4]string{t.Dir, t.Name} })
			for i := range st.Bookmarks {
				b := &st.Bookmarks[i]
				fix(&b.Dir, &b.Name, &b.Part)
			}
			moveDirs := func(dirs []string, preferred map[string]string) {
				for i, d := range dirs {
					dirs[i], _ = m.under(d)
				}
				for kind, d := range preferred {
					preferred[kind], _ = m.under(d)
				}
			}
			moveDirs(st.AgentRes.Dirs, st.AgentRes.Preferred)
			for _, g := range st.AgentRes.Grants {
				moveDirs(g.Dirs, g.Preferred)
			}
		}
	})
}

// 同一文件可由多个来源分别确认。保留各自的卷次、版本和登记顺序，不把目标旧记录算到新书上。
func (b *BookImports) renameFiles(drive string, m Move) {
	if drive == "" || m.Old == m.New || len(b.Files) == 0 {
		return
	}
	from, to := path.Join(m.Dir, m.Old), path.Join(m.Dir, m.New)
	under := func(p, base string) bool {
		tail, ok := strings.CutPrefix(p, base)
		return ok && (tail == "" || tail[0] == '/')
	}
	// 后台改名任务在重启后可能再次核对。旧路径已没有记录时，不清除上次迁移的结果。
	if !slices.ContainsFunc(b.Files, func(f ImportedBook) bool {
		return f.Drive == drive && (under(f.Path, from) || under(f.Original, from))
	}) {
		return
	}
	b.Files = slices.DeleteFunc(b.Files, func(f ImportedBook) bool {
		return f.Drive == drive && under(f.Path, to)
	})
	for i := range b.Files {
		f := &b.Files[i]
		if f.Drive != drive {
			continue
		}
		if under(f.Path, from) {
			f.Path = to + f.Path[len(from):]
		}
		// 收件箱也按原件路径和版本查重。原件被换掉时，只撤销这条线索，不删已入库的记录。
		if under(f.Original, from) {
			f.Original = to + f.Original[len(from):]
		} else if under(f.Original, to) {
			f.Original, f.Modified = "", 0
		}
	}
}

// moved 用 fix 把 list 里的每一条换到新名字上。换过去的位置上要是还留着早就删掉的那部的记录，去掉它，留现在这部的。
func moved[T any](list []T, fix func(*T) bool, key func(T) [4]string) []T {
	hit := map[[4]string]int{}
	for i := range list {
		if fix(&list[i]) {
			hit[key(list[i])] = i
		}
	}
	if len(hit) == 0 {
		return list
	}
	out := make([]T, 0, len(list))
	for i, v := range list {
		if at, ok := hit[key(v)]; !ok || at == i {
			out = append(out, v)
		}
	}
	return out
}

// SeriesMark 开头的编号指的是和作品并排放着的一项，不是它里面的（见 server/series.go）。
const SeriesMark = "^"

// renamer 返回一个函数：目录 at、名字 item（和里面的 part）指的是改了名的那个文件或文件夹时，就地换成新的，报告换了没有。
func renamer(m Move) func(at, item, part *string) bool {
	from := strings.TrimSuffix(m.Dir, "/") + "/" + m.Old
	return func(at, item, part *string) bool {
		switch {
		case *at == m.Dir && *item == m.Old:
			*item = m.New
		case part != nil && *part == SeriesMark+m.Old && *at == m.Dir:
			*part = SeriesMark + m.New // 并排放着、并进这部作品的那一话
		case part != nil && *part != "":
			// 改的是这一项里面的某一集，或者装着几集的文件夹
			base := strings.TrimSuffix(*at, "/") + "/" + *item + "/"
			full := base + *part
			if !strings.HasPrefix(from, base) || full != from && !strings.HasPrefix(full, from+"/") {
				return false
			}
			*part = strings.TrimSuffix(from[len(base):], m.Old) + m.New + full[len(from):]
		default:
			return false
		}
		return true
	}
}
