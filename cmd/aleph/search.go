package main

import (
	"errors"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/tsienwan/aleph/internal/server"
)

// 独立适配器默认只供同机使用。跨机由本机反向代理提供 HTTPS。
func serveSearch(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if host == "localhost" {
		host = "127.0.0.1"
		addr = net.JoinHostPort(host, port)
	}
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("独立资源搜索只能监听本机回环地址")
	}
	h, err := server.SearchOnly(os.Getenv("ALEPH_SEARCH_URL"), os.Getenv("ALEPH_SEARCH_KEY"), os.Getenv("ALEPH_SEARCH_TOKEN"))
	if err != nil {
		return err
	}
	s := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 75 * time.Second, IdleTimeout: time.Minute}
	return s.ListenAndServe()
}
