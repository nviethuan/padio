package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nviethuan/realnet/apps/api/internal/platform/config"
	"github.com/nviethuan/realnet/apps/api/internal/server"
)

func main() {
	cfg := config.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app := server.New(ctx, cfg)

	// Không đặt WriteTimeout vì stream chạy vô hạn.
	srv := &http.Server{Addr: cfg.Addr, Handler: app.Handler, ReadHeaderTimeout: 5 * time.Second}

	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if srv.Shutdown(sctx) != nil {
			srv.Close() // ép đóng các kết nối stream đang mở
		}
	}()

	log.Printf("radio chạy tại %s, folder nhạc: %s", cfg.Addr, cfg.MusicDir)
	for _, u := range lanURLs(cfg.Addr) {
		log.Printf("  mở từ máy khác cùng WiFi: %s", u)
	}
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// lanURLs liệt kê các URL truy cập được qua IPv4 của máy trong mạng nội bộ.
func lanURLs(addr string) []string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var urls []string
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.IsLoopback() {
			continue
		}
		if ip4 := ipn.IP.To4(); ip4 != nil {
			urls = append(urls, "http://"+net.JoinHostPort(ip4.String(), port)+"/")
		}
	}
	return urls
}
