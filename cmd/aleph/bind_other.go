//go:build !linux

package main

import (
	"context"

	"github.com/tsienwan/aleph/internal/store"
)

// 部署绑定只在支持对端凭据校验的 Linux 受管容器中提供。
func startBindListener(context.Context, *store.Store) {}
func sendBind(bindRequest) bindResult                 { return bindInvalid }
