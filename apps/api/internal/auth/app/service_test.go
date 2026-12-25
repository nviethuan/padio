package app

import (
	"errors"
	"testing"
	"time"

	"github.com/nviethuan/padio/apps/api/internal/auth/domain"
)

type fakeStore struct {
	token     string
	valid     map[string]bool
	deleted   []string
	createErr error
}

func (f *fakeStore) Create(time.Duration) (string, error) {
	if f.createErr != nil {
		return "", f.createErr
	}
	return f.token, nil
}
func (f *fakeStore) Valid(token string) bool { return f.valid[token] }
func (f *fakeStore) Delete(token string) {
	delete(f.valid, token)
	f.deleted = append(f.deleted, token)
}

func TestServiceLogin(t *testing.T) {
	store := &fakeStore{token: "tok-1", valid: map[string]bool{"tok-1": true}}
	svc := NewService(domain.Credentials{Username: "u", Password: "p"}, store, time.Hour)

	if !svc.Enabled() {
		t.Fatal("phai Enabled khi co du USN/PASS")
	}
	if _, err := svc.Login("u", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("sai mat khau: err = %v", err)
	}
	tok, err := svc.Login("u", "p")
	if err != nil || tok != "tok-1" {
		t.Fatalf("dang nhap dung: tok=%q err=%v", tok, err)
	}
	if !svc.Validate(tok) {
		t.Fatal("token moi phai hop le")
	}
	if svc.Validate("") {
		t.Fatal("token rong khong hop le")
	}
	svc.Logout(tok)
	if len(store.deleted) != 1 || store.deleted[0] != tok {
		t.Fatalf("Logout phai xoa token, deleted=%v", store.deleted)
	}
	if svc.Validate(tok) {
		t.Fatal("token da xoa khong con hop le")
	}
}

func TestServiceTTLAndCreateError(t *testing.T) {
	store := &fakeStore{createErr: errors.New("het cho")}
	svc := NewService(domain.Credentials{Username: "u", Password: "p"}, store, 2*time.Hour)
	if svc.TTL() != 2*time.Hour {
		t.Fatalf("TTL = %v, want 2h", svc.TTL())
	}
	if _, err := svc.Login("u", "p"); !errors.Is(err, ErrSessionCreate) {
		t.Fatalf("err = %v, want ErrSessionCreate", err)
	}
	svc.Logout("")
	if len(store.deleted) != 0 {
		t.Fatalf("Logout token rong khong duoc xoa gi, deleted=%v", store.deleted)
	}
}

func TestServiceDisabled(t *testing.T) {
	svc := NewService(domain.Credentials{}, &fakeStore{}, time.Hour)
	if svc.Enabled() {
		t.Fatal("thieu USN/PASS thi khong Enabled")
	}
	if _, err := svc.Login("u", "p"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("err = %v, want ErrDisabled", err)
	}
}
