// Aleph：个人入口应用的程序入口。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/tsienwan/aleph/internal/server"
	"github.com/tsienwan/aleph/internal/store"
	"github.com/tsienwan/aleph/internal/update"
	"github.com/tsienwan/aleph/web"
)

// healthcheck 只检查本机服务。独立只读进程不提供网页，确认资源入口要求授权。
func healthcheck(addr string, searchOnly bool) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 1
	}
	c := &http.Client{Timeout: 2 * time.Second}
	endpoint := "http://127.0.0.1:" + port
	target, want := "/healthz", http.StatusOK
	if searchOnly {
		target, want = "/agent-resources", http.StatusUnauthorized
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Get(endpoint + target)
	if err != nil {
		return 1
	}
	res.Body.Close()
	if res.StatusCode != want || searchOnly && res.Header.Get("WWW-Authenticate") != "Bearer" {
		return 1
	}
	return 0
}

// 都在发布构建时用 -ldflags "-X main.version=…" 注入。updateRepo 是发布仓库（owner/name，空的用默认的那个），
// updateKey 是 base64 的发布公钥：没有它的构建只能检查更新，不能升级。
var (
	version    = "dev"
	updateRepo string
	updateKey  string
)

// handoff：数据目录里如果有一份验过签、比自己新的版本，就接力过去，这样容器重启后跑的仍然是升级过的版本。
// 上一次切换没有成功启动时丢掉新版本，继续用自己（回滚）。
func handoff(data, managed string) {
	if os.Getenv(update.HandoffEnv) != "" {
		return
	}
	// 由部署工具管理时只跑镜像里的这一版；以前自己下载的版本丢掉，免得和部署工具记的版本对不上。
	if strings.TrimSpace(managed) != "" {
		update.Discard(data)
		return
	}
	path, v, ok := update.Staged(data, version, updateKey)
	if !ok {
		return
	}
	log.Printf("切换到数据目录里的新版本 %s", v)
	err := update.MarkPending(data, v)
	if err == nil {
		err = update.Exec(path, os.Args)
	}
	log.Printf("切换失败，继续运行当前版本：%v", err)
	update.Rollback(data)
}

func main() {
	// 升级时用它核对下载到的程序是哪个版本
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	addr := flag.String("addr", "127.0.0.1:8660", "监听地址")
	check := flag.Bool("check", false, "访问本机的健康检查接口后退出（给容器的健康检查用）")
	demo := flag.Bool("demo", false, "返回演示数据，用来在没有连接任何服务时检查界面")
	data := flag.String("data", "data", "数据目录（保存连接设置）")
	public := flag.String("public-url", "", "对外访问 Aleph 的地址，例如 https://aleph.example.com（反向代理上的地址）。不给时只能用本机回环地址访问")
	alt := flag.String("alt-urls", "", "备用地址：也能打开 Aleph 的其他公开地址，空格或逗号分隔，必须是 -public-url 的子域名，例如 https://cn.aleph.example.com")
	remuxGB := flag.Int("remux-cache-gb", 5, "视频转换缓存保留额度（GiB，播放中可临时超出，0 表示不转换）")
	noHosts := flag.Bool("no-hosts", false, "禁用主机：不能连接 Hostower，界面上也不出现主机的开关、页签和设置（给不管服务器的人单独装一个时用）")
	reset := flag.Bool("reset-login", false, "清掉密码、动态码、Passkey、所有会话和收通知的设备，然后重新做首次设置（忘了密码或丢了验证器时用）")
	searchOnly := flag.Bool("search-only", false, "仅为助手提供独立只读的资源搜索，不启动网页和网盘服务")
	var binding bindRequest
	flag.StringVar(&binding.ID, "bind-id", "", "Hostower 绑定编号（32 位小写十六进制），配合 -data /data 使用")
	flag.StringVar(&binding.Base, "bind-hermes", "", "受管容器中连接 Hermes 的地址，接口密钥从标准输入读取")
	flag.StringVar(&binding.Callback, "bind-callback", "", "Hermes 回连 Aleph 的地址（不含路径）")
	flag.BoolVar(&binding.Existing, "bind-existing", false, "仅接管 Aleph 已保存且密钥一致的 Hermes HTTPS 地址")
	flag.BoolVar(&binding.Unbind, "unbind-hermes", false, "解除指定编号的本机绑定，保留原有手动连接")
	flag.BoolVar(&binding.Check, "check-bind", false, "仅检查本机绑定状态和冲突，可与 -unbind-hermes 或完整绑定参数合用")
	flag.Parse()

	managed := os.Getenv("ALEPH_MANAGED_BY") // 装它的部署工具，比如 hostower；设了就不自己升级
	bindMode, otherFlags := false, false
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "bind-id", "bind-hermes", "bind-callback", "bind-existing", "unbind-hermes", "check-bind":
			bindMode = true
		case "data":
		default:
			otherFlags = true
		}
	})
	if bindMode {
		if managed != "hostower" || *data != "/data" || otherFlags || flag.NArg() != 0 {
			os.Exit(bindInvalid.report())
		}
		os.Exit(binding.send(os.Stdin).report())
	}
	if *check {
		os.Exit(healthcheck(*addr, *searchOnly))
	}

	if *searchOnly {
		if *demo || *reset {
			log.Fatal("独立搜索不能同时使用演示或重置登录")
		}
		if err := serveSearch(*addr); err != nil {
			log.Fatal(err)
		}
		return
	}

	if !*demo {
		handoff(*data, managed)
	}

	publicURL, err := server.ParsePublicURL(*public)
	if err != nil {
		log.Fatal(err)
	}
	if publicURL != nil && publicURL.Scheme != "https" {
		log.Print("注意：-public-url 不是 https，密码和会话会在明文连接上传输，Passkey 也用不了")
	}
	altURLs, err := server.ParseAltURLs(publicURL, *alt)
	if err != nil {
		log.Fatal(err)
	}
	// 先占住端口再碰设置：新版本如果连端口都占不到，设置还没被它改成新格式，退回去的旧版本照样读得了。
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	// 加密用的口令从环境变量读，不放在命令行里（命令行会出现在进程列表里）。
	st, err := store.Open(*data, os.Getenv("ALEPH_KEY"))
	if err != nil {
		log.Fatal(err)
	}
	if *noHosts {
		st.DisableHosts()
	}
	if *demo && st.Get().Auth.Password == "" { // 检查界面用的，新的数据目录也要看得到主机页
		if err := st.Update(func(s *store.State) { s.Hosts = true }); err != nil {
			log.Fatal(err)
		}
	}
	chats, err := store.OpenChats(*data)
	if err != nil {
		log.Fatal(err)
	}
	drafts, err := store.OpenDrafts(*data)
	if err != nil {
		log.Fatal(err)
	}
	infos, err := store.OpenInfos(*data)
	if err != nil {
		log.Fatal(err)
	}
	var remux server.RemuxOptions
	if *remuxGB > 0 {
		remux = server.RemuxOptions{Dir: filepath.Join(*data, "remux"), MaxBytes: int64(*remuxGB) << 30}
	}
	if *reset {
		if err := st.ResetLogin(); err != nil {
			log.Fatal(err)
		}
		log.Print("登录已经重置")
	}

	// 容器停止时发的是 SIGTERM（docker stop），按 Ctrl+C 是 SIGINT，两种都要好好收尾。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if managed == "hostower" && *data == "/data" && !*demo {
		startBindListener(ctx, st)
	}
	restartTo := make(chan string, 1)
	updater := update.New(update.Config{
		Version: version, Repo: updateRepo, PubKey: updateKey, API: os.Getenv("ALEPH_UPDATE_API"), DataDir: *data, Dev: *demo, ManagedBy: managed,
		Auto: func() bool { return st.Get().Update.Auto },
		// 新版本就位后先好好停下服务，再原地切换过去
		Restart: func(path string) {
			restartTo <- path
			stop()
		},
	})

	var cleanup []func(context.Context)
	handler := server.New(server.Options{
		BrowserSocket: os.Getenv("ALEPH_BROWSER_SOCKET"),
		Version:       version, Static: web.FS(), Demo: *demo, Store: st, Chats: chats, Drafts: drafts,
		Infos: infos, Remux: remux, PublicURL: publicURL, AltURLs: altURLs, Updater: updater,
		RegisterShutdown: func(f func(context.Context)) { cleanup = append(cleanup, f) },
	})
	srv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		// 不设读写的总时限：视频、上传和事件流都可能持续很久。只限制空闲的长连接留多久。
		IdleTimeout: 2 * time.Minute,
	}

	// Shutdown 一开始 ListenAndServe 就会返回，所以要等这里收完尾再退出，正在进行的请求才有机会做完。
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		drained := make(chan struct{})
		go func() {
			defer close(drained)
			for _, f := range cleanup {
				f(shut)
			}
		}()
		if err := srv.Shutdown(shut); err != nil {
			log.Printf("没能在 5 秒内关掉所有连接：%v", err)
		}
		select {
		case <-drained:
		case <-shut.Done():
			log.Print("后台文件任务未能及时结束")
		}
	}()

	log.Printf("Aleph %s 正在监听 http://%s", version, *addr)
	// 走到这里说明这个版本起得来：上一次切换算成功。
	update.MarkHealthy(*data)
	go updater.Run(ctx)
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-closed
	select {
	case path := <-restartTo:
		log.Print("切换到新版本")
		if err := update.MarkPending(*data, updater.Status().Latest); err != nil {
			log.Fatal(err)
		}
		// -reset-login 只管这一次启动，不能带给新版本，否则登录又会被清掉。成功时不返回：进程原地换成新版本。
		args := slices.DeleteFunc(slices.Clone(os.Args), func(a string) bool { return strings.HasPrefix(strings.TrimLeft(a, "-"), "reset-login") })
		err := update.Exec(path, args)
		update.Rollback(*data)
		log.Fatalf("切换到新版本失败：%v", err)
	default:
	}
	log.Print("Aleph 已经停止")
}
