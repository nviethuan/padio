package domain

import (
	"errors"
	"path/filepath"
	"strings"
)

var (
	ErrInvalidTrackName = errors.New("tên file không hợp lệ")
	ErrTrackNotFound    = errors.New("không tìm thấy bài")
	ErrTrackExists      = errors.New("bài này đã có trong folder")
	ErrTrackEmpty       = errors.New("file không tồn tại hoặc rỗng")
)

// CleanTrackName chuẩn hoá tên bài: chỉ giữ tên file, thêm .mp3 nếu thiếu.
func CleanTrackName(raw string) (string, bool) {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	name := filepath.Base(raw)
	if name == "" || name == "." || name == "/" || strings.HasPrefix(name, ".") {
		return "", false
	}
	for _, c := range name {
		if c < 0x20 {
			return "", false
		}
	}
	if !strings.EqualFold(filepath.Ext(name), ".mp3") {
		name += ".mp3"
	}
	if name == ".mp3" {
		return "", false
	}
	return name, true
}

// ValidTrackName kiểm tra name là tên file .mp3 hợp lệ (không chứa đường dẫn).
func ValidTrackName(name string) bool {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return false
	}
	if !strings.EqualFold(filepath.Ext(name), ".mp3") {
		return false
	}
	for _, c := range name {
		if c < 0x20 {
			return false
		}
	}
	return true
}
