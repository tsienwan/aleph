package main

import (
	"context"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

// 部署工具只和正在运行的主进程通信。辅助进程不打开数据目录，不暴露 HTTP 接口。
type bindRequest struct {
	ID, Base, Callback, Key string
	Check, Unbind, Existing bool
}

// 只传固定状态，不能把远端错误、密钥或地址带回命令输出。
type bindResult byte

const (
	bindInvalid bindResult = iota
	bindReady
	bindBound
	bindUnbound
	bindConflict
	bindInUse
	bindUnavailable
	bindSaveFailed
)

func (r bindResult) report() int {
	switch r {
	case bindReady, bindBound, bindUnbound:
		fmt.Println(map[bindResult]string{bindReady: "READY", bindBound: "BOUND", bindUnbound: "UNBOUND"}[r])
		return 0
	case bindInUse:
		fmt.Fprintln(os.Stderr, store.ErrHermesInUse)
		return 3
	case bindConflict:
		fmt.Fprintln(os.Stderr, "Hermes 连接、绑定编号、实例或回连地址不一致，已保留原配置。")
		return 3
	case bindUnavailable:
		fmt.Fprintln(os.Stderr, "无法核对受管 Aleph 或 Hermes 直连插件，请检查服务状态和接口密钥。")
		return 4
	case bindSaveFailed:
		fmt.Fprintln(os.Stderr, "无法保存 Hermes 绑定。")
		return 5
	default:
		fmt.Fprintln(os.Stderr, "请在 Hostower 管理的容器内使用 -data /data 并核对绑定参数。")
		return 2
	}
}

var (
	bindingID    = regexp.MustCompile("^[a-f0-9]{32}$")
	instanceName = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,30}$")
	dnsLabel     = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
	numericHost  = regexp.MustCompile("^(?:[0-9]+|0x[0-9a-f]+)(?:[.](?:[0-9]+|0x[0-9a-f]+))*$")
	cgnat        = netip.PrefixFrom(netip.AddrFrom4([4]byte{100, 64}), 10)
)

// 只有受管的这一对能使用精确的容器别名。跨主机用面板核对的隧道地址或 HTTPS。
// 不放宽普通用户手动输入的地址规则。
func (r bindRequest) origin(raw, port string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || raw != u.Scheme+"://"+u.Host || strings.HasSuffix(raw, ":") || strings.Contains(raw, "%") {
		return ""
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p {
			return ""
		}
	}
	host := u.Hostname()
	ip, ipErr := netip.ParseAddr(host)
	if u.Scheme == "https" {
		if ipErr == nil {
			if ip.IsGlobalUnicast() && !ip.Is4In6() && (ip.Is4() != strings.HasPrefix(u.Host, "[")) {
				return "https"
			}
			return ""
		}
		if len(host) > 253 || !strings.Contains(host, ".") || numericHost.MatchString(host) ||
			strings.HasSuffix(host, ".localhost") || strings.HasPrefix(u.Host, "[") {
			return ""
		}
		for _, label := range strings.Split(host, ".") {
			if !dnsLabel.MatchString(label) {
				return ""
			}
		}
		return "https"
	}
	if u.Scheme != "http" || u.Port() == "" || u.Host != host+":"+u.Port() {
		return ""
	}
	if ipErr == nil && ip.Is4() && (ip.IsPrivate() || cgnat.Contains(ip)) {
		return "tunnel"
	}
	name, found := strings.CutSuffix(host, "-hw-ab-"+r.ID[:20])
	if found && instanceName.MatchString(name) && u.Port() == port {
		return "docker"
	}
	return ""
}

func (r bindRequest) valid() bool {
	if !bindingID.MatchString(r.ID) {
		return false
	}
	if r.Unbind || r.Check && r.Base == "" {
		return !r.Existing && r.Base == "" && r.Callback == "" && r.Key == ""
	}
	if len(r.Key) < 16 || len(r.Key) > 512 || strings.IndexFunc(r.Key, func(c rune) bool { return c < 33 || c > 126 }) >= 0 {
		return false
	}
	a, b := r.origin(r.Base, "8642"), r.origin(r.Callback, "8660")
	if a == "" || b == "" || r.Base == r.Callback || r.Existing && a != "https" {
		return false
	}
	// 已有 HTTPS 回连地址时，Hermes 可以继续使用它，即使正向走专用网络。
	if b == "https" {
		return true
	}
	base, _, _ := strings.Cut(strings.TrimPrefix(r.Base, "http://"), ":")
	back, _, _ := strings.Cut(strings.TrimPrefix(r.Callback, "http://"), ":")
	return a == b && base != back
}

func (r bindRequest) send(in io.Reader) bindResult {
	if r.Base != "" && !r.Unbind {
		b, err := io.ReadAll(io.LimitReader(in, 515))
		if err != nil {
			return bindInvalid
		}
		r.Key = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	}
	if !r.valid() {
		return bindInvalid
	}
	return sendBind(r)
}

func (r bindRequest) inspect(st *store.State) bindResult {
	b, h := st.HermesBinding, st.Hermes
	if b.ID != "" && b.ID != r.ID {
		return bindConflict
	}
	if (r.Unbind || b.ID == "") && st.DirectHermesInUse() {
		return bindInUse
	}
	if r.Base != "" {
		// 面板没有可信的反向代理记录时，手填地址必须已经在 Aleph 中通过验证。
		if r.Existing && (h.URL != r.Base || h.Key != r.Key) {
			return bindConflict
		}
		if h != (store.Hermes{}) && (h.Key != r.Key || h.URL == "") ||
			b.ID != "" && (b.Base != r.Base || b.Endpoint != r.Callback+"/agent-resources" || h.Key != r.Key) {
			return bindConflict
		}
		if slices.ContainsFunc(st.ResourceLinks, func(l store.ResourceLink) bool {
			return l.URL == r.Base || l.Key == r.Key
		}) {
			return bindConflict
		}
	}
	if b.ID != "" {
		return bindBound
	}
	return bindReady
}

type bindProbe func(context.Context, string, string) (hermes.LinkDirectory, error)

func probeHermes(ctx context.Context, base, key string) (hermes.LinkDirectory, error) {
	return hermes.New(base, key).LinkProfiles(ctx)
}

func (r bindRequest) apply(ctx context.Context, st *store.Store, probe bindProbe) bindResult {
	if !r.valid() {
		return bindInvalid
	}
	before := st.Get()
	state := r.inspect(&before)
	if r.Check || state != bindBound && state != bindReady {
		return state
	}
	b := before.HermesBinding
	if r.Unbind && state == bindReady {
		return bindUnbound
	}
	if !r.Unbind {
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		d, err := probe(ctx, r.Base, r.Key)
		if err != nil {
			return bindUnavailable
		}
		if d.Binding != r.ID || d.URL != r.Callback+"/agent-resources" || b.ID != "" && d.Instance != b.Instance {
			return bindConflict
		}
		// 旧手动地址可能是同一台网关的 HTTPS 入口。两边必须指向同一实例，
		// 原密钥只送往原地址，既不改写旧连接，也不复制凭据。
		if old := before.Hermes; old.URL != "" && old.URL != r.Base {
			existing, err := probe(ctx, old.URL, old.Key)
			if err != nil {
				return bindUnavailable
			}
			if existing.Binding != r.ID || existing.Instance != d.Instance || existing.URL != d.URL {
				return bindConflict
			}
		}
		if b.ID == "" {
			b = store.HermesBinding{ID: r.ID, Base: r.Base, Instance: d.Instance, Endpoint: d.URL, Manual: before.Hermes.URL != ""}
		}
	}
	// 网络探测期间可能有人手动修改了连接或授予了资源权限。只对同一份前置状态生效。
	err := st.UpdateChecked(func(next *store.State) error {
		if next.Hermes != before.Hermes || next.HermesBinding != before.HermesBinding || r.inspect(next) != state {
			return store.ErrHermesInUse
		}
		if r.Unbind {
			next.HermesBinding = store.HermesBinding{}
			if !b.Manual {
				next.Hermes, next.Providers = store.Hermes{}, nil
			}
		} else {
			next.HermesBinding = b
			if next.Hermes.URL == "" {
				next.Hermes, next.Providers = store.Hermes{URL: r.Base, Key: r.Key}, nil
			}
		}
		return nil
	})
	if err == store.ErrHermesInUse {
		return bindConflict
	}
	if err != nil {
		return bindSaveFailed
	}
	if r.Unbind {
		return bindUnbound
	}
	return bindBound
}
