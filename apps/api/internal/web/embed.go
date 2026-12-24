package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// dist là kết quả build tĩnh của frontend (Next.js static export).
//
//go:embed all:dist
var distFS embed.FS

// Handler phục vụ frontend đã build. Nếu chưa build, trả thông báo hướng dẫn.
func Handler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" || name == "." {
			name = "index.html"
		}
		if _, err := fs.Stat(sub, name); err != nil {
			if name == "index.html" {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte("frontend chưa được build. Chạy: make build-web"))
				return
			}
			http.NotFound(w, r)
			return
		}
		if name == "index.html" {
			w.Header().Set("Cache-Control", "no-cache")
		} else if strings.HasPrefix(name, "_next/static/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		r2 := r.Clone(r.Context())
		if name == "index.html" {
			r2.URL.Path = "/"
		} else {
			r2.URL.Path = "/" + name
		}
		files.ServeHTTP(w, r2)
	})
}
