package infra

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nviethuan/padio/apps/api/internal/auth/domain"
)

func writeEnvFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCredentialsFromEnvFile(t *testing.T) {
	p := writeEnvFile(t, ""+
		"# comment\n"+
		"\n"+
		"USN=fileuser\n"+
		"export PASS=\"p@ss=word\"\n"+
		"EMPTY=\n"+
		"BADLINE\n")
	creds := CredentialsFromEnv(p, func(string) string { return "envvalue" })
	if creds.Username != "fileuser" || creds.Password != "p@ss=word" {
		t.Fatalf("creds = %+v", creds)
	}
	if !creds.Enabled() {
		t.Fatal("phai Enabled")
	}
}

func TestCredentialsFromEnvSingleQuote(t *testing.T) {
	p := writeEnvFile(t, "USN='u'\nPASS='p'\n")
	creds := CredentialsFromEnv(p, func(string) string { return "" })
	if creds.Username != "u" || creds.Password != "p" {
		t.Fatalf("creds = %+v", creds)
	}
}

func TestCredentialsFromEnvFallback(t *testing.T) {
	envMap := map[string]string{"USN": "envuser", "PASS": "envpass"}
	getenv := func(k string) string { return envMap[k] }

	// khong co file: lay tu bien moi truong
	creds := CredentialsFromEnv(filepath.Join(t.TempDir(), "khong-co.env"), getenv)
	if creds != (domain.Credentials{Username: "envuser", Password: "envpass"}) {
		t.Fatalf("creds = %+v", creds)
	}

	// file chi co USN: PASS lay tu bien moi truong
	p := writeEnvFile(t, "USN=fileuser\nPASS=\n")
	creds = CredentialsFromEnv(p, getenv)
	if creds.Username != "fileuser" || creds.Password != "envpass" {
		t.Fatalf("creds = %+v", creds)
	}
}

func TestCredentialsFromEnvEmpty(t *testing.T) {
	creds := CredentialsFromEnv(filepath.Join(t.TempDir(), "khong-co.env"), func(string) string { return "" })
	if creds.Enabled() {
		t.Fatalf("creds = %+v, want disabled", creds)
	}
}
