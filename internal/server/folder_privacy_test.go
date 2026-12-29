package server

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

const protect = "/api/v1/files/privacy"

func privateDrive(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("隐私设置不应更改网盘")
			http.Error(w, "", 404)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/fs/list":
			dir := r.URL.Query().Get("path")
			switch dir {
			case "/":
				fmt.Fprint(w, `{"items":[{"name":"漫画","is_dir":true},{"name":"甲库","is_dir":true,"mount":true},{"name":"乙库","is_dir":true}]}`)
			case "/漫画":
				fmt.Fprint(w, `{"items":[{"name":"收藏","is_dir":true},{"name":"收藏集","is_dir":true}]}`)
			case "/甲库", "/甲库/相册", "/乙库":
				root := "/" + strings.Split(dir, "/")[1]
				fmt.Fprintf(w, `{"vault":{"path":%q,"lock_after":120},"items":[{"name":"相册","is_dir":true},{"name":"隐私照片.jpg","size":5}]}`, root)
			case "/错误":
				fmt.Fprint(w, `{"vault":{"path":"/乙库","lock_after":100},"items":[{"name":"不应看到"}]}`)
			default:
				fmt.Fprint(w, `{"items":[{"name":"藏书.cbz","size":5}]}`)
			}
		case "/api/v1/fs/search":
			fmt.Fprint(w, `{"indexed":3,"hits":[{"name":"藏书.cbz","path":"/漫画/收藏/藏书.cbz"},{"name":"相册","path":"/甲库/相册","is_dir":true},{"name":"收藏集","path":"/漫画/收藏集","is_dir":true}]}`)
		default:
			if strings.HasPrefix(r.URL.Path, "/d/") {
				fmt.Fprint(w, "stars")
				return
			}
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	err := h.st.SetLumibox(store.Lumibox{URL: upstream.URL, Token: rand.Text(), ReadOnly: true, Libraries: store.Libraries{Comic: []string{"/漫画"}}})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func folderStatus(t *testing.T, h *harness, method, target, body string, status int) string {
	t.Helper()
	r := h.do(method, target, body)
	if r.Code != status {
		t.Fatalf("%s %s 状态 %d，预期 %d，%s", method, target, r.Code, status, r.Body)
	}
	return r.Body.String()
}

func TestPrivateFoldersTOTP(t *testing.T) {
	h := privateDrive(t)
	key := "/api/v1/files?path="
	put := func(action, p string) string {
		return fmt.Sprintf(`{"action":%q,"path":%q,"code":%q}`, action, p, nextCode(h))
	}
	// 即使刚登录，文件夹也需要单独验证。
	folderStatus(t, h, "GET", protect, "", 403)
	folderStatus(t, h, "GET", key+"/甲库", "", 403)
	v := put("vault", "/甲库")
	folderStatus(t, h, "POST", protect+"/unlock", v, 200)
	folderStatus(t, h, "POST", protect+"/unlock", v, 403)
	if result := folderStatus(t, h, "GET", key+"/甲库/相册", "", 200); !strings.Contains(result, `"private_seconds":120`) {
		t.Fatal("未沿用网盘时限")
	}
	folderStatus(t, h, "GET", key+"/乙库", "", 403)
	folderStatus(t, h, "GET", key+"/错误", "", 403)
	folderStatus(t, h, "POST", protect+"/lock", "{}", 200)
	for _, target := range []string{key + "/甲库", "/api/v1/files/download?path=/甲库/隐私照片.jpg", "/api/v1/files/raw?path=/甲库/隐私照片.jpg", "/api/v1/files/thumb?path=/甲库/隐私照片.jpg"} {
		folderStatus(t, h, "GET", target, "", 403)
	}
	folderStatus(t, h, "POST", protect+"/unlock", put("hide", "/漫画/收藏"), 200)
	if err := h.st.Update(func(st *store.State) {
		st.Progress = []store.Progress{{Kind: "comic", Dir: "/漫画", Name: "收藏", Part: "藏书.cbz", Pos: 3, Total: 10}}
		st.Favorites = []store.Favorite{{Kind: "comic", Dir: "/漫画", Name: "收藏"}}
	}); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{key + "/漫画", "/api/v1/home", "/api/v1/media?kind=comic", "/api/v1/search?q=书"} {
		body := folderStatus(t, h, "GET", target, "", 200)
		if strings.Contains(body, `"收藏"`) || strings.Contains(body, "藏书.cbz") || strings.Contains(body, "相册") {
			t.Fatalf("未隐藏 %s : %s", target, body)
		}
		if target == key+"/漫画" && !strings.Contains(body, "收藏集") {
			t.Fatal("误隐藏相似目录")
		}
	}
	folderStatus(t, h, "GET", key+"/漫画/收藏", "", 403)
	folderStatus(t, h, "GET", "/api/v1/files/download?path=/漫画/收藏/藏书.cbz", "", 403)
	folderStatus(t, h, "POST", protect+"/restore", `{"path":"/漫画/收藏"}`, 403)
	folderStatus(t, h, "POST", protect+"/unlock", put("hidden", ""), 200)
	if !strings.Contains(folderStatus(t, h, "GET", protect, "", 200), "收藏") {
		t.Fatal("通过验证后未显示隐藏文件夹")
	}
	folderStatus(t, h, "GET", key+"/漫画/收藏", "", 200)
	folderStatus(t, h, "GET", key+"/甲库", "", 403)
	folderStatus(t, h, "POST", protect+"/restore", `{"path":"/漫画/收藏"}`, 200)
	folderStatus(t, h, "POST", protect+"/lock", "{}", 200)
	folderStatus(t, h, "GET", key+"/漫画/收藏", "", 200)
	if len(h.st.Lumibox().Hidden) != 0 {
		t.Fatal("未恢复显示")
	}
}

func TestPrivateFoldersPasskey(t *testing.T) {
	h := privateDrive(t)
	p := addPasskey(t, h)
	first := h.cookie
	rec := httptest.NewRecorder()
	if err := h.au.startSession(rec, httptest.NewRequest("POST", "http://127.0.0.1:8660/", nil), "passkey", nil); err != nil {
		t.Fatal(err)
	}
	second := rec.Result().Cookies()[0]
	var c ceremonyOut
	if err := json.Unmarshal([]byte(folderStatus(t, h, "POST", protect+"/begin", `{"action":"vault","path":"/甲库"}`, 200)), &c); err != nil {
		t.Fatal(err)
	}
	signed := p.signed(c)
	body := `{"action":"vault","path":"/甲库","credential":` + signed + `}`
	// 不可用于登录、切换设备、修改目标或重复使用。
	folderStatus(t, h, "POST", passkeyFinish, signed, 403)
	folderStatus(t, h, "POST", protect+"/unlock", strings.ReplaceAll(body, "甲库", "乙库"), 403)
	h.cookie = second
	folderStatus(t, h, "POST", protect+"/unlock", body, 403)
	h.cookie = first
	folderStatus(t, h, "POST", protect+"/unlock", body, 200)
	folderStatus(t, h, "POST", protect+"/unlock", body, 403)
	folderStatus(t, h, "GET", "/api/v1/files?path=/甲库", "", 200)
	h.cookie = second
	folderStatus(t, h, "GET", "/api/v1/files?path=/甲库", "", 403)
	h.cookie = first
	if len(h.st.Get().Auth.Sessions) != 2 {
		t.Fatal("文件夹验证不应添加会话")
	}
}

func TestPrivateFoldersExpire(t *testing.T) {
	f := folderAccess{}
	k := folderKey{rand.Text(), rand.Text(), "/甲"}
	f.grant(k, 2*time.Minute)
	if !f.check(k, 2*time.Minute, false) {
		t.Fatal("授权未生效")
	}
	f.grants[k] = folderGrant{time.Now().Add(-time.Minute), 2 * time.Minute}
	if f.check(k, 30*time.Second, true) || f.check(k, 2*time.Minute, true) {
		t.Fatal("到期后触摸不应重新打开")
	}
	f.grant(k, time.Minute)
	f.lockSession(k.session)
	if f.check(k, time.Minute, false) {
		t.Fatal("退出后授权未失效")
	}
}

func TestPrivateFoldersColdSummaries(t *testing.T) {
	h := privateDrive(t)
	if err := h.st.Update(func(s *store.State) {
		s.Lumibox.Libraries.Comic = append(s.Lumibox.Libraries.Comic, "/甲库", "/漫画/收藏")
		s.Lumibox.Hidden = []string{"/漫画/收藏"}
		s.Favorites = []store.Favorite{{Kind: "comic", Dir: "/甲库", Name: "相册", Connection: s.Lumibox.Connection}}
		s.Bookmarks = []store.Bookmark{{Kind: "comic", Dir: "/甲库", Name: "相册", Note: "书签内容"}}
	}); err != nil {
		t.Fatal(err)
	}
	// 先访问本机记录，不能依赖之前打开文件页才会知道的锁定状态。
	before := folderStatus(t, h, "GET", "/api/v1/bookmarks?kind=comic&dir=/甲库&name=相册", "", 200)
	if strings.Contains(before, "书签内容") {
		t.Fatal("首次请求返回了已锁定的书签")
	}
	for _, endpoint := range []string{"/api/v1/home", "/api/v1/media?kind=comic", "/api/v1/settings", "/api/v1/lumibox/dirs?path=/漫画"} {
		data := folderStatus(t, h, "GET", endpoint, "", 200)
		if strings.Contains(data, "相册") || strings.Contains(data, `"/漫画/收藏"`) {
			t.Fatalf("未隐藏 %s: %s", endpoint, data)
		}
	}
	folderStatus(t, h, "PUT", "/api/v1/settings/libraries", `{"comic":["/漫画"]}`, 200)
	if got := h.st.Lumibox(); !got.Libraries.Has("comic", "/漫画/收藏") || len(got.Hidden) != 1 {
		t.Fatal("保存可见目录会丢失隐藏目录")
	}
}

func TestPrivateFoldersBackground(t *testing.T) {
	h := privateDrive(t) // 模拟网盘只接受 GET，意外的写入直接判错
	if err := h.st.Update(func(s *store.State) {
		s.Lumibox.ReadOnly = false
		s.Lumibox.Hidden = []string{"/漫画/收藏"}
		s.Backup = store.CloudBackup{Dir: "/漫画/收藏/快照", Error: "不能写入收藏", Password: rand.Text()}
	}); err != nil {
		t.Fatal(err)
	}
	// 没有访问过挂载点，即使父目录是公开的，也要先验证。
	folderStatus(t, h, "POST", "/api/v1/files/remove", `{"path":"/甲库"}`, 403)
	folderStatus(t, h, "POST", "/api/v1/files/rename", `{"path":"/甲库","name":"另一个名字"}`, 403)
	for _, endpoint := range []string{"/api/v1/backup", "/api/v1/inbox"} {
		body := folderStatus(t, h, "GET", endpoint, "", 200)
		if strings.Contains(body, "收藏") || strings.Contains(body, "快照") {
			t.Fatalf("隐藏的备份目录仍出现在 %s", endpoint)
		}
	}
	folderStatus(t, h, "POST", "/api/v1/backup/cloud/run", "{}", 403)
	if err := h.st.Update(func(s *store.State) { s.Backup.Dir = "/甲库/相册" }); err != nil {
		t.Fatal(err)
	}
	if r := h.do("POST", "/api/v1/backup/cloud/run", "{}"); r.Code < 400 {
		t.Fatal("备份不应自动写入加密库")
	}
}

func TestPrivateFoldersPolicyChange(t *testing.T) {
	f := folderAccess{}
	k := folderKey{rand.Text(), rand.Text(), "/甲"}
	policy := &lumibox.Vault{Path: k.root, LockAfter: 120}
	if _, err := f.learn(k.connection, k.root, policy); err != nil {
		t.Fatal(err)
	}
	f.grant(k, 120*time.Second)
	policy.LockAfter = 240
	if _, err := f.learn(k.connection, k.root, policy); err != nil || f.check(k, 240*time.Second, false) {
		t.Fatal("时限改变后应重新验证")
	}
	f.grant(k, 240*time.Second)
	if _, err := f.learn(k.connection, k.root, nil); err != nil || f.check(k, 240*time.Second, false) {
		t.Fatal("取消挂载后保留了旧授权")
	}
}
