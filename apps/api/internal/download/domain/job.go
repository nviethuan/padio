package domain

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Trạng thái của một job tải.
const (
	StatusQueued      = "queued"
	StatusDownloading = "downloading"
	StatusDone        = "done"
	StatusError       = "error"
)

// Job là một yêu cầu tải audio từ YouTube.
type Job struct {
	ID       int    `json:"id"`
	URL      string `json:"url"`
	Status   string `json:"status"`   // queued | downloading | done | error
	Progress int    `json:"progress"` // phần trăm tải được (0-100), chỉ có nghĩa khi đang tải
	Title    string `json:"title,omitempty"`
	Error    string `json:"error,omitempty"`
}

var ytHosts = map[string]bool{
	"youtube.com": true, "www.youtube.com": true, "m.youtube.com": true,
	"music.youtube.com": true, "youtu.be": true,
}

// ValidateYouTubeURL kiểm tra link chỉ thuộc YouTube và trả về URL đã chuẩn hoá.
func ValidateYouTubeURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !ytHosts[strings.ToLower(u.Hostname())] {
		return "", errors.New("chỉ nhận link YouTube (youtube.com hoặc youtu.be)")
	}
	return u.String(), nil
}

// ParsePercent đổi chuỗi kiểu " 42.3%" (hoặc "42.3%") thành số nguyên 0-100.
func ParsePercent(s string) (int, error) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	p := int(f + 0.5)
	if p < 0 {
		p = 0
	}
	if p > 100 {
		p = 100
	}
	return p, nil
}

// FormatDuration đổi số giây thành chuỗi dễ đọc, ví dụ "39 phút 01 giây".
func FormatDuration(sec int) string {
	if sec < 0 {
		sec = 0
	}
	h, m, s := sec/3600, (sec%3600)/60, sec%60
	switch {
	case h > 0:
		return fmt.Sprintf("%d giờ %02d phút", h, m)
	case m > 0:
		return fmt.Sprintf("%d phút %02d giây", m, s)
	default:
		return fmt.Sprintf("%d giây", s)
	}
}
