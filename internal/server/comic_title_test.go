package server

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/tsienwan/aleph/internal/store"
)

func TestComicTitleOnlyChangesDisplay(t *testing.T) {
	m := setupBookDrive(t)
	const name = "星海 第41卷.cbz"
	const dir = "/漫画"
	m.put(dir+"/"+name, []byte("comic"))
	view := func(title string, custom bool) string {
		w := m.do("GET", "/api/v1/item?kind=comic&dir="+url.QueryEscape(dir)+"&name="+url.QueryEscape(name), "")
		var it struct {
			Item
			Name     string
			Revision string `json:"title_revision"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &it) != nil || it.Title != title || it.CustomTitle != custom || it.Name != name || it.Revision == "" {
			t.Fatalf("详情与原始路径不符 %d %s", w.Code, w.Body)
		}
		return it.Revision
	}
	set := func(d, title, revision string, status int) {
		b, _ := json.Marshal(map[string]string{"dir": d, "name": name, "title": title, "revision": revision})
		if w := m.do("PUT", "/api/v1/books/title", string(b)); w.Code != status {
			t.Fatalf("书名修改应返回 %d，得到 %d %s", status, w.Code, w.Body)
		}
	}
	rev := view("星海 第41卷", false)
	set("/小说", "其他目录", rev, 409)
	set(dir, "不可\n换行", rev, 400)
	set(dir, "星海 · 41", rev, 200)
	set(dir, "旧标签页", rev, 409)
	next := view("星海 · 41", true)
	var media struct{ Items []Item }
	if w := m.do("GET", "/api/v1/media?kind=comic", ""); json.Unmarshal(w.Body.Bytes(), &media) != nil || len(media.Items) != 1 || media.Items[0].ID != name || media.Items[0].Title != "星海 · 41" {
		t.Fatal("书架没有使用新书名")
	}
	set(dir, "", next, 200)
	view("星海 第41卷", false)
	set(dir, "星海", rev, 200)
	if err := m.st.Renamed(store.Move{Dir: dir, Old: name, New: "改名.cbz"}); err != nil || m.st.ComicTitle(dir, "改名.cbz") != "星海" || m.st.ComicTitle(dir, name) != "" {
		t.Fatal("显示名没有跟随文件")
	}
	cfg := m.st.Lumibox()
	cfg.Token = store.NewID()
	if err := m.st.SetLumibox(cfg); err != nil || m.st.ComicTitle(dir, "改名.cbz") != "" {
		t.Fatal("书名跨网盘泄露")
	}
	set(dir, "切换前", rev, 409)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.writes != 0 {
		t.Fatal("修改显示名不应写网盘")
	}
}
