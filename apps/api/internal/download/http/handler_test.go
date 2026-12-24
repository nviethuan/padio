package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/nviethuan/padio/apps/api/internal/disk"
	app "github.com/nviethuan/padio/apps/api/internal/download/app"
	"github.com/nviethuan/padio/apps/api/internal/download/domain"
)

type fakeFetcher struct{ available bool }

func (f *fakeFetcher) Available() bool { return f.available }
func (f *fakeFetcher) CleanIncoming()  {}
func (f *fakeFetcher) Fetch(ctx context.Context, url string, onProgress func(percent int)) (string, error) {
	return "", errors.New("khong dung trong test")
}

type fakeSpace struct{ full bool }

func (s *fakeSpace) HasSpaceFor(uint64) bool { return !s.full }

type fakeEnqueuer struct{}

func (fakeEnqueuer) Enqueue(string) error { return nil }

type fakeNotifier struct{}

func (fakeNotifier) TracksChanged() {}

type fakeAuth struct{ loggedIn bool }

func (a *fakeAuth) LoggedIn(*http.Request) bool { return a.loggedIn }

type dlEnv struct {
	ts    *httptest.Server
	svc   *app.Service
	auth  *fakeAuth
	space *fakeSpace
}

func newDLEnv(t *testing.T, available bool, token string) *dlEnv {
	t.Helper()
	auth := &fakeAuth{}
	space := &fakeSpace{}
	svc := app.NewService(&fakeFetcher{available: available}, fakeEnqueuer{}, space, fakeNotifier{})
	h := NewHandler(svc, auth, token)
	mux := http.NewServeMux()
	h.Register(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return &dlEnv{ts: ts, svc: svc, auth: auth, space: space}
}

func (e *dlEnv) request(t *testing.T, method, path, body string, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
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

func errorMsg(t *testing.T, body []byte) string {
	t.Helper()
	var m map[string]string
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("body khong phai JSON loi: %s (%v)", body, err)
	}
	return m["error"]
}

func TestAddAuthAndAvailability(t *testing.T) {
	// chua dang nhap
	e := newDLEnv(t, true, "")
	resp, body := e.request(t, http.MethodPost, "/api/v1/downloads", `{"url":"https://youtu.be/abc"}`, nil)
	if resp.StatusCode != http.StatusUnauthorized || errorMsg(t, body) != "cần đăng nhập" {
		t.Fatalf("add chua dang nhap = %d %s", resp.StatusCode, body)
	}

	// X-Token sai
	e2 := newDLEnv(t, false, "secret")
	resp, _ = e2.request(t, http.MethodPost, "/api/v1/downloads", `{"url":"https://youtu.be/abc"}`, map[string]string{"X-Token": "wrong"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("X-Token sai = %d, want 401", resp.StatusCode)
	}

	// X-Token dung nhung thieu yt-dlp
	e2.auth.loggedIn = false
	resp, body = e2.request(t, http.MethodPost, "/api/v1/downloads", `{"url":"https://youtu.be/abc"}`, map[string]string{"X-Token": "secret"})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("X-Token dung = %d %s, want 503", resp.StatusCode, body)
	}

	// da dang nhap nhung thieu yt-dlp
	e3 := newDLEnv(t, false, "")
	e3.auth.loggedIn = true
	resp, body = e3.request(t, http.MethodPost, "/api/v1/downloads", `{"url":"https://youtu.be/abc"}`, nil)
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(errorMsg(t, body), "yt-dlp") {
		t.Fatalf("thieu yt-dlp = %d %s", resp.StatusCode, body)
	}
}

func TestAddValidationAndErrors(t *testing.T) {
	t.Run("body khong hop le", func(t *testing.T) {
		e := newDLEnv(t, true, "")
		e.auth.loggedIn = true
		resp, body := e.request(t, http.MethodPost, "/api/v1/downloads", `{`, nil)
		if resp.StatusCode != http.StatusBadRequest || errorMsg(t, body) != "body không hợp lệ" {
			t.Fatalf("add = %d %s", resp.StatusCode, body)
		}
	})

	t.Run("link khong phai YouTube", func(t *testing.T) {
		e := newDLEnv(t, true, "")
		e.auth.loggedIn = true
		resp, body := e.request(t, http.MethodPost, "/api/v1/downloads", `{"url":"https://vimeo.com/1"}`, nil)
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(errorMsg(t, body), "YouTube") {
			t.Fatalf("add = %d %s", resp.StatusCode, body)
		}
	})

	t.Run("o dia day", func(t *testing.T) {
		e := newDLEnv(t, true, "")
		e.auth.loggedIn = true
		e.space.full = true
		resp, body := e.request(t, http.MethodPost, "/api/v1/downloads", `{"url":"https://youtu.be/abc"}`, nil)
		if resp.StatusCode != http.StatusInsufficientStorage || errorMsg(t, body) != disk.ErrFull.Error() {
			t.Fatalf("add = %d %s", resp.StatusCode, body)
		}
	})

	t.Run("hang doi day", func(t *testing.T) {
		e := newDLEnv(t, true, "")
		e.auth.loggedIn = true
		for i := 0; i < 20; i++ {
			resp, body := e.request(t, http.MethodPost, "/api/v1/downloads", `{"url":"https://youtu.be/v`+strconv.Itoa(i)+`"}`, nil)
			if resp.StatusCode != http.StatusAccepted {
				t.Fatalf("add %d = %d %s", i, resp.StatusCode, body)
			}
		}
		resp, body := e.request(t, http.MethodPost, "/api/v1/downloads", `{"url":"https://youtu.be/v20"}`, nil)
		if resp.StatusCode != http.StatusTooManyRequests || errorMsg(t, body) != app.ErrQueueFull.Error() {
			t.Fatalf("add thu 21 = %d %s", resp.StatusCode, body)
		}
	})
}

func TestAddSuccessAndList(t *testing.T) {
	e := newDLEnv(t, true, "")
	e.auth.loggedIn = true

	// List rong
	resp, body := e.request(t, http.MethodGet, "/api/v1/downloads", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list = %d %s", resp.StatusCode, body)
	}
	if strings.TrimSpace(string(body)) != "[]" {
		t.Fatalf("list rong = %s, want []", body)
	}
	if resp.Header.Get("Content-Type") != "application/json" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers = %v", resp.Header)
	}

	// Add
	resp, body = e.request(t, http.MethodPost, "/api/v1/downloads", `{"url":"https://youtu.be/abc"}`, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("add = %d %s", resp.StatusCode, body)
	}
	var job map[string]any
	if err := json.Unmarshal(body, &job); err != nil {
		t.Fatalf("JSON job: %v (%s)", err, body)
	}
	if job["id"] != float64(1) || job["url"] != "https://youtu.be/abc" || job["status"] != domain.StatusQueued || job["progress"] != float64(0) {
		t.Fatalf("job = %v", job)
	}
	if _, ok := job["title"]; ok {
		t.Fatalf("job khong duoc co title: %s", body)
	}
	if _, ok := job["error"]; ok {
		t.Fatalf("job khong duoc co error: %s", body)
	}

	// List co job
	resp, body = e.request(t, http.MethodGet, "/api/v1/downloads", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list = %d %s", resp.StatusCode, body)
	}
	var jobs []domain.Job
	if err := json.Unmarshal(body, &jobs); err != nil || len(jobs) != 1 || jobs[0].ID != 1 {
		t.Fatalf("list = %+v err=%v body=%s", jobs, err, body)
	}

	// JobsJSON
	wsBody := JobsJSON(e.svc)
	var wsJobs []domain.Job
	if err := json.Unmarshal(wsBody, &wsJobs); err != nil || len(wsJobs) != 1 || wsJobs[0].ID != 1 {
		t.Fatalf("JobsJSON = %s err=%v", wsBody, err)
	}
}
