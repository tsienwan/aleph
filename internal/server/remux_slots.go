package server

import "context"

const maxConversions = 3

// 换封装主要等网盘，重编码还要给解码、音轨和其他页面留出算力。
// 按 Go 运行时可用的处理器数计算，容器设置 CPU 配额时也能收紧并发。
func encoderCount(cpus int) int {
	return min(maxConversions, max(1, (cpus-1)/2))
}

// 先等编码器再占总名额，防止排队的高负载任务挡住其他设备的轻量播放。
func (r *remuxer) acquireConversion(ctx context.Context, mode string) (func(), bool) {
	if mode == "encode" {
		select {
		case r.encodeSlot <- struct{}{}:
		case <-ctx.Done():
			return nil, false
		}
	}
	release := func() {
		if mode == "encode" {
			<-r.encodeSlot
		}
	}
	select {
	case r.slot <- struct{}{}:
		return func() {
			<-r.slot
			release()
		}, true
	case <-ctx.Done():
		release()
		return nil, false
	}
}
