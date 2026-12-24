package http

import (
	"errors"
	"net/http"

	"github.com/nviethuan/realnet/apps/api/internal/auth/app"
	"github.com/nviethuan/realnet/apps/api/internal/platform/httpx"
)

// SessionCookie là tên cookie giữ token phiên đăng nhập.
const SessionCookie = "radio_session"

// Handler phục vụ các API đăng nhập.
type Handler struct {
	svc *app.Service
}

// NewHandler tạo Handler từ Service.
func NewHandler(svc *app.Service) *Handler { return &Handler{svc: svc} }

// Register gắn các route auth vào mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/login", h.Login)
	mux.HandleFunc("POST /api/v1/auth/logout", h.Logout)
	mux.HandleFunc("GET /api/v1/auth/me", h.Me)
}

func (h *Handler) token(r *http.Request) string {
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

// LoggedIn cho biết request có phiên đăng nhập hợp lệ không.
func (h *Handler) LoggedIn(r *http.Request) bool {
	return h.svc.Validate(h.token(r))
}

// Require ghi lỗi 401 nếu chưa đăng nhập; trả true khi đã đăng nhập.
func (h *Handler) Require(w http.ResponseWriter, r *http.Request) bool {
	if h.LoggedIn(r) {
		return true
	}
	httpx.WriteError(w, http.StatusUnauthorized, "cần đăng nhập")
	return false
}

// Login xử lý POST /api/v1/auth/login.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := httpx.DecodeJSON(w, r, 4096, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "body không hợp lệ")
		return
	}
	tok, err := h.svc.Login(body.Username, body.Password)
	if err != nil {
		switch {
		case errors.Is(err, app.ErrDisabled):
			httpx.WriteError(w, http.StatusServiceUnavailable, err.Error())
		case errors.Is(err, app.ErrInvalidCredentials):
			httpx.WriteError(w, http.StatusUnauthorized, err.Error())
		default:
			httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(h.svc.TTL().Seconds()),
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Logout xoá phiên hiện tại và cookie.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	h.svc.Logout(h.token(r))
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Me cho biết client đang đăng nhập hay không.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"loggedIn": h.LoggedIn(r)})
}
