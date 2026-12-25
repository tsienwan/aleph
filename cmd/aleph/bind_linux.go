package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"syscall"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 受管容器的 /tmp 是独占的临时卷。目录名固定，客户端和主进程都校验对端 UID，
// 防止其他用户冒充主进程拿到标准输入里的密钥。进程退出或重建不留下请求文件。
const bindDir = "/tmp/.aleph-hostower"
const bindSocket = bindDir + "/bind.sock"

func privateBindDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir() && info.Mode().Perm() == 0700 && info.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}

func sameBindUser(c *net.UnixConn) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	var cred *syscall.Ucred
	err = raw.Control(func(fd uintptr) {
		cred, _ = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	return err == nil && cred != nil && cred.Uid == uint32(os.Geteuid())
}

func sendBind(r bindRequest) bindResult {
	if !privateBindDir(bindDir) {
		return bindUnavailable
	}
	return exchangeBind(bindSocket, r)
}

func exchangeBind(socket string, r bindRequest) bindResult {
	c, err := net.DialTimeout("unix", socket, 2*time.Second)
	if err != nil {
		return bindUnavailable
	}
	defer c.Close()
	u := c.(*net.UnixConn)
	if !sameBindUser(u) || u.SetDeadline(time.Now().Add(18*time.Second)) != nil ||
		json.NewEncoder(u).Encode(r) != nil || u.CloseWrite() != nil {
		return bindUnavailable
	}
	var result [1]byte
	if _, err := io.ReadFull(u, result[:]); err != nil {
		return bindUnavailable
	}
	return bindResult(result[0])
}

func startBindListener(ctx context.Context, st *store.Store) {
	// 绑定不可用时原有服务照常启动。
	if err := os.Mkdir(bindDir, 0700); err != nil && !errors.Is(err, os.ErrExist) || !privateBindDir(bindDir) {
		log.Print("受管绑定目录不可用")
		return
	}
	// 确认是上次异常退出留下的套接字才删除，不移走运行中主进程的入口。
	if f, err := os.Lstat(bindSocket); err == nil && f.Mode()&os.ModeSocket != 0 {
		c, err := net.DialTimeout("unix", bindSocket, time.Second)
		if err == nil {
			c.Close()
			return
		}
		if errors.Is(err, syscall.ECONNREFUSED) {
			_ = os.Remove(bindSocket)
		}
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: bindSocket, Net: "unix"})
	if err != nil {
		log.Print("受管绑定入口不可用")
		return
	}
	if os.Chmod(bindSocket, 0600) != nil {
		ln.Close()
		log.Print("无法设置受管绑定入口权限")
		return
	}
	context.AfterFunc(ctx, func() { ln.Close() })
	go serveBind(ctx, ln, st, probeHermes)
}

// 一次只处理一个部署请求，不让并发的预检和写入互相穿插。
func serveBind(ctx context.Context, ln *net.UnixListener, st *store.Store, probe bindProbe) {
	busy := make(chan struct{}, 1)
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			return
		}
		if !sameBindUser(c) {
			c.Close()
			continue
		}
		select {
		case busy <- struct{}{}:
			go func() {
				defer c.Close()
				result := handleBind(ctx, c, st, probe)
				<-busy
				_, _ = c.Write([]byte{byte(result)})
			}()
		default:
			// 不排队：否则命令超时退出后，排队的请求还可能修改配置。
			c.Close()
		}
	}
}

func handleBind(ctx context.Context, c *net.UnixConn, st *store.Store, probe bindProbe) bindResult {
	if c.SetDeadline(time.Now().Add(15*time.Second)) != nil || c.SetReadDeadline(time.Now().Add(2*time.Second)) != nil {
		return bindUnavailable
	}
	var r bindRequest
	b, err := io.ReadAll(io.LimitReader(c, 4097))
	if err != nil || len(b) > 4096 || json.Unmarshal(b, &r) != nil || ctx.Err() != nil {
		return bindInvalid
	}
	return r.apply(ctx, st, probe)
}
