package server

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
)

// 没有封面图片的视频，用 ffmpeg 从片子里截一帧当封面：跳到大约五分之一处（片头多半是黑屏和字幕），
// 截一张最宽 720 像素的 jpg，存在转换目录里，以后直接用。ffmpeg 跳着读，只取那一小段，不用读完整个文件。
// 一个首页可能一下子要好几张，同时最多截两张；离开页面时取消排队，已经开始截的继续做完，供下次使用。

func (r *remuxer) framePath(id string) string { return filepath.Join(r.o.Dir, id+".cover.jpg") }

// frame 返回一个视频截出来的封面；还没截时先截。截不出来时返回 errNoCover。
func (r *remuxer) frame(ctx context.Context, c *lumibox.Client, file, id string) (string, error) {
	p := r.framePath(id)
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	r.mu.Lock()
	ch := r.frameJobs[id]
	r.mu.Unlock()
	if ch == nil {
		select {
		case r.frameSlot <- struct{}{}:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if err := ctx.Err(); err != nil {
			<-r.frameSlot
			return "", err
		}
		// 等名额时同一张图可能已有人在截，或者已经截好。
		r.mu.Lock()
		if ch = r.frameJobs[id]; ch != nil {
			<-r.frameSlot
		} else {
			ch = make(chan struct{})
			r.frameJobs[id] = ch
			go func() {
				if _, err := os.Stat(p); err != nil {
					r.grab(c, file, p)
				}
				r.mu.Lock()
				delete(r.frameJobs, id)
				close(ch)
				r.mu.Unlock()
				<-r.frameSlot
			}()
		}
		r.mu.Unlock()
	}
	select {
	case <-ch:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if _, err := os.Stat(p); err != nil {
		return "", errNoCover
	}
	return p, nil
}

func (r *remuxer) grab(c *lumibox.Client, file, out string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	in, done := r.ticket(remuxSource{c: c, file: file})
	defer done()
	p, err := r.probe(ctx, in)
	if err != nil {
		return
	}
	at := 0.0
	if d, err := strconv.ParseFloat(p.Format.Duration, 64); err == nil && d > 0 {
		at = min(d*0.2, 600)
	}
	args := append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-filter_threads", "1", "-ss", fmt.Sprintf("%.2f", at)}, ffInputLimits...)
	args = append(args, "-i", in, "-map", "0:v:0", "-frames:v", "1", "-vf", "scale='min(720,iw)':-2", "-q:v", "4", "-c:v", "mjpeg", "-threads:v", "1", "-f", "image2", out+".part")
	if exec.CommandContext(ctx, r.ffmpeg, args...).Run() != nil {
		os.Remove(out + ".part")
		return
	}
	if st, err := os.Stat(out + ".part"); err != nil || st.Size() == 0 {
		os.Remove(out + ".part")
		return
	}
	os.Rename(out+".part", out)
}

// frameCover 给库里一项视频截一帧封面：文件就截它自己，文件夹截里面按名字排第一的视频，最外层没有就看第一个季文件夹。
func (a *lb) frameCover(ctx context.Context, c *lumibox.Client, dir string, target lumibox.Entry) (string, error) {
	if episodeEntryName(target.Name) {
		return "", errNoCover // 没有整剧目录的散集，不逐集截帧生成封面。
	}
	file, e := path.Join(dir, target.Name), target
	if target.IsDir {
		inside, err := a.list(ctx, c, file)
		if err != nil {
			return "", err
		}
		if !slices.ContainsFunc(inside, playable) {
			season, list, err := a.firstEpisodes(ctx, c, file, inside)
			if err != nil {
				return "", err
			}
			file, inside = path.Join(file, season), list
		}
		var videos []lumibox.Entry
		for _, x := range inside {
			if playable(x) {
				videos = append(videos, x)
			}
		}
		if len(videos) == 0 {
			return "", errNoCover
		}
		sort.SliceStable(videos, func(i, j int) bool { return naturalLess(videos[i].Name, videos[j].Name) })
		file, e = path.Join(file, videos[0].Name), videos[0]
	} else if _, ext := splitExt(target.Name); !videoExt[ext] {
		return "", errNoCover
	}
	cfg := a.o.Store.Lumibox()
	id := jobID(fmt.Sprintf("frame\x00%s\x00%s\x00%d\x00%d", cfg.Connection, file, e.Size, e.Mtime))
	p, err := a.rx.frame(ctx, c, file, id)
	if err != nil {
		return "", err
	}
	a.linkMu.Lock()
	defer a.linkMu.Unlock()
	if !a.currentConnection(c, cfg.Connection) || a.removedMedia(dir, target.Name, "") || a.removedMedia(path.Dir(file), path.Base(file), "") {
		return "", errNoCover
	}
	if _, err := os.Stat(a.rx.ownerPath(id)); err != nil {
		a.rx.recordOwner(id, cfg.Connection, file)
	}
	return p, nil
}
