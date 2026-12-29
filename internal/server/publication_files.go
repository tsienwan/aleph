package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/tsienwan/aleph/internal/publisher"
)

// 只允许取这份成稿原对话中实际取回的文件。路径、外链和别的会话的附件号一概不认。
func (c *chat) publishSources(id string, sources []string, media []publisher.Media) bool {
	var allowed map[string]bool
	for n, src := range sources {
		if src == "" {
			continue
		}
		if allowed == nil {
			if c.o.Chats == nil || c.att == nil {
				return false
			}
			ch, ok := c.o.Chats.Get(id)
			if !ok {
				return false
			}
			allowed = map[string]bool{}
			for _, msg := range ch.Messages {
				for _, made := range msg.Made {
					if made.File != nil {
						allowed[made.File.ID] = true
					}
				}
			}
		}
		if !allowed[src] {
			return false
		}
		delete(allowed, src)
		a, ok := c.att.meta(src)
		if !ok || a.Type != media[n].Type || a.Size != media[n].Size {
			return false
		}
	}
	return true
}

func (j *publication) path(n int) string {
	return filepath.Join(j.dir, publisher.MediaName(n, j.post.Media[n].Type))
}

func (j *publication) clean() {
	if j.dir == "" {
		return
	}
	for n := range j.post.Media {
		_ = os.Remove(j.path(n))
	}
	_ = os.Remove(j.dir)
}

// 传给平台前检查真实类型。只做文件头识别，格式和内容的最终校验由创作页执行。
func mediaTypeOK(b []byte, typ string) bool {
	if len(b) >= 12 && string(b[4:8]) == "ftyp" {
		return typ == "video/mp4" || typ == "video/quicktime"
	}
	return http.DetectContentType(b) == typ
}

var errMedia = errors.New("投稿素材与确认时不一致")

func (j *publication) write(n int, offset, length int64, body io.Reader) error {
	m := j.post.Media[n]
	if offset < 0 || offset >= m.Size || length <= 0 || length > m.Size-offset {
		return errMedia
	}
	flags := os.O_WRONLY | os.O_APPEND
	if offset == 0 {
		flags |= os.O_CREATE | os.O_EXCL
	}
	f, err := os.OpenFile(j.path(n), flags, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != offset {
		return errMedia
	}
	if offset == 0 {
		header := make([]byte, min(length, 512))
		if _, err = io.ReadFull(body, header); err != nil || !mediaTypeOK(header, m.Type) {
			return errMedia
		}
		if _, err = f.Write(header); err != nil {
			return err
		}
		length -= int64(len(header))
	}
	wrote, err := io.Copy(f, io.LimitReader(body, length+1))
	if err != nil || wrote != length {
		return errMedia
	}
	return nil
}

// 本地大文件分块传到私有目录，避免反向代理的请求大小限制。写文件期间不占用稿件锁。
func (c *chat) publishFile(w http.ResponseWriter, r *http.Request) {
	n, e := strconv.Atoi(r.PathValue("n"))
	offset, x := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if e != nil || x != nil || n < 0 || r.ContentLength <= 0 || r.ContentLength > 8<<20 {
		publicationInvalid(w)
		return
	}
	c.draftMu.Lock()
	j := c.publications[r.PathValue("id")]
	if j == nil || j.owner != sessionFor(r.Context()) || j.id != r.URL.Query().Get("job") || j.mode != "vps" || j.started ||
		n >= len(j.ready) || j.sources[n] != "" || j.material(n) != nil || j.ready[n] || j.writing[n] {
		c.draftMu.Unlock()
		publicationBusy(w)
		return
	}
	j.writing[n] = true
	c.draftMu.Unlock()
	err := j.write(n, offset, r.ContentLength, r.Body)
	c.draftMu.Lock()
	defer c.draftMu.Unlock()
	j.writing[n] = false
	if c.publications[j.draft] != j {
		j.clean()
		publicationBusy(w)
		return
	}
	if err != nil {
		c.finishPublicationLocked(j, "media")
		publicationInvalid(w)
		return
	}
	j.ready[n] = offset+r.ContentLength == j.post.Media[n].Size
	w.WriteHeader(http.StatusNoContent)
}

func (j *publication) material(n int) *driveMaterial {
	if n < len(j.cloud) {
		return j.cloud[n]
	}
	return nil
}

func (c *chat) copyMaterials(ctx context.Context, j *publication) error {
	ctx = context.WithValue(ctx, folderSessionKey{}, j.owner)
	for n, id := range j.sources {
		if ref := j.material(n); ref != nil {
			res, err := c.drive.openMaterial(ctx, *ref, j.post.Media[n].Size, "")
			if err != nil {
				return err
			}
			err = j.write(n, 0, j.post.Media[n].Size, res.Body)
			_ = res.Body.Close()
			if err != nil {
				return err
			}
			continue
		}
		if id == "" {
			continue
		}
		f, err := os.Open(c.att.path(id))
		if err != nil {
			return err
		}
		err = j.write(n, 0, j.post.Media[n].Size, f)
		_ = f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
