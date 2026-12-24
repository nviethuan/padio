package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nviethuan/padio/apps/api/internal/disk"
	"github.com/nviethuan/padio/apps/api/internal/radio/app"
	radioinfra "github.com/nviethuan/padio/apps/api/internal/radio/infra"
	"github.com/nviethuan/padio/apps/api/internal/radio/port"
)

func testMP3(frames int) []byte {
	var out []byte
	for i := 0; i < frames; i++ {
		f := make([]byte, 417)
		f[0], f[1], f[2], f[3] = 0xFF, 0xFB, 0x90, 0x00
		out = append(out, f...)
	}
	return out
}

type fakeAuth struct{ ok bool }

func (a *fakeAuth) Require(w http.ResponseWriter, r *http.Request) bool {
	if a.ok {
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"cần đăng nhập"}`))
	return false
}

type fakeSpace struct{ full bool }

func (s fakeSpace) HasSpaceFor(uint64) bool { return !s.full }
func (s fakeSpace) Status() disk.Status     { return disk.Status{Total: 1} }

type radioEnv struct {
	ts     *httptest.Server
	dir    string
	player *app.Player
	hub    *radioinfra.Hub
	auth   *fakeAuth
}

func newRadioEnv(t *testing.T, authOK bool, files ...string) *radioEnv {
	t.Helper()
	dir := t.TempDir()
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), testMP3(2), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store := radioinfra.NewFileStore(dir)
	hub := radioinfra.NewHub(0)
	player := app.NewPlayer(store, hub, false)
	lib := app.NewLibrary(store, disk.NewChecker(dir, 0), nil)
	auth := &fakeAuth{ok: authOK}
	h := NewHandler(player, lib, hub, auth)
	mux := http.NewServeMux()
	h.Register(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return &radioEnv{ts: ts, dir: dir, player: player, hub: hub, auth: auth}
}

func (e *radioEnv) request(t *testing.T, method, path string, body io.Reader, contentType string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, e.ts.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, b
}

func (e *radioEnv) upload(t *testing.T, name string, content []byte) (*http.Response, []byte) {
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
	return e.request(t, http.MethodPost, "/api/v1/tracks", &buf, mw.FormDataContentType())
}

func errorMsg(t *testing.T, body []byte) string {
	t.Helper()
	var m map[string]string
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("body khong phai JSON loi: %s (%v)", body, err)
	}
	return m["error"]
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("hết thời gian chờ điều kiện")
}

func TestListAndLibrary(t *testing.T) {
	env := newRadioEnv(t, true, "a.mp3")

	resp, body := env.request(t, http.MethodGet, "/api/v1/tracks", nil, "")
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != `["a.mp3"]` {
		t.Fatalf("tracks = %d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("Content-Type") != "application/json" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers = %v", resp.Header)
	}

	resp, body = env.request(t, http.MethodGet, "/api/v1/library", nil, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("library = %d %s", resp.StatusCode, body)
	}
	var lib struct {
		Tracks []string `json:"tracks"`
		Disk   struct {
			Total   uint64 `json:"total"`
			MinFree uint64 `json:"minfree"`
		} `json:"disk"`
	}
	if err := json.Unmarshal(body, &lib); err != nil {
		t.Fatalf("library JSON: %v (%s)", err, body)
	}
	if len(lib.Tracks) != 1 || lib.Tracks[0] != "a.mp3" || lib.Disk.Total == 0 || lib.Disk.MinFree != 0 {
		t.Fatalf("library = %+v", lib)
	}

	// library rong phai tra mang [] khong phai null
	emptyDir := t.TempDir()
	emptyStore := radioinfra.NewFileStore(emptyDir)
	emptyLib := app.NewLibrary(emptyStore, disk.NewChecker(emptyDir, 0), nil)
	if got := string(LibraryJSON(emptyLib)); !strings.Contains(got, `"tracks":[]`) {
		t.Fatalf("LibraryJSON rong = %s", got)
	}
	emptyHub := radioinfra.NewHub(0)
	emptyPlayer := app.NewPlayer(emptyStore, emptyHub, false)
	emptyHandler := NewHandler(emptyPlayer, emptyLib, emptyHub, &fakeAuth{ok: true})
	emptyMux := http.NewServeMux()
	emptyHandler.Register(emptyMux)
	emptyTS := httptest.NewServer(emptyMux)
	defer emptyTS.Close()
	resp, err := http.Get(emptyTS.URL + "/api/v1/library")
	if err != nil {
		t.Fatal(err)
	}
	emptyBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(emptyBody), `"tracks":[]`) {
		t.Fatalf("GET library rong = %d %s", resp.StatusCode, emptyBody)
	}

	// StatusJSON cho WebSocket
	if got := string(StatusJSON(emptyPlayer, false)); strings.Contains(got, `"pong"`) || !strings.Contains(got, `"running":true`) {
		t.Fatalf("StatusJSON(false) = %s", got)
	}
	if got := string(StatusJSON(emptyPlayer, true)); !strings.Contains(got, `"pong":true`) {
		t.Fatalf("StatusJSON(true) = %s", got)
	}
}

func TestStatus(t *testing.T) {
	env := newRadioEnv(t, true, "a.mp3")
	resp, body := env.request(t, http.MethodGet, "/api/v1/status", nil, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("CORS = %q, want *", resp.Header.Get("Access-Control-Allow-Origin"))
	}
	if resp.Header.Get("Content-Type") != "application/json" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers = %v", resp.Header)
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("status JSON: %v (%s)", err, body)
	}
	if m["track"] != "" || m["running"] != true || m["position"] != float64(0) ||
		m["duration"] != float64(0) || m["listeners"] != float64(0) {
		t.Fatalf("status = %v", m)
	}
	if _, ok := m["pong"]; ok {
		t.Fatalf("HTTP status khong duoc co pong: %s", body)
	}
}

func TestTrackAudio(t *testing.T) {
	env := newRadioEnv(t, true, "a.mp3")

	req, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/api/v1/tracks/a.mp3/audio", nil)
	req.Header.Set("Range", "bytes=0-9")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || len(body) != 10 {
		t.Fatalf("audio = %d len=%d", resp.StatusCode, len(body))
	}
	if !bytes.Equal(body, testMP3(1)[:10]) {
		t.Fatalf("noi dung audio khong khop")
	}
	if resp.Header.Get("Content-Type") != "audio/mpeg" || resp.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("headers = %v", resp.Header)
	}
	if got := resp.Header.Get("Content-Range"); got != fmt.Sprintf("bytes 0-9/%d", 2*417) {
		t.Fatalf("Content-Range = %q", got)
	}

	resp, _ = env.request(t, http.MethodGet, "/api/v1/tracks/bad.txt/audio", nil, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("audio ten khong hop le = %d, want 404", resp.StatusCode)
	}
	resp, _ = env.request(t, http.MethodGet, "/api/v1/tracks/missing.mp3/audio", nil, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("audio thieu file = %d, want 404", resp.StatusCode)
	}
}

func TestUploadTrack(t *testing.T) {
	t.Run("chua dang nhap", func(t *testing.T) {
		env := newRadioEnv(t, false)
		resp, body := env.upload(t, "a.mp3", testMP3(1))
		if resp.StatusCode != http.StatusUnauthorized || errorMsg(t, body) != "cần đăng nhập" {
			t.Fatalf("upload = %d %s", resp.StatusCode, body)
		}
	})

	env := newRadioEnv(t, true)

	t.Run("thieu file", func(t *testing.T) {
		resp, body := env.upload(t, "", nil)
		if resp.StatusCode != http.StatusBadRequest || errorMsg(t, body) != "thiếu file" {
			t.Fatalf("upload = %d %s", resp.StatusCode, body)
		}
	})

	t.Run("form khong hop le", func(t *testing.T) {
		resp, body := env.request(t, http.MethodPost, "/api/v1/tracks", strings.NewReader("x"), "text/plain")
		if resp.StatusCode != http.StatusBadRequest || errorMsg(t, body) != "file quá lớn hoặc form không hợp lệ" {
			t.Fatalf("upload = %d %s", resp.StatusCode, body)
		}
	})

	t.Run("khong phai mp3", func(t *testing.T) {
		resp, body := env.upload(t, "b.mp3", []byte("hello"))
		if resp.StatusCode != http.StatusBadRequest || errorMsg(t, body) != "không phải file MP3" {
			t.Fatalf("upload = %d %s", resp.StatusCode, body)
		}
	})

	t.Run("ten khong hop le", func(t *testing.T) {
		resp, body := env.upload(t, ".hidden", testMP3(1))
		if resp.StatusCode != http.StatusBadRequest || errorMsg(t, body) != "tên file không hợp lệ" {
			t.Fatalf("upload = %d %s", resp.StatusCode, body)
		}
	})

	t.Run("thanh cong va trung ten", func(t *testing.T) {
		resp, body := env.upload(t, "Beat It", testMP3(2))
		if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"name":"Beat It.mp3"`) {
			t.Fatalf("upload = %d %s", resp.StatusCode, body)
		}
		if _, err := os.Stat(filepath.Join(env.dir, "Beat It.mp3")); err != nil {
			t.Fatalf("file chua duoc luu: %v", err)
		}
		resp, body = env.upload(t, "Beat It", testMP3(2))
		if resp.StatusCode != http.StatusConflict || errorMsg(t, body) != "bài này đã có trong folder" {
			t.Fatalf("upload trung = %d %s", resp.StatusCode, body)
		}
	})

	t.Run("o dia day", func(t *testing.T) {
		dir := t.TempDir()
		store := radioinfra.NewFileStore(dir)
		hub := radioinfra.NewHub(0)
		player := app.NewPlayer(store, hub, false)
		lib := app.NewLibrary(store, fakeSpace{full: true}, nil)
		h := NewHandler(player, lib, hub, &fakeAuth{ok: true})
		mux := http.NewServeMux()
		h.Register(mux)
		ts := httptest.NewServer(mux)
		defer ts.Close()

		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "x.mp3")
		_, _ = fw.Write(testMP3(1))
		_ = mw.Close()
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tracks", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusInsufficientStorage || errorMsg(t, body) != disk.ErrFull.Error() {
			t.Fatalf("upload = %d %s", resp.StatusCode, body)
		}
	})
}

func TestRenameTrack(t *testing.T) {
	env := newRadioEnv(t, true, "a.mp3", "b.mp3")

	env.auth.ok = false
	resp, body := env.request(t, http.MethodPut, "/api/v1/tracks/a.mp3", strings.NewReader(`{"name":"c"}`), "application/json")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("rename chua dang nhap = %d %s", resp.StatusCode, body)
	}
	env.auth.ok = true

	resp, body = env.request(t, http.MethodPut, "/api/v1/tracks/bad.txt", strings.NewReader(`{"name":"c"}`), "application/json")
	if resp.StatusCode != http.StatusBadRequest || errorMsg(t, body) != "tên bài không hợp lệ" {
		t.Fatalf("rename ten cu sai = %d %s", resp.StatusCode, body)
	}
	resp, body = env.request(t, http.MethodPut, "/api/v1/tracks/missing.mp3", strings.NewReader(`{"name":"c"}`), "application/json")
	if resp.StatusCode != http.StatusNotFound || errorMsg(t, body) != "không tìm thấy bài" {
		t.Fatalf("rename thieu bai = %d %s", resp.StatusCode, body)
	}
	resp, body = env.request(t, http.MethodPut, "/api/v1/tracks/a.mp3", strings.NewReader(`{`), "application/json")
	if resp.StatusCode != http.StatusBadRequest || errorMsg(t, body) != "body không hợp lệ" {
		t.Fatalf("rename body sai = %d %s", resp.StatusCode, body)
	}
	resp, body = env.request(t, http.MethodPut, "/api/v1/tracks/a.mp3", strings.NewReader(`{"name":".hidden"}`), "application/json")
	if resp.StatusCode != http.StatusBadRequest || errorMsg(t, body) != "tên mới không hợp lệ" {
		t.Fatalf("rename ten moi sai = %d %s", resp.StatusCode, body)
	}
	resp, body = env.request(t, http.MethodPut, "/api/v1/tracks/a.mp3", strings.NewReader(`{"name":"b"}`), "application/json")
	if resp.StatusCode != http.StatusConflict || errorMsg(t, body) != "đã có bài trùng tên" {
		t.Fatalf("rename trung ten = %d %s", resp.StatusCode, body)
	}
	resp, body = env.request(t, http.MethodPut, "/api/v1/tracks/a.mp3", strings.NewReader(`{"name":"a.mp3"}`), "application/json")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"name":"a.mp3"`) {
		t.Fatalf("rename cung ten = %d %s", resp.StatusCode, body)
	}
	resp, body = env.request(t, http.MethodPut, "/api/v1/tracks/a.mp3", strings.NewReader(`{"name":"Beat It"}`), "application/json")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"name":"Beat It.mp3"`) {
		t.Fatalf("rename = %d %s", resp.StatusCode, body)
	}
	if _, err := os.Stat(filepath.Join(env.dir, "Beat It.mp3")); err != nil {
		t.Fatalf("file moi: %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.dir, "a.mp3")); !os.IsNotExist(err) {
		t.Fatalf("file cu con ton tai: %v", err)
	}
}

func TestDeleteTrack(t *testing.T) {
	env := newRadioEnv(t, true, "a.mp3")

	env.auth.ok = false
	resp, body := env.request(t, http.MethodDelete, "/api/v1/tracks/a.mp3", nil, "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("delete chua dang nhap = %d %s", resp.StatusCode, body)
	}
	env.auth.ok = true

	resp, body = env.request(t, http.MethodDelete, "/api/v1/tracks/bad.txt", nil, "")
	if resp.StatusCode != http.StatusBadRequest || errorMsg(t, body) != "tên bài không hợp lệ" {
		t.Fatalf("delete ten sai = %d %s", resp.StatusCode, body)
	}
	resp, body = env.request(t, http.MethodDelete, "/api/v1/tracks/missing.mp3", nil, "")
	if resp.StatusCode != http.StatusNotFound || errorMsg(t, body) != "không tìm thấy bài" {
		t.Fatalf("delete thieu = %d %s", resp.StatusCode, body)
	}
	resp, body = env.request(t, http.MethodDelete, "/api/v1/tracks/a.mp3", nil, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("delete = %d %s", resp.StatusCode, body)
	}
	if _, err := os.Stat(filepath.Join(env.dir, "a.mp3")); !os.IsNotExist(err) {
		t.Fatalf("file chua bi xoa: %v", err)
	}
	resp, _ = env.request(t, http.MethodDelete, "/api/v1/tracks/a.mp3", nil, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("delete lan 2 = %d, want 404", resp.StatusCode)
	}
}

func TestRadioControls(t *testing.T) {
	env := newRadioEnv(t, true, "a.mp3")

	env.auth.ok = false
	routes := []string{
		"/api/v1/radio/start",
		"/api/v1/radio/stop",
		"/api/v1/radio/next",
		"/api/v1/radio/prev",
		"/api/v1/radio/play",
	}
	for _, path := range routes {
		resp, _ := env.request(t, http.MethodPost, path, nil, "")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s chua dang nhap = %d, want 401", path, resp.StatusCode)
		}
	}
	env.auth.ok = true

	// stop
	resp, body := env.request(t, http.MethodPost, "/api/v1/radio/stop", nil, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"running":false`) {
		t.Fatalf("stop = %d %s", resp.StatusCode, body)
	}
	if env.player.IsRunning() {
		t.Fatal("player phai dung")
	}

	// next/prev/play khi dang dung -> 409
	for _, path := range []string{"/api/v1/radio/next", "/api/v1/radio/prev", "/api/v1/radio/play"} {
		var r io.Reader
		if strings.HasSuffix(path, "/play") {
			r = strings.NewReader(`{"name":"a"}`)
		}
		resp, body = env.request(t, http.MethodPost, path, r, "application/json")
		if resp.StatusCode != http.StatusConflict || errorMsg(t, body) != "radio đang dừng" {
			t.Fatalf("%s khi dung = %d %s", path, resp.StatusCode, body)
		}
	}

	// start
	resp, body = env.request(t, http.MethodPost, "/api/v1/radio/start", nil, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"running":true`) {
		t.Fatalf("start = %d %s", resp.StatusCode, body)
	}
	if !env.player.IsRunning() {
		t.Fatal("player phai chay")
	}

	// next, prev
	for _, path := range []string{"/api/v1/radio/next", "/api/v1/radio/prev"} {
		resp, body = env.request(t, http.MethodPost, path, nil, "")
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
			t.Fatalf("%s = %d %s", path, resp.StatusCode, body)
		}
	}

	// play: body sai, ten sai, thieu bai, thanh cong
	resp, body = env.request(t, http.MethodPost, "/api/v1/radio/play", strings.NewReader(`{`), "application/json")
	if resp.StatusCode != http.StatusBadRequest || errorMsg(t, body) != "body không hợp lệ" {
		t.Fatalf("play body sai = %d %s", resp.StatusCode, body)
	}
	resp, body = env.request(t, http.MethodPost, "/api/v1/radio/play", strings.NewReader(`{"name":".hidden"}`), "application/json")
	if resp.StatusCode != http.StatusBadRequest || errorMsg(t, body) != "tên bài không hợp lệ" {
		t.Fatalf("play ten sai = %d %s", resp.StatusCode, body)
	}
	resp, body = env.request(t, http.MethodPost, "/api/v1/radio/play", strings.NewReader(`{"name":"missing"}`), "application/json")
	if resp.StatusCode != http.StatusNotFound || errorMsg(t, body) != "không tìm thấy bài" {
		t.Fatalf("play thieu bai = %d %s", resp.StatusCode, body)
	}
	resp, body = env.request(t, http.MethodPost, "/api/v1/radio/play", strings.NewReader(`{"name":"a"}`), "application/json")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("play = %d %s", resp.StatusCode, body)
	}
}

func TestStream(t *testing.T) {
	env := newRadioEnv(t, true, "a.mp3")
	resp, err := http.Get(env.ts.URL + "/api/v1/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream = %d", resp.StatusCode)
	}
	if resp.Header.Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("Content-Type = %q", resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("Cache-Control") != "no-cache, no-store" {
		t.Fatalf("Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("CORS = %q", resp.Header.Get("Access-Control-Allow-Origin"))
	}
	if resp.Header.Get("Connection") != "keep-alive" {
		t.Fatalf("Connection = %q", resp.Header.Get("Connection"))
	}

	waitFor(t, func() bool { return env.hub.Listeners() == 1 })
	env.hub.Broadcast(port.Chunk{Data: []byte("abc"), Dur: 10 * time.Millisecond})
	buf := make([]byte, 3)
	if _, err := io.ReadFull(resp.Body, buf); err != nil {
		t.Fatalf("doc stream: %v", err)
	}
	if string(buf) != "abc" {
		t.Fatalf("du lieu stream = %q", buf)
	}

	// radio dung: hub gui nil -> stream dong
	env.hub.StopAll()
	if _, err := io.ReadAll(resp.Body); err != nil {
		t.Fatalf("doc het stream: %v", err)
	}
	waitFor(t, func() bool { return env.hub.Listeners() == 0 })
}
