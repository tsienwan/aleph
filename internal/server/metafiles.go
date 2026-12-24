package server

import (
	"bytes"
	"context"
	"path"
	"slices"
	"strings"

	"github.com/tsienwan/aleph/internal/lumibox"
)

// 选定资料以后写回 Lumibox 的文件。

// posterSuffix 是写回 Lumibox 的封面在文件名后面加的后缀：电影.mkv 的封面叫 电影-poster.jpg。
const posterSuffix = "-poster"

var imageExtOf = map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp", "image/gif": "gif", "image/avif": "avif", "image/bmp": "bmp"}

// coverBeside 决定写回 Lumibox 的封面放在哪个目录、叫什么名字。用的是 Jellyfin、Kodi、Plex 都认的名字，Aleph 自己也认：
// 视频文件夹（一部剧、一部带花絮的电影）放在文件夹里面，叫 poster.jpg，和里面的视频在一起；
// 漫画和小说的文件夹放在文件夹旁边，叫 文件夹名-poster.jpg，免得被当成漫画的一页；
// 单个文件放在它旁边，叫 文件名（去掉扩展名）-poster.jpg。
func coverBeside(kind, dir string, target lumibox.Entry, ctype string) (into, name string) {
	ext := imageExtOf[ctype]
	if ext == "" {
		return "", ""
	}
	if target.IsDir && kind == "video" {
		return path.Join(dir, target.Name), "poster." + ext
	}
	stem := target.Name
	if !target.IsDir {
		stem, _ = splitExt(target.Name)
	}
	return dir, stem + posterSuffix + "." + ext
}

// saveCoverBeside 把选定的封面写一份到 Lumibox 里作品旁边。只新建、不覆盖：那里已经有封面图时（不管是你自己放的，
// 还是以前写进去的）就不写，Aleph 照样优先用自己存的这一张。返回写进去的文件（相对库目录），或者没写的原因（代码，界面上翻译）。
// 写不进去不影响这次选定的资料。
func (a *lb) saveCoverBeside(ctx context.Context, c *lumibox.Client, kind, dir string, target lumibox.Entry, img []byte, ctype string) (saved, skipped string) {
	const (
		failed      = "failed"      // 读写 Lumibox 时出错
		readOnly    = "read_only"   // 令牌只读，或者这个目录不能写
		exists      = "exists"      // 那里已经有封面图
		unsupported = "unsupported" // 图片格式不认识，或者名字太长
	)
	into, name := coverBeside(kind, dir, target, ctype)
	if name == "" {
		return "", unsupported
	}
	if len(name) > 255 {
		return "", unsupported
	}
	if err := a.acquire(ctx); err != nil {
		return "", failed
	}
	l, err := c.Dir(ctx, into)
	a.release()
	if err != nil {
		return "", failed
	}
	if !l.Write {
		return "", readOnly
	}
	stem, _ := splitExt(name)
	for _, e := range l.Items {
		s, x := splitExt(e.Name)
		if e.IsDir || !imageExt[x] {
			continue
		}
		// 视频文件夹里已经有 cover、poster、folder 这类封面图；或者旁边已经有这一项自己的封面图
		if (target.IsDir && kind == "video" && slices.ContainsFunc(coverStems, func(cs string) bool { return strings.EqualFold(cs, s) })) ||
			s == stem || s == strings.TrimSuffix(stem, posterSuffix) {
			return "", exists
		}
	}
	if err := a.acquire(ctx); err != nil {
		return "", failed
	}
	err = c.Upload(ctx, into, name, bytes.NewReader(img), int64(len(img)))
	a.release()
	if err != nil {
		return "", failed
	}
	a.cache.reset()
	rel := name
	if into != dir {
		rel = path.Join(target.Name, name)
	}
	return rel, ""
}
