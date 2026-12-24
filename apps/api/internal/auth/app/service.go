package app

import (
	"errors"
	"time"

	"github.com/nviethuan/realnet/apps/api/internal/auth/domain"
)

var (
	ErrDisabled           = errors.New("server chưa đặt USN và PASS trong .env")
	ErrInvalidCredentials = errors.New("sai USN hoặc PASS")
	ErrSessionCreate      = errors.New("không tạo được phiên")
)

// SessionStore lưu các phiên đăng nhập đang hoạt động.
type SessionStore interface {
	Create(ttl time.Duration) (string, error)
	Valid(token string) bool
	Delete(token string)
}

// Service xử lý đăng nhập và kiểm tra phiên.
type Service struct {
	creds domain.Credentials
	store SessionStore
	ttl   time.Duration
}

// NewService tạo Service với thông tin đăng nhập, kho phiên và thời hạn phiên.
func NewService(creds domain.Credentials, store SessionStore, ttl time.Duration) *Service {
	return &Service{creds: creds, store: store, ttl: ttl}
}

// Enabled cho biết server đã cấu hình đủ USN và PASS chưa.
func (s *Service) Enabled() bool { return s.creds.Enabled() }

// TTL là thời hạn của một phiên đăng nhập.
func (s *Service) TTL() time.Duration { return s.ttl }

// Login kiểm tra thông tin đăng nhập và trả về token phiên mới.
func (s *Service) Login(username, password string) (string, error) {
	if !s.Enabled() {
		return "", ErrDisabled
	}
	if !s.creds.Matches(username, password) {
		return "", ErrInvalidCredentials
	}
	token, err := s.store.Create(s.ttl)
	if err != nil {
		return "", ErrSessionCreate
	}
	return token, nil
}

// Validate cho biết token còn hợp lệ không.
func (s *Service) Validate(token string) bool {
	if token == "" {
		return false
	}
	return s.store.Valid(token)
}

// Logout xoá phiên ứng với token.
func (s *Service) Logout(token string) {
	if token != "" {
		s.store.Delete(token)
	}
}
