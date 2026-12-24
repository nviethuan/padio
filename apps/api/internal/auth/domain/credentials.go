package domain

import "crypto/subtle"

// Credentials là cặp USN/PASS dùng để đăng nhập.
type Credentials struct {
	Username string
	Password string
}

// Enabled cho biết server đã cấu hình đủ USN và PASS chưa.
func (c Credentials) Enabled() bool {
	return c.Username != "" && c.Password != ""
}

// Matches so sánh thông tin đăng nhập theo thời gian hằng số.
func (c Credentials) Matches(username, password string) bool {
	okU := subtle.ConstantTimeCompare([]byte(username), []byte(c.Username)) == 1
	okP := subtle.ConstantTimeCompare([]byte(password), []byte(c.Password)) == 1
	return okU && okP
}
