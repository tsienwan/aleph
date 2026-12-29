package publisher

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// 前端构建环境带 Node。用发布包内同一份脚本跑消息往返，不启动浏览器、不接触平台。
func TestExtensionBridge(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("本机没有前端构建环境")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, node, "--test", "bridge.test.mjs").CombinedOutput(); err != nil {
		t.Fatalf("扩展消息测试失败：%v\n%s", err, out)
	}
}
