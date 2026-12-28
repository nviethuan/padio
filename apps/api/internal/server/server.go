package server

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	authapp "github.com/nviethuan/padio/apps/api/internal/auth/app"
	authhttp "github.com/nviethuan/padio/apps/api/internal/auth/http"
	authinfra "github.com/nviethuan/padio/apps/api/internal/auth/infra"
	"github.com/nviethuan/padio/apps/api/internal/disk"
	downloadapp "github.com/nviethuan/padio/apps/api/internal/download/app"
	downloadhttp "github.com/nviethuan/padio/apps/api/internal/download/http"
	ytdlp "github.com/nviethuan/padio/apps/api/internal/download/infra"
	"github.com/nviethuan/padio/apps/api/internal/platform/config"
	"github.com/nviethuan/padio/apps/api/internal/platform/ws"
	radioapp "github.com/nviethuan/padio/apps/api/internal/radio/app"
	radiohttp "github.com/nviethuan/padio/apps/api/internal/radio/http"
	radioinfra "github.com/nviethuan/padio/apps/api/internal/radio/infra"
	"github.com/nviethuan/padio/apps/api/internal/web"
)

const sessionTTL = 7 * 24 * time.Hour

// App chứa HTTP handler đã nối đủ các tầng.
type App struct {
	Handler http.Handler
}

// New là composition root: tạo các tầng, nối chúng lại và trả về App.
// Các goroutine nền dừng khi ctx bị huỷ.
func New(ctx context.Context, cfg config.Config) *App {
	// --- auth ---
	creds := authinfra.CredentialsFromEnv(cfg.EnvFile, os.Getenv)
	authSvc := authapp.NewService(creds, authinfra.NewMemoryStore(), sessionTTL)
	if !authSvc.Enabled() {
		log.Printf("đăng nhập: chưa có USN và PASS trong %s — nút đăng nhập sẽ báo lỗi", cfg.EnvFile)
	}
	authHandler := authhttp.NewHandler(authSvc)

	// --- radio ---
	store := radioinfra.NewFileStore(cfg.MusicDir)
	hub := radioinfra.NewHub(cfg.Prebuffer)
	player := radioapp.NewPlayer(store, hub, cfg.Shuffle)
	player.SetNormalizer(radioinfra.NormalizeMP3)
	space := disk.NewChecker(cfg.MusicDir, cfg.MinFreeBytes)

	statusRoom := ws.NewRoom(func() []byte { return radiohttp.StatusJSON(player, false) })
	player.SetOnChange(statusRoom.Broadcast)
	hub.SetOnChange(statusRoom.Broadcast)

	var libraryRoom *ws.Room
	library := radioapp.NewLibrary(store, space, func() {
		if libraryRoom != nil {
			libraryRoom.Broadcast()
		}
	})
	libraryRoom = ws.NewRoom(func() []byte { return radiohttp.LibraryJSON(library) })

	go player.Run(ctx)

	// --- download ---
	fetcher := ytdlp.NewYTDLP(cfg.YTDLP, cfg.MusicDir, cfg.MaxMinutes)
	downloader := downloadapp.NewService(fetcher, player, library, library)
	var jobsRoom *ws.Room
	jobsRoom = ws.NewRoom(func() []byte { return downloadhttp.JobsJSON(downloader) })
	downloader.SetOnChange(ws.Throttle(jobsRoom.Broadcast, 200*time.Millisecond))
	downloader.CleanIncoming()
	if downloader.Available() {
		go downloader.Run(ctx)
		log.Printf("YouTube: đã bật (yt-dlp=%s, tối đa %d phút/video)", cfg.YTDLP, cfg.MaxMinutes)
	} else {
		log.Printf("YouTube: thiếu yt-dlp hoặc ffmpeg trong PATH — /api/v1/downloads sẽ báo lỗi")
	}

	// --- HTTP ---
	mux := http.NewServeMux()
	authHandler.Register(mux)
	radiohttp.NewHandler(player, library, hub, authHandler).Register(mux)
	downloadhttp.NewHandler(downloader, authHandler, cfg.Token).Register(mux)

	mux.HandleFunc("GET /api/v1/ws/status", func(w http.ResponseWriter, r *http.Request) {
		statusRoom.Serve(w, r, func([]byte) []byte { return radiohttp.StatusJSON(player, true) })
	})
	mux.HandleFunc("GET /api/v1/ws/library", func(w http.ResponseWriter, r *http.Request) {
		libraryRoom.Serve(w, r, func([]byte) []byte { return radiohttp.LibraryJSON(library) })
	})
	mux.HandleFunc("GET /api/v1/ws/jobs", func(w http.ResponseWriter, r *http.Request) {
		jobsRoom.Serve(w, r, func([]byte) []byte { return downloadhttp.JobsJSON(downloader) })
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	mux.Handle("/", web.Handler())

	// /library WS: đẩy lại định kỳ để vẫn thấy file được thêm/xoá ngoài app.
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				libraryRoom.Broadcast()
			}
		}
	}()

	return &App{Handler: withCORS(mux, cfg.CORSOrigin)}
}

// withCORS cho phép một origin gọi API kèm cookie (chỉ dùng khi dev frontend riêng).
func withCORS(next http.Handler, origin string) http.Handler {
	if origin == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") == origin {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Token")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
