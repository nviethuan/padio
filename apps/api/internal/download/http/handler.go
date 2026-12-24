package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/nviethuan/realnet/apps/api/internal/disk"
	"github.com/nviethuan/realnet/apps/api/internal/download/app"
	"github.com/nviethuan/realnet/apps/api/internal/platform/httpx"
)

// Auth kiểm tra phiên đăng nhập.
type Auth interface {
	LoggedIn(r *http.Request) bool
}

// Handler phục vụ API tải nhạc từ YouTube.
type Handler struct {
	svc   *app.Service
	auth  Auth
	token string // nếu khác rỗng, chấp nhận thêm header X-Token
}

// NewHandler tạo Handler cho bounded context download.
func NewHandler(svc *app.Service, auth Auth, token string) *Handler {
	return &Handler{svc: svc, auth: auth, token: token}
}

// Register gắn các route download vào mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/downloads", h.Add)
	mux.HandleFunc("GET /api/v1/downloads", h.List)
}

// Add nhận link YouTube và xếp vào hàng đợi tải.
func (h *Handler) Add(w http.ResponseWriter, r *http.Request) {
	if !h.auth.LoggedIn(r) && !(h.token != "" && r.Header.Get("X-Token") == h.token) {
		httpx.WriteError(w, http.StatusUnauthorized, "cần đăng nhập")
		return
	}
	if !h.svc.Available() {
		httpx.WriteError(w, http.StatusServiceUnavailable, "server chưa cài yt-dlp hoặc ffmpeg")
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := httpx.DecodeJSON(w, r, 4096, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "body không hợp lệ")
		return
	}
	job, err := h.svc.Add(body.URL)
	if err != nil {
		code := http.StatusBadRequest
		switch {
		case errors.Is(err, disk.ErrFull):
			code = http.StatusInsufficientStorage
		case errors.Is(err, app.ErrQueueFull):
			code = http.StatusTooManyRequests
		}
		httpx.WriteError(w, code, err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, job)
}

// List trả về danh sách job tải.
func (h *Handler) List(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, h.svc.List())
}

// JobsJSON tạo bản tin JSON danh sách job cho WebSocket.
func JobsJSON(svc *app.Service) []byte {
	b, _ := json.Marshal(svc.List())
	return b
}
