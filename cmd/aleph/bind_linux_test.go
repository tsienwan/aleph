package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

func TestBindIPC(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "private")
	if os.Mkdir(dir, 0700) != nil || !privateBindDir(dir) {
		t.Fatal("未接受同一用户的私有目录")
	}
	link := filepath.Join(parent, "link")
	if os.Symlink(dir, link) != nil || privateBindDir(link) {
		t.Fatal("不能跟随符号链接")
	}
	if os.Chmod(dir, 0750) != nil || privateBindDir(dir) {
		t.Fatal("目录权限过宽")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "bind.sock")
	st, err := store.Open(parent, "")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	req, d := testBind()
	start, release := make(chan struct{}), make(chan struct{})
	probe := func(ctx context.Context, base, key string) (hermes.LinkDirectory, error) {
		close(start)
		select {
		case <-release:
		case <-ctx.Done():
			return d, ctx.Err()
		}
		if base != req.Base || key != req.Key {
			t.Error("凭据或目标错误")
		}
		return d, nil
	}
	go serveBind(t.Context(), ln, st, probe)
	check := bindRequest{ID: req.ID, Check: true}
	if exchangeBind(path, check) != bindReady {
		t.Fatal("预检失败")
	}
	bad := req
	bad.Key = strings.Repeat("x", 5000)
	if exchangeBind(path, bad) == bindBound {
		t.Fatal("拒绝过长请求")
	}
	done := make(chan bindResult, 1)
	go func() { done <- exchangeBind(path, req) }()
	select {
	case <-start:
	case <-time.After(3 * time.Second):
		t.Fatal("未收到绑定请求")
	}
	undo := bindRequest{ID: req.ID, Unbind: true}
	if exchangeBind(path, undo) != bindUnavailable {
		t.Fatal("并发请求不应在后台排队")
	}
	close(release)
	if <-done != bindBound || exchangeBind(path, check) != bindBound || exchangeBind(path, undo) != bindUnbound {
		t.Fatal("本机绑定或解除失败")
	}
}
