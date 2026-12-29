package server

import (
	"context"
	"io"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/publisher"
	"github.com/tsienwan/aleph/internal/store"
)

// 创作页可能开很久。选文件、看原图和最终取用都校验同一网盘连接，不让同名路径指向另一个网盘。
func creatorDriveID(l store.Lumibox) string {
	if l.URL == "" || l.Connection == "" {
		return ""
	}
	return jobID("creator\x00" + l.Connection)
}

func creatorDriveInfo(l store.Lumibox) any {
	id := creatorDriveID(l)
	if id == "" || hiddenPath(l, l.Root()) {
		return nil
	}
	return map[string]any{"id": id, "root": l.Root(), "read_only": l.ReadOnly}
}

func materialChanged(w http.ResponseWriter) {
	writeErr(w, 409, "material_changed", "网盘、目录或素材有变化，请重新选择。")
}

func creatorDirectory(l store.Lumibox, id, dir string) bool {
	return id != "" && id == creatorDriveID(l) && dir != "" && dir == cleanDir(dir) && within(dir, l.Root()) && !hiddenPath(l, dir)
}

type driveMaterial struct {
	Drive string `json:"drive"`
	Path  string `json:"path"`
	Mtime int64  `json:"mtime"`
}

func (ref driveMaterial) valid(l store.Lumibox, media publisher.Media) bool {
	_, ext := splitExt(path.Base(ref.Path))
	return creatorDirectory(l, ref.Drive, ref.Path) && validName(path.Base(ref.Path)) && rawTypes[ext] == media.Type && media.Type != ""
}

// 不采用选文件时的目录缓存。先向网盘确认当前版本及加密库授权，再流式读取；
// 下载或复制不经过 Agent，不给它暴露网盘路径和令牌。
func (a *lb) openMaterial(ctx context.Context, ref driveMaterial, size int64, rng string) (*http.Response, error) {
	l := a.o.Store.Lumibox()
	if !creatorDirectory(l, ref.Drive, ref.Path) || !validName(path.Base(ref.Path)) || size <= 0 {
		return nil, errMedia
	}
	cl := lumibox.New(l.URL, l.Token)
	dir := path.Dir(ref.Path)
	if err := a.acquire(ctx); err != nil {
		return nil, err
	}
	var list lumibox.Listing
	var err error
	// 短时间内的视频拖动会多次读分片。只有完整传输时要求网盘绕过索引缓存。
	if rng == "" {
		list, err = cl.RefreshListing(ctx, dir)
	} else {
		list, err = cl.Dir(ctx, dir)
	}
	a.release()
	if err != nil {
		return nil, err
	}
	now := a.o.Store.Lumibox()
	if !creatorDirectory(now, ref.Drive, ref.Path) || !cl.Matches(now.URL, now.Token) {
		return nil, errMedia
	}
	if err := a.checkListing(ctx, now, dir, list, false); err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(list.Items, func(e lumibox.Entry) bool {
		return !e.IsDir && e.Name == path.Base(ref.Path) && e.Mtime == ref.Mtime && e.Size == size
	}) {
		return nil, errMedia
	}
	res, err := cl.Download(ctx, ref.Path, rng, "")
	if err != nil {
		return nil, err
	}
	if rng == "" && (res.StatusCode != http.StatusOK || res.ContentLength >= 0 && res.ContentLength != size) {
		res.Body.Close()
		return nil, errMedia
	}
	return res, nil
}

// 网盘写入使用已有的上传/新建目录接口。带连接编号的创作请求不得借用“显示隐藏文件夹”的临时授权。
func (a *lb) writeClient(w http.ResponseWriter, r *http.Request, dir, name string) *lumibox.Client {
	if !r.URL.Query().Has("drive") {
		cl := a.client(w)
		if cl == nil || !a.fileAccess(w, r, cl, dir) {
			return nil
		}
		return cl
	}
	return a.creatorDestination(w, r, r.URL.Query().Get("drive"), dir, name)
}

func (a *lb) creatorDestination(w http.ResponseWriter, r *http.Request, id, dir, name string) *lumibox.Client {
	cfg := a.o.Store.Lumibox()
	if !creatorDirectory(cfg, id, dir) || cfg.ReadOnly || !validName(name) || len(name) > 255 || hiddenPath(cfg, path.Join(dir, name)) {
		materialChanged(w)
		return nil
	}
	cl := lumibox.New(cfg.URL, cfg.Token)
	list, err := a.readListing(r.Context(), cl, dir)
	if err != nil {
		fail(w, err)
		return nil
	}
	if !list.Write || !a.currentConnection(cl, cfg.Connection) {
		materialChanged(w)
		return nil
	}
	return cl
}

// 每次只复制用户勾选的一份附件或网盘文件，不接受下载地址，不移动或覆盖已有文件。
func (c *chat) archiveMaterial(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Confirm bool           `json:"confirm"`
		Ver     string         `json:"ver"`
		Drive   string         `json:"drive"`
		Dir     string         `json:"dir"`
		Name    string         `json:"name"`
		Source  string         `json:"source"`
		Cloud   *driveMaterial `json:"cloud"`
		publisher.Media
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !in.Confirm || in.Size <= 0 || in.Size > 512<<20 || (in.Cloud == nil) == (in.Source == "") || strings.TrimSpace(in.Name) == "" {
		publicationInvalid(w)
		return
	}
	d, ok := c.draftToChange(w, r, in.Ver)
	if !ok {
		return
	}
	var body io.ReadCloser
	if in.Cloud != nil {
		if in.Cloud.Drive != in.Drive || in.Cloud.Path == path.Join(in.Dir, in.Name) {
			materialChanged(w)
			return
		}
		res, err := c.drive.openMaterial(r.Context(), *in.Cloud, in.Size, "")
		if err != nil {
			if err == errMedia {
				materialChanged(w)
			} else {
				fail(w, err)
			}
			return
		}
		body = res.Body
	} else {
		if !c.publishSources(d.Chat, []string{in.Source}, []publisher.Media{in.Media}) {
			publicationInvalid(w)
			return
		}
		f, err := os.Open(c.att.path(in.Source))
		if err != nil {
			materialChanged(w)
			return
		}
		body = f
	}
	defer body.Close()
	dst := c.drive.creatorDestination(w, r, in.Drive, in.Dir, in.Name)
	if dst == nil {
		return
	}
	if err := dst.Upload(r.Context(), in.Dir, in.Name, io.LimitReader(body, in.Size), in.Size); err != nil {
		fail(w, err)
		return
	}
	c.drive.cache.reset()
	w.WriteHeader(http.StatusNoContent)
}
