package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/nviethuan/padio/apps/api/internal/platform/config"
)

func startIntegrationApp(t *testing.T, envContent string, files map[string][]byte, mod func(*config.Config)) (*httptest.Server, string, string) {
	t.Helper()
	root := t.TempDir()
	musicDir := filepath.Join(root, "music")
	if err := os.MkdirAll(musicDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(musicDir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	envFile := filepath.Join(root, ".env")
	if err := os.WriteFile(envFile, []byte(envContent), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		MusicDir:   musicDir,
		EnvFile:    envFile,
		YTDLP:      "yt-dlp-khong-ton-tai-realnet-it",
		MaxMinutes: 15,
	}
	if mod != nil {
		mod(&cfg)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	app := New(ctx, cfg)
	ts := httptest.NewServer(app.Handler)
	t.Cleanup(ts.Close)
	return ts, root, musicDir
}

func loginClient(t *testing.T, base string) (*http.Client, *http.Cookie) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Timeout: 5 * time.Second, Jar: jar}
	resp, body := doRequest(t, c, http.MethodPost, base+"/api/v1/auth/login", strings.NewReader(`{"username":"admin","password":"secret"}`), "application/json")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login = %d %s", resp.StatusCode, body)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("so cookie = %d, want 1", len(cookies))
	}
	return c, cookies[0]
}

func uploadFile(t *testing.T, c *http.Client, base, name string, content []byte) (*http.Response, []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if name == "" {
		_ = mw.WriteField("other", "x")
	} else {
		fw, err := mw.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(content)
	}
	_ = mw.Close()
	return doRequest(t, c, http.MethodPost, base+"/api/v1/tracks", &buf, mw.FormDataContentType())
}

func errorText(t *testing.T, body []byte) string {
	t.Helper()
	var m map[string]string
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("body khong phai JSON loi: %s (%v)", body, err)
	}
	return m["error"]
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("het thoi gian cho dieu kien")
}

func dialWS(t *testing.T, ts *httptest.Server, path string) *websocket.Conn {
	t.Helper()
	u := "ws" + strings.TrimPrefix(ts.URL, "http") + path
	c, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", path, err)
	}
	return c
}

func readWSFrame(t *testing.T, c *websocket.Conn) []byte {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := c.ReadMessage()
	if err != nil {
		t.Fatalf("doc WS: %v", err)
	}
	return msg
}

func waitWSFrame(t *testing.T, c *websocket.Conn, timeout time.Duration, ok func([]byte) bool) []byte {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		_ = c.SetReadDeadline(deadline)
		_, msg, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("cho ban tin WS: %v", err)
		}
		if ok(msg) {
			return msg
		}
	}
}

func TestIntegrationAuthLifecycle(t *testing.T) {
	ts, _, _ := startIntegrationApp(t, "USN=admin\nPASS=secret\n", map[string][]byte{"one.mp3": testMP3(2)}, nil)
	base := ts.URL
	anon := &http.Client{Timeout: 5 * time.Second}

	resp, body := doRequest(t, anon, http.MethodGet, base+"/api/v1/auth/me", nil, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"loggedIn":false`) {
		t.Fatalf("me anon = %d %s", resp.StatusCode, body)
	}

	resp, body = doRequest(t, anon, http.MethodPost, base+"/api/v1/auth/login", strings.NewReader(`{"username":"admin","password":"bad"}`), "application/json")
	if resp.StatusCode != http.StatusUnauthorized || errorText(t, body) != "sai USN hoặc PASS" {
		t.Fatalf("login sai = %d %s", resp.StatusCode, body)
	}

	authed, cookie := loginClient(t, base)
	if cookie.Name != "radio_session" || cookie.Value == "" || !cookie.HttpOnly || cookie.Path != "/" || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie = %+v", cookie)
	}
	resp, body = doRequest(t, authed, http.MethodGet, base+"/api/v1/auth/me", nil, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"loggedIn":true`) {
		t.Fatalf("me = %d %s", resp.StatusCode, body)
	}

	protected := []struct {
		method, path, ctype, body string
	}{
		{http.MethodPut, "/api/v1/tracks/one.mp3", "application/json", `{"name":"x"}`},
		{http.MethodDelete, "/api/v1/tracks/one.mp3", "", ""},
		{http.MethodPost, "/api/v1/radio/stop", "", ""},
		{http.MethodPost, "/api/v1/radio/start", "", ""},
		{http.MethodPost, "/api/v1/radio/next", "", ""},
		{http.MethodPost, "/api/v1/radio/prev", "", ""},
		{http.MethodPost, "/api/v1/radio/play", "application/json", `{"name":"one"}`},
		{http.MethodPost, "/api/v1/downloads", "application/json", `{"url":"https://youtu.be/abc"}`},
	}
	for _, p := range protected {
		var r io.Reader
		if p.body != "" {
			r = strings.NewReader(p.body)
		}
		resp, body := doRequest(t, anon, p.method, base+p.path, r, p.ctype)
		if resp.StatusCode != http.StatusUnauthorized || errorText(t, body) != "cần đăng nhập" {
			t.Fatalf("%s %s anon = %d %s", p.method, p.path, resp.StatusCode, body)
		}
	}

	resp, body = doRequest(t, authed, http.MethodPost, base+"/api/v1/auth/logout", nil, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("logout = %d %s", resp.StatusCode, body)
	}
	if clear := resp.Cookies(); len(clear) != 1 || clear[0].Name != "radio_session" || clear[0].Value != "" || clear[0].MaxAge != -1 {
		t.Fatalf("cookie xoa = %+v", resp.Cookies())
	}

	resp, body = doRequest(t, authed, http.MethodGet, base+"/api/v1/auth/me", nil, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"loggedIn":false`) {
		t.Fatalf("me sau logout = %d %s", resp.StatusCode, body)
	}

	// cookie cu khong con hieu luc
	req, _ := http.NewRequest(http.MethodPost, base+"/api/v1/radio/stop", nil)
	req.AddCookie(cookie)
	oldResp, err := anon.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	oldBody := readBody(t, oldResp)
	if oldResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("session cu = %d %s", oldResp.StatusCode, oldBody)
	}
}

func TestIntegrationAuthDisabled(t *testing.T) {
	ts, _, _ := startIntegrationApp(t, "", nil, nil)
	anon := &http.Client{Timeout: 5 * time.Second}

	resp, body := doRequest(t, anon, http.MethodPost, ts.URL+"/api/v1/auth/login", strings.NewReader(`{"username":"admin","password":"secret"}`), "application/json")
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(errorText(t, body), "USN") {
		t.Fatalf("login khi chua cau hinh = %d %s", resp.StatusCode, body)
	}
	resp, body = doRequest(t, anon, http.MethodGet, ts.URL+"/api/v1/auth/me", nil, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"loggedIn":false`) {
		t.Fatalf("me = %d %s", resp.StatusCode, body)
	}
}

func TestIntegrationCORS(t *testing.T) {
	ts, _, _ := startIntegrationApp(t, "USN=admin\nPASS=secret\n", nil, func(c *config.Config) {
		c.CORSOrigin = "http://localhost:3000"
	})
	base := ts.URL
	anon := &http.Client{Timeout: 5 * time.Second}

	req, _ := http.NewRequest(http.MethodGet, base+"/api/v1/tracks", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	resp, err := anon.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tracks = %d %s", resp.StatusCode, body)
	}
	want := map[string]string{
		"Access-Control-Allow-Origin":      "http://localhost:3000",
		"Access-Control-Allow-Credentials": "true",
		"Vary":                             "Origin",
		"Access-Control-Allow-Methods":     "GET, POST, PUT, DELETE, OPTIONS",
		"Access-Control-Allow-Headers":     "Content-Type, X-Token",
	}
	for k, v := range want {
		if got := resp.Header.Get(k); got != v {
			t.Errorf("header %s = %q, want %q", k, got, v)
		}
	}

	req, _ = http.NewRequest(http.MethodOptions, base+"/api/v1/auth/login", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	resp, err = anon.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusNoContent || len(body) != 0 {
		t.Fatalf("preflight = %d %q", resp.StatusCode, body)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("preflight thieu CORS: %v", resp.Header)
	}

	// origin khac khong duoc phep
	req, _ = http.NewRequest(http.MethodGet, base+"/api/v1/tracks", nil)
	req.Header.Set("Origin", "http://evil.example")
	resp, err = anon.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("origin khac = %d CORS=%q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}

	// /status luon cho phep moi origin
	req, _ = http.NewRequest(http.MethodGet, base+"/api/v1/status", nil)
	req.Header.Set("Origin", "http://evil.example")
	resp, err = anon.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("status CORS = %q, want *", resp.Header.Get("Access-Control-Allow-Origin"))
	}
}

func TestIntegrationRadioStreamAndWS(t *testing.T) {
	ts, _, _ := startIntegrationApp(t, "USN=admin\nPASS=secret\n", map[string][]byte{
		"one.mp3": testMP3(12),
		"two.mp3": testMP3(6),
	}, nil)
	base := ts.URL
	authed, _ := loginClient(t, base)
	anon := &http.Client{Timeout: 5 * time.Second}

	// radio tu chay: co bai dang phat
	waitUntil(t, 3*time.Second, func() bool {
		resp, body := doRequest(t, anon, http.MethodGet, base+"/api/v1/status", nil, "")
		if resp.StatusCode != http.StatusOK {
			return false
		}
		var st struct {
			Track   string `json:"track"`
			Running bool   `json:"running"`
		}
		return json.Unmarshal(body, &st) == nil && st.Running && st.Track != ""
	})

	wsConn := dialWS(t, ts, "/api/v1/ws/status")
	defer wsConn.Close()
	var initStatus struct {
		Running bool `json:"running"`
	}
	if err := json.Unmarshal(readWSFrame(t, wsConn), &initStatus); err != nil || !initStatus.Running {
		t.Fatalf("ws status dau = %+v err=%v", initStatus, err)
	}

	// stream nhan frame MP3 that tu player
	streamClient := &http.Client{Timeout: 5 * time.Second}
	sresp, err := streamClient.Get(base + "/api/v1/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer sresp.Body.Close()
	if sresp.StatusCode != http.StatusOK || sresp.Header.Get("Content-Type") != "audio/mpeg" ||
		sresp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("stream = %d headers=%v", sresp.StatusCode, sresp.Header)
	}
	frame := make([]byte, 417)
	if _, err := io.ReadFull(sresp.Body, frame); err != nil {
		t.Fatalf("doc stream: %v", err)
	}
	if frame[0] != 0xFF || frame[1] != 0xFB {
		t.Fatalf("du lieu stream khong phai frame MP3: %x", frame[:4])
	}

	// dung radio -> WS bao running false, stream dong
	resp, body := doRequest(t, authed, http.MethodPost, base+"/api/v1/radio/stop", nil, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"running":false`) {
		t.Fatalf("stop = %d %s", resp.StatusCode, body)
	}
	waitWSFrame(t, wsConn, 3*time.Second, func(msg []byte) bool {
		var st struct {
			Running bool `json:"running"`
		}
		return json.Unmarshal(msg, &st) == nil && !st.Running
	})
	if _, err := io.ReadAll(sresp.Body); err != nil {
		t.Fatalf("stream khong dong sach: %v", err)
	}

	// start -> WS bao running true, radio phat lai
	resp, body = doRequest(t, authed, http.MethodPost, base+"/api/v1/radio/start", nil, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"running":true`) {
		t.Fatalf("start = %d %s", resp.StatusCode, body)
	}
	waitWSFrame(t, wsConn, 3*time.Second, func(msg []byte) bool {
		var st struct {
			Running bool `json:"running"`
		}
		return json.Unmarshal(msg, &st) == nil && st.Running
	})
	waitUntil(t, 3*time.Second, func() bool {
		resp, body := doRequest(t, anon, http.MethodGet, base+"/api/v1/status", nil, "")
		if resp.StatusCode != http.StatusOK {
			return false
		}
		var st struct {
			Track   string `json:"track"`
			Running bool   `json:"running"`
		}
		return json.Unmarshal(body, &st) == nil && st.Running && st.Track != ""
	})

	// dieu khien chuyen bai
	for _, path := range []string{"/api/v1/radio/next", "/api/v1/radio/prev"} {
		resp, body = doRequest(t, authed, http.MethodPost, base+path, nil, "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s = %d %s", path, resp.StatusCode, body)
		}
	}
	resp, body = doRequest(t, authed, http.MethodPost, base+"/api/v1/radio/play", strings.NewReader(`{"name":"two"}`), "application/json")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("play = %d %s", resp.StatusCode, body)
	}

	// ping -> pong
	if err := wsConn.WriteMessage(websocket.TextMessage, []byte("ping")); err != nil {
		t.Fatal(err)
	}
	waitWSFrame(t, wsConn, 3*time.Second, func(msg []byte) bool {
		var m struct {
			Pong bool `json:"pong"`
		}
		return json.Unmarshal(msg, &m) == nil && m.Pong
	})
}

func TestIntegrationLibraryAndWS(t *testing.T) {
	ts, _, musicDir := startIntegrationApp(t, "USN=admin\nPASS=secret\n", map[string][]byte{
		"one.mp3": testMP3(2),
	}, nil)
	base := ts.URL
	authed, _ := loginClient(t, base)

	wsConn := dialWS(t, ts, "/api/v1/ws/library")
	defer wsConn.Close()
	var lib struct {
		Tracks []string `json:"tracks"`
		Disk   struct {
			Total uint64 `json:"total"`
		} `json:"disk"`
	}
	if err := json.Unmarshal(readWSFrame(t, wsConn), &lib); err != nil || len(lib.Tracks) != 1 || lib.Tracks[0] != "one.mp3" || lib.Disk.Total == 0 {
		t.Fatalf("ws library dau = %+v err=%v", lib, err)
	}

	// upload -> WS library co two.mp3
	resp, body := uploadFile(t, authed, base, "two.mp3", testMP3(3))
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"name":"two.mp3"`) {
		t.Fatalf("upload = %d %s", resp.StatusCode, body)
	}
	waitWSFrame(t, wsConn, 3*time.Second, func(msg []byte) bool {
		var l struct {
			Tracks []string `json:"tracks"`
		}
		if json.Unmarshal(msg, &l) != nil {
			return false
		}
		for _, n := range l.Tracks {
			if n == "two.mp3" {
				return true
			}
		}
		return false
	})

	// rename -> WS library doi ten
	resp, body = doRequest(t, authed, http.MethodPut, base+"/api/v1/tracks/two.mp3", strings.NewReader(`{"name":"Beat It"}`), "application/json")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"name":"Beat It.mp3"`) {
		t.Fatalf("rename = %d %s", resp.StatusCode, body)
	}
	waitWSFrame(t, wsConn, 3*time.Second, func(msg []byte) bool {
		var l struct {
			Tracks []string `json:"tracks"`
		}
		if json.Unmarshal(msg, &l) != nil {
			return false
		}
		hasNew, hasOld := false, false
		for _, n := range l.Tracks {
			if n == "Beat It.mp3" {
				hasNew = true
			}
			if n == "two.mp3" {
				hasOld = true
			}
		}
		return hasNew && !hasOld
	})
	if _, err := os.Stat(filepath.Join(musicDir, "Beat It.mp3")); err != nil {
		t.Fatalf("file sau doi ten: %v", err)
	}

	// delete -> WS library chi con one.mp3
	resp, body = doRequest(t, authed, http.MethodDelete, base+"/api/v1/tracks/"+url.PathEscape("Beat It.mp3"), nil, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete = %d %s", resp.StatusCode, body)
	}
	waitWSFrame(t, wsConn, 3*time.Second, func(msg []byte) bool {
		var l struct {
			Tracks []string `json:"tracks"`
		}
		return json.Unmarshal(msg, &l) == nil && len(l.Tracks) == 1 && l.Tracks[0] == "one.mp3"
	})
	if _, err := os.Stat(filepath.Join(musicDir, "Beat It.mp3")); !os.IsNotExist(err) {
		t.Fatalf("file chua bi xoa: %v", err)
	}

	// GET tracks khop voi WS
	resp, body = doRequest(t, authed, http.MethodGet, base+"/api/v1/tracks", nil, "")
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != `["one.mp3"]` {
		t.Fatalf("tracks = %d %s", resp.StatusCode, body)
	}
}

func TestIntegrationValidationAndErrors(t *testing.T) {
	ts, _, _ := startIntegrationApp(t, "USN=admin\nPASS=secret\n", map[string][]byte{
		"one.mp3": testMP3(2),
	}, nil)
	base := ts.URL
	authed, _ := loginClient(t, base)
	anon := &http.Client{Timeout: 5 * time.Second}

	resp, body := uploadFile(t, authed, base, "", nil)
	if resp.StatusCode != http.StatusBadRequest || errorText(t, body) != "thiếu file" {
		t.Fatalf("upload thieu file = %d %s", resp.StatusCode, body)
	}
	resp, body = uploadFile(t, authed, base, "bad.mp3", []byte("hello"))
	if resp.StatusCode != http.StatusBadRequest || errorText(t, body) != "không phải file MP3" {
		t.Fatalf("upload khong phai mp3 = %d %s", resp.StatusCode, body)
	}
	resp, body = uploadFile(t, authed, base, ".hidden", testMP3(1))
	if resp.StatusCode != http.StatusBadRequest || errorText(t, body) != "tên file không hợp lệ" {
		t.Fatalf("upload ten sai = %d %s", resp.StatusCode, body)
	}

	// chua cai yt-dlp -> 503
	resp, body = doRequest(t, authed, http.MethodPost, base+"/api/v1/downloads", strings.NewReader(`{"url":"https://youtu.be/abc"}`), "application/json")
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(errorText(t, body), "yt-dlp") {
		t.Fatalf("downloads thieu yt-dlp = %d %s", resp.StatusCode, body)
	}

	resp, body = doRequest(t, authed, http.MethodPut, base+"/api/v1/tracks/one.mp3", strings.NewReader(`{`), "application/json")
	if resp.StatusCode != http.StatusBadRequest || errorText(t, body) != "body không hợp lệ" {
		t.Fatalf("rename body sai = %d %s", resp.StatusCode, body)
	}
	resp, body = doRequest(t, authed, http.MethodDelete, base+"/api/v1/tracks/missing.mp3", nil, "")
	if resp.StatusCode != http.StatusNotFound || errorText(t, body) != "không tìm thấy bài" {
		t.Fatalf("delete thieu = %d %s", resp.StatusCode, body)
	}
	resp, body = doRequest(t, authed, http.MethodPost, base+"/api/v1/radio/play", strings.NewReader(`{"name":"missing"}`), "application/json")
	if resp.StatusCode != http.StatusNotFound || errorText(t, body) != "không tìm thấy bài" {
		t.Fatalf("play thieu = %d %s", resp.StatusCode, body)
	}

	resp, _ = doRequest(t, anon, http.MethodGet, base+"/api/v1/khong-co", nil, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("endpoint la = %d, want 404", resp.StatusCode)
	}
	resp, _ = doRequest(t, anon, http.MethodGet, base+"/api/v1/tracks/missing.mp3/audio", nil, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("audio thieu = %d, want 404", resp.StatusCode)
	}
}

func TestIntegrationDiskGuard(t *testing.T) {
	const minFree = uint64(1) << 62
	ts, _, _ := startIntegrationApp(t, "USN=admin\nPASS=secret\n", map[string][]byte{
		"one.mp3": testMP3(2),
	}, func(c *config.Config) {
		c.MinFreeBytes = minFree
	})
	base := ts.URL
	authed, _ := loginClient(t, base)
	anon := &http.Client{Timeout: 5 * time.Second}

	resp, body := uploadFile(t, authed, base, "two.mp3", testMP3(2))
	if resp.StatusCode != http.StatusInsufficientStorage || !strings.Contains(errorText(t, body), "sắp đầy") {
		t.Fatalf("upload khi day = %d %s", resp.StatusCode, body)
	}

	// danh sach bai va library van hoat dong
	resp, body = doRequest(t, anon, http.MethodGet, base+"/api/v1/tracks", nil, "")
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != `["one.mp3"]` {
		t.Fatalf("tracks = %d %s", resp.StatusCode, body)
	}
	resp, body = doRequest(t, anon, http.MethodGet, base+"/api/v1/library", nil, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("library = %d %s", resp.StatusCode, body)
	}
	var lib struct {
		Disk struct {
			MinFree uint64 `json:"minfree"`
		} `json:"disk"`
	}
	if err := json.Unmarshal(body, &lib); err != nil || lib.Disk.MinFree != minFree {
		t.Fatalf("library disk = %+v err=%v", lib, err)
	}
}

func TestIntegrationDownloadPipeline(t *testing.T) {
	binDir := t.TempDir()
	ytdlp := filepath.Join(binDir, "yt-dlp-fake")
	script := `#!/bin/sh
dir=""
prev=""
for a in "$@"; do
  if [ "$a" = "--skip-download" ]; then exit 1; fi
  if [ "$prev" = "-P" ]; then dir="${a#home:}"; fi
  prev="$a"
done
mkdir -p "$dir"
: > "$dir/Downloaded Song [xyz].mp3"
printf 'PROG  50.0%%\nPROG 100.0%%\n'
printf '%s\n' "$dir/Downloaded Song [xyz].mp3"
`
	if err := os.WriteFile(ytdlp, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ffmpeg := filepath.Join(binDir, "ffmpeg")
	if err := os.WriteFile(ffmpeg, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	const token = "test-token-123"
	ts, _, musicDir := startIntegrationApp(t, "USN=admin\nPASS=secret\n", map[string][]byte{
		"one.mp3": testMP3(2),
	}, func(c *config.Config) {
		c.YTDLP = ytdlp
		c.Token = token
	})
	base := ts.URL
	authed, _ := loginClient(t, base)

	jobsWS := dialWS(t, ts, "/api/v1/ws/jobs")
	defer jobsWS.Close()
	if first := readWSFrame(t, jobsWS); strings.TrimSpace(string(first)) != "[]" {
		t.Fatalf("jobs WS dau = %s, want []", first)
	}

	// X-Token cho phep them job khong can cookie
	req, _ := http.NewRequest(http.MethodPost, base+"/api/v1/downloads", strings.NewReader(`{"url":"https://youtu.be/abc"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Token", token)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	respBody := readBody(t, resp)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("add job = %d %s", resp.StatusCode, respBody)
	}
	var job struct {
		ID     int    `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(respBody, &job); err != nil || job.ID != 1 || job.Status != "queued" {
		t.Fatalf("job = %+v err=%v", job, err)
	}

	// WS /jobs nhan cap nhat den khi done
	waitWSFrame(t, jobsWS, 5*time.Second, func(msg []byte) bool {
		var jobs []struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(msg, &jobs) != nil || len(jobs) != 1 {
			return false
		}
		return jobs[0].Status == "done"
	})

	// GET downloads tra job done voi title dung
	waitUntil(t, 5*time.Second, func() bool {
		resp, body := doRequest(t, authed, http.MethodGet, base+"/api/v1/downloads", nil, "")
		if resp.StatusCode != http.StatusOK {
			return false
		}
		var jobs []struct {
			Status string `json:"status"`
			Title  string `json:"title"`
		}
		return json.Unmarshal(body, &jobs) == nil && len(jobs) == 1 &&
			jobs[0].Status == "done" && jobs[0].Title == "Downloaded Song [xyz]"
	})

	// file da nam trong folder nhac, hien trong tracks va WS library
	if _, err := os.Stat(filepath.Join(musicDir, "Downloaded Song [xyz].mp3")); err != nil {
		t.Fatalf("file tai ve: %v", err)
	}
	resp, body := doRequest(t, authed, http.MethodGet, base+"/api/v1/tracks", nil, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Downloaded Song [xyz].mp3") {
		t.Fatalf("tracks = %d %s", resp.StatusCode, body)
	}
	libWS := dialWS(t, ts, "/api/v1/ws/library")
	defer libWS.Close()
	if first := readWSFrame(t, libWS); !strings.Contains(string(first), "Downloaded Song [xyz].mp3") {
		t.Fatalf("library WS = %s", first)
	}

	// link khong hop le -> 400
	resp, body = doRequest(t, authed, http.MethodPost, base+"/api/v1/downloads", strings.NewReader(`{"url":"https://vimeo.com/1"}`), "application/json")
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(errorText(t, body), "YouTube") {
		t.Fatalf("add link sai = %d %s", resp.StatusCode, body)
	}
}
