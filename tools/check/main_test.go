package main

import (
	"net"
	"testing"
)

func TestHygiene(t *testing.T) {
	for _, f := range []string{"web/dist/index.html", "web/node_modules/pkg/file", "design/render.png", "data/state.json", "bin/aleph"} {
		if !forbiddenFile(f) {
			t.Errorf("误放行 %s", f)
		}
	}
	for _, f := range []string{"web/dist/.gitkeep", "web/embed.go", "internal/data/doc.go"} {
		if forbiddenFile(f) {
			t.Errorf("误拦 %s", f)
		}
	}
	if allowedIP(net.IPv4(10, 0, 0, 1)) || allowedIP(net.IPv4(192, 168, 1, 1)) || !allowedIP(net.ParseIP("192.0.2.1")) {
		t.Fatal("示例网段判定不正确")
	}
}
