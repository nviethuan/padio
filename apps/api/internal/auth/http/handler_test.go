package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nviethuan/padio/apps/api/internal/auth/app"
	"github.com/nviethuan/padio/apps/api/internal/auth/domain"
)

type fakeStore struct {
	tokens    map[string]bool
	createErr error
	deleted   []string
}

func newFakeStore() *fakeStore { return &fakeStore{tokens: map[string]bool{}} }

func (f *fakeStore) Create(time.Duration) (string, error) {
	if f.createErr != nil {
		return "", f.createErr
	}
	f.tokens["tok-1"] = true
	return "tok-1", nil
}

func (f *fakeStore) Valid(token string) bool { return f.tokens[token] }

func (f *fakeStore) Delete(token string) {
	delete(f.tokens, token)
	f.deleted = append(f.deleted, token)
}

const testTTL = 2 * time.Hour

func newAuthServer(t *testing.T, creds domain.Credentials, store *fakeStore) *httptest.Server {
	t.Helper()
	svc := app.NewService(creds, store, testTTL)
	h := NewHandler(svc)
	mux := http.NewServeMux()
	h.Register(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func doAuthRequest(t *testing.T, ts *httptest.Server, method, path, body string, cookie *http.Cookie) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, ts.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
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

func TestLoginSuccess(t *testing.T) {
	store := newFakeStore()
	ts := newAuthServer(t, domain.Credentials{Username: "admin", Password: "secret"}, store)

	resp, body := doAuthRequest(t, ts, http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"secret"}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login = %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("body = %s", body)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("so cookie = %d, want 1", len(cookies))
	}
	c := cookies[0]
	if c.Name != SessionCookie || c.Value != "tok-1" {
		t.Fatalf("cookie = %s=%q", c.Name, c.Value)
	}
	if c.Path != "/" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("thuoc tinh cookie = %+v", c)
	}
	if c.MaxAge != int(testTTL.Seconds()) {
		t.Fatalf("MaxAge = %d, want %d", c.MaxAge, int(testTTL.Seconds()))
	}
}

func TestLoginErrors(t *testing.T) {
	creds := domain.Credentials{Username: "admin", Password: "secret"}

	t.Run("body khong hop le", func(t *testing.T) {
		ts := newAuthServer(t, creds, newFakeStore())
		resp, body := doAuthRequest(t, ts, http.MethodPost, "/api/v1/auth/login", `{`, nil)
		if resp.StatusCode != http.StatusBadRequest || errorMsg(t, body) != "body không hợp lệ" {
			t.Fatalf("login = %d %s", resp.StatusCode, body)
		}
	})

	t.Run("sai thong tin", func(t *testing.T) {
		ts := newAuthServer(t, creds, newFakeStore())
		resp, body := doAuthRequest(t, ts, http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"bad"}`, nil)
		if resp.StatusCode != http.StatusUnauthorized || errorMsg(t, body) != app.ErrInvalidCredentials.Error() {
			t.Fatalf("login = %d %s", resp.StatusCode, body)
		}
	})

	t.Run("loi tao phien", func(t *testing.T) {
		store := newFakeStore()
		store.createErr = errors.New("het bo nho")
		ts := newAuthServer(t, creds, store)
		resp, body := doAuthRequest(t, ts, http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"secret"}`, nil)
		if resp.StatusCode != http.StatusInternalServerError || errorMsg(t, body) != app.ErrSessionCreate.Error() {
			t.Fatalf("login = %d %s", resp.StatusCode, body)
		}
	})

	t.Run("chua cau hinh", func(t *testing.T) {
		ts := newAuthServer(t, domain.Credentials{}, newFakeStore())
		resp, body := doAuthRequest(t, ts, http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"secret"}`, nil)
		if resp.StatusCode != http.StatusServiceUnavailable || errorMsg(t, body) != app.ErrDisabled.Error() {
			t.Fatalf("login = %d %s", resp.StatusCode, body)
		}
	})
}

func TestMeAndRequire(t *testing.T) {
	store := newFakeStore()
	ts := newAuthServer(t, domain.Credentials{Username: "admin", Password: "secret"}, store)

	// chua dang nhap
	resp, body := doAuthRequest(t, ts, http.MethodGet, "/api/v1/auth/me", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"loggedIn":false`) {
		t.Fatalf("me = %d %s", resp.StatusCode, body)
	}

	// dang nhap roi
	resp, body = doAuthRequest(t, ts, http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"secret"}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login = %d %s", resp.StatusCode, body)
	}
	cookie := resp.Cookies()[0]

	resp, body = doAuthRequest(t, ts, http.MethodGet, "/api/v1/auth/me", "", cookie)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"loggedIn":true`) {
		t.Fatalf("me = %d %s", resp.StatusCode, body)
	}

	// Require
	h := NewHandler(app.NewService(domain.Credentials{Username: "u", Password: "p"}, store, testTTL))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if h.Require(rec, req) {
		t.Fatal("Require khong cookie phai tra false")
	}
	if rec.Code != http.StatusUnauthorized || errorMsg(t, rec.Body.Bytes()) != "cần đăng nhập" {
		t.Fatalf("Require = %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookie)
	if !h.Require(rec, req) {
		t.Fatal("Require co cookie hop le phai tra true")
	}
	if answer := h.LoggedIn(req); !answer {
		t.Fatal("LoggedIn phai tra true")
	}
}

func TestLogout(t *testing.T) {
	store := newFakeStore()
	ts := newAuthServer(t, domain.Credentials{Username: "admin", Password: "secret"}, store)

	// khong co cookie: van 200, khong xoa gi
	resp, body := doAuthRequest(t, ts, http.MethodPost, "/api/v1/auth/logout", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("logout = %d %s", resp.StatusCode, body)
	}
	if len(store.deleted) != 0 {
		t.Fatalf("deleted = %v, want rong", store.deleted)
	}

	// co cookie hop le
	store.tokens["tok-1"] = true
	resp, body = doAuthRequest(t, ts, http.MethodPost, "/api/v1/auth/logout", "", &http.Cookie{Name: SessionCookie, Value: "tok-1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logout = %d %s", resp.StatusCode, body)
	}
	if len(store.deleted) != 1 || store.deleted[0] != "tok-1" {
		t.Fatalf("deleted = %v, want [tok-1]", store.deleted)
	}
	// cookie xoa phai het Han
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("so cookie = %d, want 1", len(cookies))
	}
	c := cookies[0]
	if c.Name != SessionCookie || c.Value != "" || c.MaxAge != -1 || c.Path != "/" || !c.HttpOnly {
		t.Fatalf("cookie xoa = %+v", c)
	}
}
