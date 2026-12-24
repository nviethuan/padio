package http

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/nviethuan/realnet/apps/api/internal/disk"
	"github.com/nviethuan/realnet/apps/api/internal/platform/httpx"
	"github.com/nviethuan/realnet/apps/api/internal/radio/app"
	"github.com/nviethuan/realnet/apps/api/internal/radio/domain"
	"github.com/nviethuan/realnet/apps/api/internal/radio/port"
)

// Auth kiểm tra quyền đăng nhập cho các route cần bảo vệ.
type Auth interface {
	Require(w http.ResponseWriter, r *http.Request) bool
}

// Handler phục vụ API radio và stream.
type Handler struct {
	player  *app.Player
	library *app.Library
	stream  port.Broadcaster
	auth    Auth
}

// NewHandler tạo Handler cho bounded context radio.
func NewHandler(player *app.Player, library *app.Library, stream port.Broadcaster, auth Auth) *Handler {
	return &Handler{player: player, library: library, stream: stream, auth: auth}
}

// Register gắn các route radio vào mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/stream", h.Stream)
	mux.HandleFunc("GET /api/v1/tracks", h.ListTracks)
	mux.HandleFunc("POST /api/v1/tracks", h.UploadTrack)
	mux.HandleFunc("PUT /api/v1/tracks/{name}", h.RenameTrack)
	mux.HandleFunc("DELETE /api/v1/tracks/{name}", h.DeleteTrack)
	mux.HandleFunc("GET /api/v1/tracks/{name}/audio", h.TrackAudio)
	mux.HandleFunc("GET /api/v1/status", h.Status)
	mux.HandleFunc("GET /api/v1/library", h.Library)
	mux.HandleFunc("POST /api/v1/radio/start", h.RadioStart)
	mux.HandleFunc("POST /api/v1/radio/stop", h.RadioStop)
	mux.HandleFunc("POST /api/v1/radio/next", func(w http.ResponseWriter, r *http.Request) { h.jump(w, r, domain.JumpNext) })
	mux.HandleFunc("POST /api/v1/radio/prev", func(w http.ResponseWriter, r *http.Request) { h.jump(w, r, domain.JumpPrev) })
	mux.HandleFunc("POST /api/v1/radio/play", func(w http.ResponseWriter, r *http.Request) { h.jump(w, r, domain.JumpTrack) })
}

// Stream phát audio/mpeg liên tục cho mọi client đang nghe.
func (h *Handler) Stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		httpx.WriteError(w, http.StatusInternalServerError, "streaming không được hỗ trợ")
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(http.StatusOK)
	fl.Flush()

	ch, cancel := h.stream.Subscribe()
	defer cancel()

	for {
		select {
		case <-r.Context().Done():
			return
		case c := <-ch:
			if len(c) == 0 { // radio dừng: đóng stream
				return
			}
			if _, err := w.Write(c); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

// TrackAudio phục vụ file mp3 gốc (có Range) để client seek tới đúng vị trí.
func (h *Handler) TrackAudio(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !domain.ValidTrackName(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, h.library.TrackPath(name))
}

// ListTracks trả về danh sách tên bài.
func (h *Handler) ListTracks(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, h.library.Names())
}

// UploadTrack nhận file .mp3 tải lên (cần đăng nhập).
func (h *Handler) UploadTrack(w http.ResponseWriter, r *http.Request) {
	if !h.auth.Require(w, r) {
		return
	}
	// Từ chối sớm, trước khi nhận nội dung file, để không ghi file tạm khi ổ đã đầy.
	if !h.library.HasSpaceFor(0) {
		httpx.WriteError(w, http.StatusInsufficientStorage, disk.ErrFull.Error())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 300<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "file quá lớn hoặc form không hợp lệ")
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "thiếu file")
		return
	}
	defer f.Close()
	name, err := h.library.Upload(hdr.Filename, hdr.Size, f)
	if err != nil {
		switch {
		case errors.Is(err, disk.ErrFull):
			httpx.WriteError(w, http.StatusInsufficientStorage, err.Error())
		case errors.Is(err, domain.ErrInvalidTrackName):
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, domain.ErrTrackExists):
			httpx.WriteError(w, http.StatusConflict, err.Error())
		case errors.Is(err, app.ErrNotMP3):
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
		default:
			log.Printf("upload %s: %v", hdr.Filename, err)
			httpx.WriteError(w, http.StatusInternalServerError, "không lưu được file")
		}
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"name": name})
}

// RenameTrack đổi tên một bài (cần đăng nhập).
func (h *Handler) RenameTrack(w http.ResponseWriter, r *http.Request) {
	if !h.auth.Require(w, r) {
		return
	}
	oldName := r.PathValue("name")
	if !domain.ValidTrackName(oldName) {
		httpx.WriteError(w, http.StatusBadRequest, "tên bài không hợp lệ")
		return
	}
	if !h.library.TrackExists(oldName) {
		httpx.WriteError(w, http.StatusNotFound, "không tìm thấy bài")
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSON(w, r, 4096, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "body không hợp lệ")
		return
	}
	name, err := h.library.Rename(oldName, body.Name)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidTrackName):
			httpx.WriteError(w, http.StatusBadRequest, "tên mới không hợp lệ")
		case errors.Is(err, domain.ErrTrackNotFound):
			httpx.WriteError(w, http.StatusNotFound, "không tìm thấy bài")
		case errors.Is(err, domain.ErrTrackExists):
			httpx.WriteError(w, http.StatusConflict, "đã có bài trùng tên")
		default:
			log.Printf("đổi tên %s: %v", oldName, err)
			httpx.WriteError(w, http.StatusInternalServerError, "không đổi tên được")
		}
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"name": name})
}

// DeleteTrack xoá một bài (cần đăng nhập).
func (h *Handler) DeleteTrack(w http.ResponseWriter, r *http.Request) {
	if !h.auth.Require(w, r) {
		return
	}
	name := r.PathValue("name")
	if err := h.library.Delete(name); err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidTrackName):
			httpx.WriteError(w, http.StatusBadRequest, "tên bài không hợp lệ")
		case errors.Is(err, domain.ErrTrackNotFound):
			httpx.WriteError(w, http.StatusNotFound, "không tìm thấy bài")
		default:
			log.Printf("xoá %s: %v", name, err)
			httpx.WriteError(w, http.StatusInternalServerError, "không xoá được")
		}
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Status trả về trạng thái phát dạng JSON.
func (h *Handler) Status(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	httpx.WriteJSON(w, http.StatusOK, newStatusPayload(h.player.Status(), false))
}

type statusPayload struct {
	app.Status
	Pong bool `json:"pong,omitempty"`
}

func newStatusPayload(st app.Status, pong bool) statusPayload {
	return statusPayload{Status: st, Pong: pong}
}

// StatusJSON tạo bản tin JSON trạng thái cho WebSocket /api/v1/ws/status.
func StatusJSON(p *app.Player, pong bool) []byte {
	b, _ := json.Marshal(newStatusPayload(p.Status(), pong))
	return b
}

type libraryPayload struct {
	Tracks []string    `json:"tracks"`
	Disk   disk.Status `json:"disk"`
}

func (h *Handler) libraryPayload() libraryPayload {
	tracks := h.library.Names()
	if tracks == nil {
		tracks = []string{}
	}
	return libraryPayload{Tracks: tracks, Disk: h.library.DiskStatus()}
}

// Library trả về danh sách bài và tình trạng ổ đĩa.
func (h *Handler) Library(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, h.libraryPayload())
}

// LibraryJSON tạo bản tin JSON danh sách bài + ổ đĩa cho WebSocket.
func LibraryJSON(lib *app.Library) []byte {
	tracks := lib.Names()
	if tracks == nil {
		tracks = []string{}
	}
	b, _ := json.Marshal(libraryPayload{Tracks: tracks, Disk: lib.DiskStatus()})
	return b
}

// RadioStart bật radio (cần đăng nhập).
func (h *Handler) RadioStart(w http.ResponseWriter, r *http.Request) {
	if !h.auth.Require(w, r) {
		return
	}
	h.player.Start()
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"running": true})
}

// RadioStop dừng radio (cần đăng nhập).
func (h *Handler) RadioStop(w http.ResponseWriter, r *http.Request) {
	if !h.auth.Require(w, r) {
		return
	}
	h.player.Stop()
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"running": false})
}

// jump xử lý next / prev / play một bài cụ thể.
func (h *Handler) jump(w http.ResponseWriter, r *http.Request, kind domain.JumpKind) {
	if !h.auth.Require(w, r) {
		return
	}
	if !h.player.IsRunning() {
		httpx.WriteError(w, http.StatusConflict, "radio đang dừng")
		return
	}
	j := domain.Jump{Kind: kind}
	if kind == domain.JumpTrack {
		var body struct {
			Name string `json:"name"`
		}
		if err := httpx.DecodeJSON(w, r, 4096, &body); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "body không hợp lệ")
			return
		}
		name, ok := domain.CleanTrackName(body.Name)
		if !ok {
			httpx.WriteError(w, http.StatusBadRequest, "tên bài không hợp lệ")
			return
		}
		if !h.library.TrackExists(name) {
			httpx.WriteError(w, http.StatusNotFound, "không tìm thấy bài")
			return
		}
		j.Name = name
	}
	h.player.RequestJump(j)
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
