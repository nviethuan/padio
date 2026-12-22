package main

// Đăng nhập bằng USN/PASS đọc từ file .env (hoặc biến môi trường).
// Phiên đăng nhập lưu trong bộ nhớ, gửi qua cookie HttpOnly.

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookie = "radio_session"
	sessionTTL    = 7 * 24 * time.Hour
)

type Auth struct {
	usn, pass string

	mu       sync.Mutex
	sessions map[string]time.Time
}

// loadEnvFile đọc các dòng KEY=VALUE trong file .env.
func loadEnvFile(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if k != "" {
			out[k] = v
		}
	}
	return out
}

// NewAuth đọc USN và PASS từ file .env; nếu thiếu thì lấy từ biến môi trường.
func NewAuth(envFile string) *Auth {
	env := loadEnvFile(envFile)
	usn := env["USN"]
	if usn == "" {
		usn = os.Getenv("USN")
	}
	pass := env["PASS"]
	if pass == "" {
		pass = os.Getenv("PASS")
	}
	return &Auth{usn: usn, pass: pass, sessions: map[string]time.Time{}}
}

func (a *Auth) Enabled() bool { return a.usn != "" && a.pass != "" }

func (a *Auth) LoggedIn(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.sessions[c.Value]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(a.sessions, c.Value)
		return false
	}
	return true
}

// require ghi lỗi 401 nếu chưa đăng nhập; trả true khi đã đăng nhập.
func (a *Auth) require(w http.ResponseWriter, r *http.Request) bool {
	if a.LoggedIn(r) {
		return true
	}
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "cần đăng nhập"})
	return false
}

func (a *Auth) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "dùng POST"})
		return
	}
	if !a.Enabled() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "server chưa đặt USN và PASS trong .env"})
		return
	}
	var body struct {
		USN  string `json:"usn"`
		Pass string `json:"pass"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body không hợp lệ"})
		return
	}
	okU := subtle.ConstantTimeCompare([]byte(body.USN), []byte(a.usn)) == 1
	okP := subtle.ConstantTimeCompare([]byte(body.Pass), []byte(a.pass)) == 1
	if !okU || !okP {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sai USN hoặc PASS"})
		return
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "không tạo được phiên"})
		return
	}
	tok := hex.EncodeToString(b)
	a.mu.Lock()
	a.sessions[tok] = time.Now().Add(sessionTTL)
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *Auth) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "dùng POST"})
		return
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		a.mu.Lock()
		delete(a.sessions, c.Value)
		a.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *Auth) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"loggedIn": a.LoggedIn(r)})
}
