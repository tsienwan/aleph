package server

import (
	"context"
	"time"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/hostower"
	"github.com/tsienwan/aleph/internal/store"
)

// Hostower 未读到可选模型时，双向绑定的 Hermes 可以直接给出同一智能体的清单。
// 面板给出过明确的模型限制时不合并。直连只补型号，不猜当前默认模型或每种型号的档位。
func (h *ho) completeModels(parent context.Context, conf store.Hostower, p hostower.Peer, m *hostower.ChatModels) {
	st := h.o.Store.Get()
	b, conn := st.HermesBinding, st.Hermes
	if m.Caps != nil || p.Kind != "hermes" || b.ID == "" || b.Endpoint == "" || conn.URL == "" || b.Base != conn.URL || conn.Key == "" || h.o.Store.Watched() != conf {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 9*time.Second)
	defer cancel()
	// 普通助手名单不含容器号，存在同主机同名助手时不能推测它属于哪一个实例。
	panel := hostower.New(conf.URL, "", conf.ChatToken)
	gateway := hermes.New(conn.URL, conn.Key)
	identity := func() string {
		// 取完整目录，避免去掉重复项之后把有歧义的目标误认为唯一。
		list, err := panel.ResourceTargets(ctx)
		dir := matchDirectDirectory(b, list)
		if err != nil || dir == nil || dir.Host != p.Host {
			return ""
		}
		count := 0
		for _, x := range list {
			if x.Host == p.Host && x.Profile == p.Profile {
				if x.Instance != dir.Instance || !x.Online || !validResourceTarget(targetOf(conf.URL, x)) {
					return ""
				}
				count++
			}
		}
		if count != 1 || h.o.Store.Hermes() != conn || h.o.Store.Watched() != conf {
			return ""
		}
		d, err := gateway.LinkProfiles(ctx)
		if err != nil || d.Binding != b.ID || d.Instance != b.Instance || d.URL != b.Endpoint {
			return ""
		}
		for _, x := range d.Targets {
			if x.Profile == p.Profile && x.Online && x.Identity != "" && x.State != "conflict" {
				return dir.Instance + "/" + x.Identity
			}
		}
		return ""
	}
	before := identity()
	if before == "" {
		return
	}
	list, err := hermes.NewBot(conn.URL, conn.Key, p.Profile).Models(ctx)
	if err != nil || len(list) == 0 || identity() != before {
		return
	}
	now := h.o.Store.Get()
	if now.Hermes != conn || now.HermesBinding != b || h.o.Store.Watched() != conf {
		return
	}
	caps := &hostower.ChatCaps{Follow: m.Efforts}
	for _, provider := range hermes.Mark(list, now.Providers) {
		if provider.Hidden {
			continue
		}
		row := hostower.ChatProvider{ID: provider.ID, Name: provider.Name}
		for _, id := range provider.Models {
			row.Models = append(row.Models, hostower.ChatModel{ID: id, Name: id})
		}
		if len(row.Models) > 0 {
			caps.Providers = append(caps.Providers, row)
		}
	}
	if len(caps.Providers) > 0 {
		m.Caps = caps
	}
}
