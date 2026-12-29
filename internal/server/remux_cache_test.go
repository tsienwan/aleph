package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

func testVideoCache(t *testing.T) *remuxer {
	t.Helper()
	r := newRemuxer(RemuxOptions{})
	r.o = RemuxOptions{Dir: t.TempDir(), MaxBytes: 50}
	return r
}

func addCachedVideo(t *testing.T, r *remuxer, name string, size int, age time.Duration) *remuxJob {
	t.Helper()
	src := videoSource{key: name}
	id := jobID(name + "\x00\x00auto")
	j := &remuxJob{ID: id, State: "done", videoSource: src, policy: "auto", valid: func() bool { return true }, live: &liveIndex{}}
	r.jobs[id] = j
	if err := os.WriteFile(r.path(j), make([]byte, size), 0600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(r.path(j), at, at); err != nil {
		t.Fatal(err)
	}
	return j
}

func TestRemuxCacheBudget(t *testing.T) {
	r := testVideoCache(t)
	old := addCachedVideo(t, r, "old", 16, time.Hour)
	recent := addCachedVideo(t, r, "recent", 40, time.Second)
	large := addCachedVideo(t, r, "large", 70, 0)
	for _, name := range []string{"unrelated.mp4", jobID("other") + ".mp4.part", jobID("other") + ".other.mp4"} {
		if err := os.WriteFile(filepath.Join(r.o.Dir, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	r.evict(0)
	for _, j := range []*remuxJob{old, large} {
		if _, err := os.Stat(r.path(j)); !os.IsNotExist(err) || r.jobs[j.ID] != nil {
			t.Fatal("超额文件或过期任务未清理")
		}
	}
	if entries, _ := os.ReadDir(r.o.Dir); len(entries) != 4 || r.jobs[recent.ID] == nil {
		t.Fatal("误删了其他文件或最新缓存")
	}
}

func TestRemuxCacheLargeSharedVideo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := testVideoCache(t)
		small := addCachedVideo(t, r, "small", 30, time.Hour)
		j := addCachedVideo(t, r, "large", 80, time.Minute)
		for _, session := range []string{"first", "second"} {
			ctx, release, status := r.viewers.begin(t.Context(), streamKey{session, "player"})
			if status != 0 {
				t.Fatal(status)
			}
			if got, ok := r.start(j.videoSource, "auto", 0, false, j.valid, ctx, release); !ok || got.ID != j.ID {
				t.Fatal("无法复用成片")
			}
		}
		r.evict(0)
		r.viewers.stopSession("first")
		synctest.Wait()
		if v, ok := r.get(j.ID); !ok || v.viewers != 1 {
			t.Fatal("退出一个设备后另一个设备的文件被删除")
		}
		read, ok := r.beginRead(*j)
		if !ok {
			t.Fatal("不能读取成片")
		}
		r.viewers.stopSession("second")
		synctest.Wait()
		if _, ok := r.get(j.ID); !ok {
			t.Fatal("仍有读取请求时删除了缓存")
		}
		read()
		synctest.Wait()
		if _, err := os.Stat(r.path(j)); !os.IsNotExist(err) || r.jobs[j.ID] != nil || r.jobs[small.ID] == nil {
			t.Fatal("超大成片应在最后一次释放后清理，其他缓存保留")
		}
	})
}

func TestRemuxCacheOfflineTransfer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := testVideoCache(t)
		j := addCachedVideo(t, r, "download", 70, 0)
		if _, ok := r.start(j.videoSource, "auto", 0, false, j.valid, nil, nil); !ok {
			t.Fatal("离线请求失败")
		}
		r.evict(0)
		time.Sleep(time.Minute)
		if n := r.clear(); n != 0 {
			t.Fatal("清理误删离线保存中的文件")
		}
		done, ok := r.beginRead(*j)
		if !ok {
			t.Fatal("轮询完成后文件已被回收")
		}
		time.Sleep(2 * time.Minute)
		if _, ok := r.get(j.ID); !ok {
			t.Fatal("下载尚未结束")
		}
		done()
		synctest.Wait()
		if _, ok := r.get(j.ID); ok {
			t.Fatal("离线保存完仍长期保留了超额文件")
		}
	})
}

func TestRemuxDisconnectedViewer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := testVideoCache(t)
		jobCtx, cancel := context.WithCancel(t.Context())
		defer cancel()
		j := &remuxJob{ID: jobID("viewer"), State: "running", ctx: jobCtx, cancel: cancel, live: &liveIndex{}}
		r.jobs[j.ID] = j
		viewer, release, _ := r.viewers.begin(t.Context(), streamKey{"session", "id"})
		r.watchViewerLocked(j, viewer, release)
		time.Sleep(viewerIdle - time.Second)
		r.touch(*j)
		time.Sleep(2 * time.Second)
		if jobCtx.Err() != nil {
			t.Fatal("刚查询过进度，不应取消")
		}
		time.Sleep(viewerIdle)
		synctest.Wait()
		if jobCtx.Err() == nil || j.viewers != 0 || len(r.viewers.active) != 0 {
			t.Fatal("浏览器失联未回收任务")
		}
	})
}

func TestRemuxDiskReserve(t *testing.T) {
	r := testVideoCache(t)
	j := addCachedVideo(t, r, "old", 30, time.Hour)
	r.availableBytes = func(string) (int64, bool) { return 1, true }
	if r.hasWorkingSpace() || r.jobs[j.ID] != nil {
		t.Fatal("没有先回收旧缓存或磁盘不足时仍继续写入")
	}
	large := addCachedVideo(t, r, "large", 55, 0)
	small := addCachedVideo(t, r, "small", 10, 0)
	if r.canIndex(r.path(small)) {
		t.Fatal("空间不足时不应再写一份文件")
	}
	r.availableBytes = func(string) (int64, bool) { return 1 << 30, true }
	if !r.hasWorkingSpace() || r.canIndex(r.path(large)) || !r.canIndex(r.path(small)) || r.canIndex(r.path(small)) {
		t.Fatal("应仅为未超额的文件串行整理索引")
	}
	<-r.indexSlot
}

func TestRemuxSlotLimits(t *testing.T) {
	for cores, want := range map[int]int{1: 1, 2: 1, 4: 1, 5: 2, 6: 2, 8: 3, 32: 3} {
		if got := encoderCount(cores); got != want {
			t.Fatalf("%d 核分到了 %d 个编码器", cores, got)
		}
	}
	for _, cores := range []int{2, 8} {
		r := testVideoCache(t)
		r.encodeSlot = make(chan struct{}, encoderCount(cores))
		var frees []func()
		for i := range 3 {
			mode := "copy"
			if i < cap(r.encodeSlot) {
				mode = "encode"
			}
			ctx, stop := context.WithTimeout(t.Context(), time.Second)
			free, ok := r.acquireConversion(ctx, mode)
			stop()
			if !ok {
				t.Fatal("三部不同的影片应该能同时转换")
			}
			frees = append(frees, free)
		}
		canceled, stop := context.WithCancel(t.Context())
		stop()
		if _, ok := r.acquireConversion(canceled, "copy"); ok {
			t.Fatal("不应开启第四路转换")
		}
		for _, free := range frees {
			free()
		}
		if len(r.slot)+len(r.encodeSlot) != 0 {
			t.Fatal("结束后未释放转换名额")
		}
	}
}

func TestRemuxPreservesLiveUntilDelivered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := testVideoCache(t)
		j := addCachedVideo(t, r, "copy", 12, 0)
		tmp := r.path(j) + ".part"
		if err := os.WriteFile(tmp, []byte("segment"), 0600); err != nil {
			t.Fatal(err)
		}
		// 每次回收检查都会另起定时回调。虚拟时间只推进时钟，读写仍和播放器用同一把锁。
		check := func(expired bool) {
			t.Helper()
			time.Sleep(31 * time.Second)
			synctest.Wait()
			j.live.mu.RLock()
			defer j.live.mu.RUnlock()
			_, err := os.Stat(tmp)
			if j.live.expired != expired || expired && !os.IsNotExist(err) || !expired && err != nil {
				t.Fatalf("分片过期状态为 %t，期望 %t，检查文件结果 %v", j.live.expired, expired, err)
			}
		}
		j.live.streams = 1
		r.releaseFragmentsLater(j, tmp)
		check(false)

		// 连续 MP4 已经读完，但同一份分片还有原生 HLS 播放器在用。
		r.mu.Lock()
		j.live.mu.Lock()
		j.live.streams--
		j.live.playlist = true
		j.viewers = 1
		j.live.mu.Unlock()
		r.mu.Unlock()
		check(false)

		r.mu.Lock()
		j.viewers = 0
		r.mu.Unlock()
		check(true)
		if _, err := os.Stat(r.path(j)); err != nil {
			t.Fatal("带索引的成片被误删")
		}
	})
}
