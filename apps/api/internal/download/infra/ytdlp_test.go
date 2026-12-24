package infra

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fakeScript(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAvailable(t *testing.T) {
	y := NewYTDLP("yt-dlp-khong-ton-tai-realnet", t.TempDir(), 15)
	if y.Available() {
		t.Fatal("bin khong ton tai phai tra false")
	}
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		y2 := NewYTDLP("/bin/sh", t.TempDir(), 15)
		if !y2.Available() {
			t.Fatal("co /bin/sh va ffmpeg phai tra true")
		}
	}
}

func TestCleanIncoming(t *testing.T) {
	dir := t.TempDir()
	inc := filepath.Join(dir, incomingDir)
	if err := os.MkdirAll(filepath.Join(inc, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inc, "a.part"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inc, "b.mp4"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}

	y := NewYTDLP("yt-dlp", dir, 15)
	y.CleanIncoming()

	entries, err := os.ReadDir(inc)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "subdir" || !entries[0].IsDir() {
		t.Fatalf("con lai = %v, want chi subdir", entries)
	}

	// folder .incoming khong ton tai: khong panic
	NewYTDLP("yt-dlp", t.TempDir(), 15).CleanIncoming()
}

func TestFetchSuccess(t *testing.T) {
	dir := t.TempDir()
	inc := filepath.Join(dir, incomingDir)
	t.Setenv("FAKE_DIR", inc)
	bin := fakeScript(t, `
for a in "$@"; do
  if [ "$a" = "--skip-download" ]; then exit 1; fi
done
mkdir -p "$FAKE_DIR"
: > "$FAKE_DIR/My Song [abc].mp3"
printf 'PROG  12.5%%\nPROG  55.5%%\nPROG 100.0%%\n'
printf '%s\n' "$FAKE_DIR/My Song [abc].mp3"
`)
	y := NewYTDLP(bin, dir, 15)
	var progress []int
	dest, err := y.Fetch(context.Background(), "https://youtu.be/abc", func(p int) { progress = append(progress, p) })
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	want := filepath.Join(dir, "My Song [abc].mp3")
	if dest != want {
		t.Fatalf("dest = %q, want %q", dest, want)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("file dich: %v", err)
	}
	if _, err := os.Stat(filepath.Join(inc, "My Song [abc].mp3")); !os.IsNotExist(err) {
		t.Fatalf("file khong duoc chuyen khoi .incoming: %v", err)
	}
	if fmt.Sprint(progress) != "[13 56 100]" {
		t.Fatalf("progress = %v", progress)
	}
}

func TestFetchRelativePath(t *testing.T) {
	dir := t.TempDir()
	inc := filepath.Join(dir, incomingDir)
	t.Setenv("FAKE_DIR", inc)
	const name = "realnet-rel-test-98765.mp3"
	bin := fakeScript(t, `
mkdir -p "$FAKE_DIR"
: > "$FAKE_DIR/`+name+`"
printf '%s\n' "`+name+`"
`)
	y := NewYTDLP(bin, dir, 15)
	dest, err := y.Fetch(context.Background(), "https://youtu.be/abc", nil)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if dest != filepath.Join(dir, name) {
		t.Fatalf("dest = %q, want %q", dest, filepath.Join(dir, name))
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("file dich: %v", err)
	}
}

func TestFetchNonMP3(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FAKE_DIR", filepath.Join(dir, incomingDir))
	bin := fakeScript(t, `
mkdir -p "$FAKE_DIR"
: > "$FAKE_DIR/x.webm"
printf '%s\n' "$FAKE_DIR/x.webm"
`)
	y := NewYTDLP(bin, dir, 15)
	_, err := y.Fetch(context.Background(), "https://youtu.be/abc", nil)
	if err == nil || !strings.Contains(err.Error(), "không phải file .mp3") {
		t.Fatalf("err = %v", err)
	}
}

func TestFetchCommandError(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FAKE_DIR", filepath.Join(dir, incomingDir))
	bin := fakeScript(t, `echo "ERROR: boom" >&2; exit 2`)
	y := NewYTDLP(bin, dir, 15)
	_, err := y.Fetch(context.Background(), "https://youtu.be/abc", nil)
	if err == nil || !strings.Contains(err.Error(), "yt-dlp: ERROR: boom") {
		t.Fatalf("err = %v", err)
	}
}

func TestFetchNoOutputInspectSkip(t *testing.T) {
	generic := "không tải được (video quá dài, đang live, hoặc bị chặn)"
	cases := []struct {
		name      string
		skipBody  string
		wantError string
	}{
		{
			name:      "video dang live",
			skipBody:  "printf '0|true\\n'; exit 0",
			wantError: "video đang live, không tải được",
		},
		{
			name:      "video qua dai",
			skipBody:  "printf '3600|false\\n'; exit 0",
			wantError: "video dài 1 giờ 00 phút, vượt giới hạn 15 phút",
		},
		{
			name:      "video ngan nhung bi bo qua",
			skipBody:  "printf '10|false\\n'; exit 0",
			wantError: generic,
		},
		{
			name:      "thieu dau phan cach",
			skipBody:  "printf 'abc\\n'; exit 0",
			wantError: generic,
		},
		{
			name:      "lenh do loi",
			skipBody:  "exit 1",
			wantError: generic,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("FAKE_DIR", filepath.Join(dir, incomingDir))
			bin := fakeScript(t, `
for a in "$@"; do
  if [ "$a" = "--skip-download" ]; then
    `+tc.skipBody+`
  fi
done
exit 0
`)
			y := NewYTDLP(bin, dir, 15)
			_, err := y.Fetch(context.Background(), "https://youtu.be/abc", nil)
			if err == nil || err.Error() != tc.wantError {
				t.Fatalf("err = %v, want %q", err, tc.wantError)
			}
		})
	}
}

func TestLastLine(t *testing.T) {
	if got := lastLine("", "def"); got != "def" {
		t.Fatalf("lastLine rong = %q", got)
	}
	if got := lastLine("a\n\nb\n  \n", "def"); got != "b" {
		t.Fatalf("lastLine = %q, want b", got)
	}
}

func TestClip(t *testing.T) {
	if got := clip("abcdef", 3); got != "abc…" {
		t.Fatalf("clip = %q", got)
	}
	if got := clip("abc", 3); got != "abc" {
		t.Fatalf("clip = %q", got)
	}
	if got := clip("", 2); got != "" {
		t.Fatalf("clip rong = %q", got)
	}
}
