package server

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"

	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

// 和 Hostower 的 inventory、应用实例、资源授权的名称规则一致。
var (
	resourceHost     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)
	resourceInstance = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
	resourceProfile  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
)

func validResourceTarget(t store.ResourceTarget) bool {
	return t.Kind == "" && t.Endpoint == "" && t.Identity == "" && t.URL != "" && resourceHost.MatchString(t.Host) && resourceInstance.MatchString(t.Instance) &&
		(t.Profile == "" || t.Profile != "default" && resourceProfile.MatchString(t.Profile))
}

func targetOf(base string, x hostower.ResourceTarget) store.ResourceTarget {
	return store.ResourceTarget{URL: base, Host: x.Host, Instance: x.Instance, Profile: x.Profile}
}

func readResourceTargets(ctx context.Context, c store.Hostower) ([]hostower.ResourceTarget, error) {
	list, err := hostower.New(c.URL, "", c.ChatToken).ResourceTargets(ctx)
	if errors.Is(err, hostower.ErrNoLink) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 不能把两个同名目标当成一个，也不能从普通聊天名单中推测容器名或就绪状态。
	count := make(map[store.ResourceTarget]int, len(list))
	for _, x := range list {
		count[targetOf(c.URL, x)]++
	}
	return slices.DeleteFunc(list, func(x hostower.ResourceTarget) bool {
		t := targetOf(c.URL, x)
		return !validResourceTarget(t) || count[t] != 1
	}), nil
}

func targetInvalid(w http.ResponseWriter) {
	writeErr(w, http.StatusConflict, "resource_target_invalid", "这个助手不可用或连接已变更，请刷新后重新选择。")
}

func (h *ho) resourceTargets(w http.ResponseWriter, r *http.Request) {
	c, ok := h.linkConfig(w)
	if !ok {
		return
	}
	list, err := readResourceTargets(r.Context(), c)
	if c != h.o.Store.Watched() {
		targetInvalid(w)
		return
	}
	if err != nil {
		linkFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": c.URL, "targets": list})
}

// 只拿浏览器给的地址做相等性校验。查询和创建都只发往后端保存的地址，且不能拿指标令牌替代会话令牌。
func verifyResourceTarget(ctx context.Context, st *store.Store, c store.Hostower, t store.ResourceTarget) bool {
	if !validResourceTarget(t) || c.URL != t.URL || c.ChatToken == "" {
		return false
	}
	list, err := readResourceTargets(ctx, c)
	return err == nil && c == st.Watched() && slices.ContainsFunc(list, func(x hostower.ResourceTarget) bool {
		return x.Online && t == targetOf(c.URL, x)
	})
}
