package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerAPI404(t *testing.T) {
	h := Handler()
	for _, path := range []string{"/api/v1/tracks", "/api/v1/status", "/api/v1/ws/status"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s = %d, want 404", path, rec.Code)
		}
	}
}

func TestHandlerRoot(t *testing.T) {
	h := Handler()
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		t.Fatal(err)
	}
	_, statErr := fs.Stat(sub, "index.html")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if statErr != nil {
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("chua build: code = %d, want 503", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "make build-web") {
			t.Fatalf("body = %q", rec.Body.String())
		}
		return
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d", rec.Code)
	}
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	if !strings.Contains(rec.Body.String(), "<html") {
		t.Fatal("body khong phai HTML")
	}

	// /index.html cung tra trang chu
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/index.html", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("GET /index.html = %d cache=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}

func TestHandlerNotFoundAndStatic(t *testing.T) {
	h := Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/khong-ton-tai-xyz", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("duong dan la = %d, want 404", rec.Code)
	}

	// file tinh trong _next/static (neu co) phai duoc cache lau dai
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		t.Fatal(err)
	}
	var asset string
	_ = fs.WalkDir(sub, "_next/static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || asset != "" {
			return nil
		}
		asset = path
		return nil
	})
	if asset == "" {
		return
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/"+asset, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /%s = %d", asset, rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control = %q", got)
	}
}
