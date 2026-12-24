package infra

import (
	"testing"
	"time"
)

func TestMemoryStore(t *testing.T) {
	m := NewMemoryStore()

	tok, err := m.Create(time.Hour)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(tok) != 64 {
		t.Fatalf("token dai %d, want 64", len(tok))
	}
	if !m.Valid(tok) {
		t.Fatal("token moi phai hop le")
	}
	if m.Valid("khong-co") {
		t.Fatal("token la khong hop le")
	}

	tok2, err := m.Create(time.Hour)
	if err != nil {
		t.Fatalf("Create 2: %v", err)
	}
	if tok == tok2 {
		t.Fatal("hai token phai khac nhau")
	}

	m.Delete(tok)
	if m.Valid(tok) {
		t.Fatal("token da xoa khong hop le")
	}
	if !m.Valid(tok2) {
		t.Fatal("token khac khong bi anh huong")
	}

	// token het han
	expired, err := m.Create(-time.Second)
	if err != nil {
		t.Fatalf("Create expired: %v", err)
	}
	if m.Valid(expired) {
		t.Fatal("token het han khong hop le")
	}
}
