package infra

import (
	"bufio"
	"os"
	"strings"

	"github.com/nviethuan/realnet/apps/api/internal/auth/domain"
)

// CredentialsFromEnv đọc USN và PASS từ file .env; nếu thiếu thì lấy từ biến môi trường.
func CredentialsFromEnv(envFile string, getenv func(string) string) domain.Credentials {
	env := loadEnvFile(envFile)
	usn := env["USN"]
	if usn == "" {
		usn = getenv("USN")
	}
	pass := env["PASS"]
	if pass == "" {
		pass = getenv("PASS")
	}
	return domain.Credentials{Username: usn, Password: pass}
}

// loadEnvFile đọc các dòng KEY=VALUE trong file .env.
func loadEnvFile(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if k != "" {
			out[k] = v
		}
	}
	return out
}
