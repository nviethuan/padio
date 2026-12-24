package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, http.StatusCreated, map[string]string{"name": "a.mp3"})
	res := rec.Result()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", res.StatusCode)
	}
	if got := res.Header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	var m map[string]string
	if err := json.NewDecoder(res.Body).Decode(&m); err != nil || m["name"] != "a.mp3" {
		t.Fatalf("body = %v err=%v", m, err)
	}
}

func TestWriteError(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, http.StatusUnauthorized, "cần đăng nhập")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	var m map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || m["error"] != "cần đăng nhập" {
		t.Fatalf("body = %s err=%v", rec.Body.String(), err)
	}
}

func TestDecodeJSON(t *testing.T) {
	type body struct {
		Name string `json:"name"`
	}

	t.Run("hop le", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"abc"}`))
		var v body
		if err := DecodeJSON(rec, req, 100, &v); err != nil || v.Name != "abc" {
			t.Fatalf("v = %+v err=%v", v, err)
		}
	})

	t.Run("khong hop le", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{`))
		var v body
		if err := DecodeJSON(rec, req, 100, &v); err == nil {
			t.Fatal("JSON hong phai tra loi")
		}
	})

	t.Run("body rong", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(""))
		var v body
		if err := DecodeJSON(rec, req, 100, &v); err == nil {
			t.Fatal("body rong phai tra loi")
		}
	})

	t.Run("qua gioi han", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"abcdef"}`))
		var v body
		if err := DecodeJSON(rec, req, 5, &v); err == nil {
			t.Fatal("body qua gioi han phai tra loi")
		}
	})
}
