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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/nviethuan/realnet/apps/api/internal/platform/config"
)

// testMP3 tạo n frame MPEG1 Layer III 128 kbps, 44100 Hz, stereo.
func testMP3(frames int) []byte {
	var out []byte
	for i := 0; i < frames; i++ {
		f := make([]byte, 417)
		f[0], f[1], f[2], f[3] = 0xFF, 0xFB, 0x90, 0x00
		out = append(out, f...)
	}
	return out
}

func readBody(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("doc body: %v", err)
	}
	return b
}

func doRequest(t *testing.T, c *http.Client, method, url string, body io.Reader, contentType string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("tao request: %v", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	return resp, readBody(t, resp)
}

func TestSmokeHTTPAndWS(t *testing.T) {
	root := t.TempDir()
	envFile := filepath.Join(root, ".env")
	if err := os.WriteFile(envFile, []byte("USN=admin\nPASS=secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	musicDir := filepath.Join(root, "music")
	if err := os.MkdirAll(musicDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(musicDir, "one.mp3"), testMP3(4), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := config.Config{
		MusicDir:   musicDir,
		EnvFile:    envFile,
		YTDLP:      "yt-dlp-not-installed-realnet-test",
		MaxMinutes: 15,
	}
	app := New(ctx, cfg)
	ts := httptest.NewServer(app.Handler)
	defer ts.Close()

	anon := &http.Client{Timeout: 5 * time.Second}
	jar, _ := cookiejar.New(nil)
	authed := &http.Client{Timeout: 5 * time.Second, Jar: jar}

	// healthz
	if resp, body := doRequest(t, anon, http.MethodGet, ts.URL+"/healthz", nil, ""); resp.StatusCode != 200 || string(body) != "ok" {
		t.Fatalf("healthz = %d %q", resp.StatusCode, body)
	}

	// tracks + library
	resp, body := doRequest(t, anon, http.MethodGet, ts.URL+"/api/v1/tracks", nil, "")
	if resp.StatusCode != 200 {
		t.Fatalf("GET tracks = %d %s", resp.StatusCode, body)
	}
	var tracks []string
	if err := json.Unmarshal(body, &tracks); err != nil || len(tracks) != 1 || tracks[0] != "one.mp3" {
		t.Fatalf("tracks = %v err=%v", tracks, err)
	}
	resp, body = doRequest(t, anon, http.MethodGet, ts.URL+"/api/v1/library", nil, "")
	if resp.StatusCode != 200 {
		t.Fatalf("GET library = %d %s", resp.StatusCode, body)
	}
	var lib struct {
		Tracks []string `json:"tracks"`
		Disk   struct {
			Total uint64 `json:"total"`
		} `json:"disk"`
	}
	if err := json.Unmarshal(body, &lib); err != nil || len(lib.Tracks) != 1 || lib.Disk.Total == 0 {
		t.Fatalf("library = %+v err=%v", lib, err)
	}

	// audio file with Range
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/tracks/one.mp3/audio", nil)
	req.Header.Set("Range", "bytes=0-9")
	audioResp, err := anon.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	audioBody := readBody(t, audioResp)
	if audioResp.StatusCode != http.StatusPartialContent || len(audioBody) != 10 {
		t.Fatalf("audio range = %d len=%d", audioResp.StatusCode, len(audioBody))
	}

	// auth
	resp, body = doRequest(t, anon, http.MethodPost, ts.URL+"/api/v1/auth/login", strings.NewReader(`{"username":"admin","password":"bad"}`), "application/json")
	if resp.StatusCode != 401 {
		t.Fatalf("login sai = %d %s", resp.StatusCode, body)
	}
	resp, body = doRequest(t, authed, http.MethodPost, ts.URL+"/api/v1/auth/login", strings.NewReader(`{"username":"admin","password":"secret"}`), "application/json")
	if resp.StatusCode != 200 {
		t.Fatalf("login dung = %d %s", resp.StatusCode, body)
	}
	resp, body = doRequest(t, authed, http.MethodGet, ts.URL+"/api/v1/auth/me", nil, "")
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"loggedIn":true`) {
		t.Fatalf("me = %d %s", resp.StatusCode, body)
	}

	// upload: can dang nhap
	upload := func(c *http.Client, name string, content []byte) (*http.Response, []byte) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, err := mw.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(content)
		_ = mw.Close()
		return doRequest(t, c, http.MethodPost, ts.URL+"/api/v1/tracks", &buf, mw.FormDataContentType())
	}
	if resp, _ := upload(anon, "two.mp3", testMP3(2)); resp.StatusCode != 401 {
		t.Fatalf("upload chua dang nhap = %d", resp.StatusCode)
	}
	if resp, body := upload(authed, "two.mp3", []byte("hello")); resp.StatusCode != 400 {
		t.Fatalf("upload khong phai mp3 = %d %s", resp.StatusCode, body)
	}
	if resp, body := upload(authed, "two.mp3", testMP3(2)); resp.StatusCode != 201 {
		t.Fatalf("upload = %d %s", resp.StatusCode, body)
	}
	if resp, body := upload(authed, "two.mp3", testMP3(2)); resp.StatusCode != 409 {
		t.Fatalf("upload trung ten = %d %s", resp.StatusCode, body)
	}

	// rename + delete
	resp, body = doRequest(t, authed, http.MethodPut, ts.URL+"/api/v1/tracks/two.mp3", strings.NewReader(`{"name":"renamed"}`), "application/json")
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"renamed.mp3"`) {
		t.Fatalf("rename = %d %s", resp.StatusCode, body)
	}
	resp, body = doRequest(t, authed, http.MethodDelete, ts.URL+"/api/v1/tracks/renamed.mp3", nil, "")
	if resp.StatusCode != 200 {
		t.Fatalf("delete = %d %s", resp.StatusCode, body)
	}
	resp, body = doRequest(t, authed, http.MethodDelete, ts.URL+"/api/v1/tracks/renamed.mp3", nil, "")
	if resp.StatusCode != 404 {
		t.Fatalf("delete lan 2 = %d %s", resp.StatusCode, body)
	}

	// status + radio control
	resp, body = doRequest(t, anon, http.MethodGet, ts.URL+"/api/v1/status", nil, "")
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d %s", resp.StatusCode, body)
	}
	var st struct {
		Track   string `json:"track"`
		Running bool   `json:"running"`
	}
	if err := json.Unmarshal(body, &st); err != nil || !st.Running {
		t.Fatalf("status = %+v err=%v", st, err)
	}
	resp, _ = doRequest(t, anon, http.MethodPost, ts.URL+"/api/v1/radio/stop", nil, "")
	if resp.StatusCode != 401 {
		t.Fatalf("stop chua dang nhap = %d", resp.StatusCode)
	}
	resp, body = doRequest(t, authed, http.MethodPost, ts.URL+"/api/v1/radio/stop", nil, "")
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"running":false`) {
		t.Fatalf("stop = %d %s", resp.StatusCode, body)
	}
	resp, _ = doRequest(t, authed, http.MethodPost, ts.URL+"/api/v1/radio/next", nil, "")
	if resp.StatusCode != 409 {
		t.Fatalf("next khi dung = %d", resp.StatusCode)
	}
	resp, body = doRequest(t, authed, http.MethodPost, ts.URL+"/api/v1/radio/start", nil, "")
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"running":true`) {
		t.Fatalf("start = %d %s", resp.StatusCode, body)
	}
	resp, _ = doRequest(t, authed, http.MethodPost, ts.URL+"/api/v1/radio/next", nil, "")
	if resp.StatusCode != 200 {
		t.Fatalf("next = %d", resp.StatusCode)
	}
	resp, _ = doRequest(t, authed, http.MethodPost, ts.URL+"/api/v1/radio/play", strings.NewReader(`{"name":"missing"}`), "application/json")
	if resp.StatusCode != 404 {
		t.Fatalf("play thieu bai = %d", resp.StatusCode)
	}
	resp, _ = doRequest(t, authed, http.MethodPost, ts.URL+"/api/v1/radio/play", strings.NewReader(`{"name":"one"}`), "application/json")
	if resp.StatusCode != 200 {
		t.Fatalf("play = %d", resp.StatusCode)
	}

	// downloads list
	resp, body = doRequest(t, anon, http.MethodGet, ts.URL+"/api/v1/downloads", nil, "")
	if resp.StatusCode != 200 || !strings.HasPrefix(strings.TrimSpace(string(body)), "[") {
		t.Fatalf("downloads = %d %s", resp.StatusCode, body)
	}

	// WebSocket /status: nhan trang thai dau tien, gui ping, nhan pong
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")
	dialer := websocket.DefaultDialer
	conn, _, err := dialer.Dial(wsBase+"/api/v1/ws/status", nil)
	if err != nil {
		t.Fatalf("dial ws status: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, msg, err := conn.ReadMessage(); err != nil {
		t.Fatalf("ws status doc dau: %v", err)
	} else {
		var m map[string]any
		if err := json.Unmarshal(msg, &m); err != nil {
			t.Fatalf("ws status json: %v", err)
		}
		if _, ok := m["running"]; !ok {
			t.Fatalf("ws status thieu running: %s", msg)
		}
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte("ping")); err != nil {
		t.Fatalf("ws status gui ping: %v", err)
	}
	gotPong := false
	for i := 0; i < 10 && !gotPong; i++ {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("ws status doc pong: %v", err)
		}
		var m struct {
			Pong bool `json:"pong"`
		}
		if json.Unmarshal(msg, &m) == nil && m.Pong {
			gotPong = true
		}
	}
	if !gotPong {
		t.Fatal("ws status khong nhan duoc pong")
	}

	// WebSocket /library: nhan danh sach bai + o dia
	conn2, _, err := dialer.Dial(wsBase+"/api/v1/ws/library", nil)
	if err != nil {
		t.Fatalf("dial ws library: %v", err)
	}
	defer conn2.Close()
	_ = conn2.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, msg, err := conn2.ReadMessage(); err != nil {
		t.Fatalf("ws library doc: %v", err)
	} else {
		var m struct {
			Tracks []string `json:"tracks"`
			Disk   struct {
				Total uint64 `json:"total"`
			} `json:"disk"`
		}
		if err := json.Unmarshal(msg, &m); err != nil || len(m.Tracks) != 1 || m.Disk.Total == 0 {
			t.Fatalf("ws library = %+v err=%v msg=%s", m, err, msg)
		}
	}

	// WebSocket /jobs
	conn3, _, err := dialer.Dial(wsBase+"/api/v1/ws/jobs", nil)
	if err != nil {
		t.Fatalf("dial ws jobs: %v", err)
	}
	defer conn3.Close()
	_ = conn3.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, msg, err := conn3.ReadMessage(); err != nil {
		t.Fatalf("ws jobs doc: %v", err)
	} else {
		var jobs []any
		if err := json.Unmarshal(msg, &jobs); err != nil {
			t.Fatalf("ws jobs json: %v msg=%s", err, msg)
		}
	}
}
