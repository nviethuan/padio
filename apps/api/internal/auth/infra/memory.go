package infra

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// MemoryStore lưu phiên đăng nhập trong bộ nhớ (mất khi restart).
type MemoryStore struct {
	mu       sync.Mutex
	sessions map[string]time.Time
}

// NewMemoryStore tạo kho phiên trong bộ nhớ.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{sessions: map[string]time.Time{}}
}

// Create tạo token ngẫu nhiên và lưu với thời hạn ttl.
func (m *MemoryStore) Create(ttl time.Duration) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	m.mu.Lock()
	m.sessions[tok] = time.Now().Add(ttl)
	m.mu.Unlock()
	return tok, nil
}

// Valid kiểm tra token còn hạn không; phiên hết hạn bị xoá.
func (m *MemoryStore) Valid(token string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	exp, ok := m.sessions[token]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(m.sessions, token)
		return false
	}
	return true
}

// Delete xoá phiên theo token.
func (m *MemoryStore) Delete(token string) {
	m.mu.Lock()
	delete(m.sessions, token)
	m.mu.Unlock()
}
