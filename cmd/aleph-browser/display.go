package main

import (
	"bufio"
	"crypto/rand"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// 每次开窗分配独立的 X11 显示器。只走容器内的本地套接字，不向宿主机开放端口。
// Xvfb 通过专用管道报告分配到的编号，同时开两个平台也不需要猜测空闲编号。
func startDisplay() ([]string, func(), error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	defer r.Close()
	auth, err := os.CreateTemp("", "aleph-display-")
	if err != nil {
		w.Close()
		return nil, nil, err
	}
	path := auth.Name()
	// Xauthority 的 FamilyWild 记录，服务器分配编号之前地址、显示号留空。
	// 认证文件权限为 0600，随机凭据只在本次开窗时有效，不经命令行传递。
	record := []byte{0xff, 0xff, 0, 0, 0, 0}
	key := make([]byte, 16)
	rand.Read(key)
	for _, field := range [][]byte{[]byte("MIT-MAGIC-COOKIE-1"), key} {
		record = binary.BigEndian.AppendUint16(record, uint16(len(field)))
		record = append(record, field...)
	}
	_, err = auth.Write(record)
	if e := auth.Close(); err == nil {
		err = e
	}
	x := exec.Command("Xvfb", "-displayfd", "3", "-screen", "0", "1280x960x24", "-nolisten", "tcp", "-auth", path, "-noreset")
	x.ExtraFiles = []*os.File{w}
	if err == nil {
		err = x.Start()
	}
	w.Close()
	if err != nil {
		os.Remove(path)
		return nil, nil, err
	}
	done := make(chan struct{})
	go func() { _ = x.Wait(); close(done) }()
	stop := func() {
		_ = x.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(time.Second):
			_ = x.Process.Kill()
			<-done
		}
		os.Remove(path)
	}
	if err = r.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		stop()
		return nil, nil, err
	}
	line, err := bufio.NewReader(io.LimitReader(r, 8)).ReadString('\n')
	if err != nil {
		stop()
		return nil, nil, err
	}
	n, err := strconv.ParseUint(line[:len(line)-1], 10, 16)
	if err != nil {
		stop()
		return nil, nil, err
	}
	return []string{"DISPLAY=:" + strconv.FormatUint(n, 10), "XAUTHORITY=" + path}, stop, nil
}
