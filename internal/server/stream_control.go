package server

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

// 每次进入播放器生成独立编号。相同文件在其他标签页或设备上的请求不能一起停掉。
type streamKey struct {
	session string
	play    string
}

func streamIdentity(w http.ResponseWriter, r *http.Request, ids []string) (streamKey, bool) {
	if len(ids) != 1 || len(ids[0]) != 32 || strings.Trim(ids[0], "0123456789abcdef") != "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "播放编号不正确。")
		return streamKey{}, false
	}
	return streamKey{sessionHash(r), strings.Clone(ids[0])}, true
}

type streamRead struct {
	key    streamKey
	cancel context.CancelFunc
}

const (
	maxStreamReads = 256
	maxStreamStops = 1024
	streamStopTTL  = 2 * time.Minute
)

type streamControl struct {
	mu      sync.Mutex
	active  map[*streamRead]struct{}
	stopped map[streamKey]time.Time
}

// 在查目录之前登记。停止和登记用同一把锁，慢查询及后续 Range 都接收取消信号。
func (s *streamControl) begin(parent context.Context, key streamKey) (context.Context, func(), int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if until, ok := s.stopped[key]; ok {
		if time.Now().Before(until) {
			return nil, nil, http.StatusGone
		}
		delete(s.stopped, key)
	}
	if len(s.active) >= maxStreamReads {
		return nil, nil, http.StatusTooManyRequests
	}
	if s.active == nil {
		s.active = make(map[*streamRead]struct{})
	}
	ctx, cancel := context.WithCancel(parent)
	read := &streamRead{key, cancel}
	s.active[read] = struct{}{}
	return ctx, func() {
		s.mu.Lock()
		delete(s.active, read)
		s.mu.Unlock()
		cancel()
	}, 0
}

func (s *streamControl) stop(key streamKey) {
	s.mu.Lock()
	if s.stopped == nil {
		s.stopped = make(map[streamKey]time.Time)
	}
	// 浏览器已排队的范围请求可能晚于停止信号抵达。只短暂保留编号，不保留路径或请求。
	now := time.Now()
	var oldest streamKey
	for k, until := range s.stopped {
		if !now.Before(until) {
			delete(s.stopped, k)
		} else if oldest.play == "" || until.Before(s.stopped[oldest]) {
			oldest = k
		}
	}
	if _, exists := s.stopped[key]; !exists && len(s.stopped) >= maxStreamStops {
		delete(s.stopped, oldest)
	}
	s.stopped[key] = now.Add(streamStopTTL)
	s.mu.Unlock()
	s.cancelReads(func(k streamKey) bool { return k == key })
}

// 退出登录或撤销设备后，页面卸载时发来的停止请求已不能通过登录校验。
func (s *streamControl) stopSession(hash string) {
	s.cancelReads(func(k streamKey) bool { return k.session == hash })
}

func (s *streamControl) cancelReads(match func(streamKey) bool) {
	s.mu.Lock()
	var pending []context.CancelFunc
	for read := range s.active {
		if match(read.key) {
			pending = append(pending, read.cancel)
		}
	}
	s.mu.Unlock()
	for _, cancel := range pending {
		cancel()
	}
}

func (a *lb) stopStream(w http.ResponseWriter, r *http.Request) {
	key, valid := streamIdentity(w, r, r.URL.Query()["play"])
	if !valid {
		return
	}
	a.streams.stop(key)
	w.WriteHeader(http.StatusNoContent)
}
