package infra

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nviethuan/realnet/apps/api/internal/download/domain"
)

// incomingDir là folder tạm (nằm trong folder nhạc) cho file đang tải.
// Folder scan không quét folder con nên file tải dở không bao giờ bị phát.
const incomingDir = ".incoming"

// YTDLP tải audio từ YouTube bằng lệnh yt-dlp + ffmpeg.
type YTDLP struct {
	bin    string
	dir    string
	maxMin int
}

// NewYTDLP tạo bộ tải dùng lệnh bin, lưu file vào folder nhạc dir,
// chỉ nhận video dài tối đa maxMin phút.
func NewYTDLP(bin, dir string, maxMin int) *YTDLP {
	return &YTDLP{bin: bin, dir: dir, maxMin: maxMin}
}

// Available cho biết đã cài đủ yt-dlp và ffmpeg chưa.
func (y *YTDLP) Available() bool {
	if _, err := exec.LookPath(y.bin); err != nil {
		return false
	}
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}

// CleanIncoming xoá các file còn sót trong folder tạm .incoming.
// Chỉ gọi khi không có job nào đang tải (lúc khởi động, sau mỗi job).
func (y *YTDLP) CleanIncoming() {
	inc := filepath.Join(y.dir, incomingDir)
	entries, err := os.ReadDir(inc)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if err := os.Remove(filepath.Join(inc, name)); err != nil && !os.IsNotExist(err) {
			log.Printf("không xoá được file tạm %s: %v", name, err)
			continue
		}
		log.Printf("đã dọn file tạm: %s", name)
	}
}

// Fetch tải audio từ link, chuyển thành MP3 và lưu vào folder nhạc.
func (y *YTDLP) Fetch(ctx context.Context, link string, onProgress func(percent int)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()

	inc, err := filepath.Abs(filepath.Join(y.dir, incomingDir))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(inc, 0o755); err != nil {
		return "", err
	}

	args := []string{
		"--no-playlist", "--no-warnings", "--windows-filenames",
		"--match-filter", fmt.Sprintf("!is_live & duration<=%d", y.maxMin*60),
		"-x", "--audio-format", "mp3", "--audio-quality", "128K", // CBR: seek chính xác cho chế độ đồng bộ
		"-P", "home:" + inc, // tải và chuyển đổi trong folder tạm
		"-o", "%(title).70s [%(id)s].%(ext)s", // cắt tên để không vượt giới hạn 255 byte
		"--newline",
		"--progress", // --print làm yt-dlp im lặng; cờ này bật lại dòng tiến độ
		"--progress-template", "download:PROG %(progress._percent_str)s",
		"--print", "after_move:filepath",
		"--", link, // "--" để link không bị hiểu là tuỳ chọn
	}
	cmd := exec.CommandContext(ctx, y.bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	// Đọc stdout theo từng dòng: dòng "PROG x%" là tiến độ, dòng còn lại là đường dẫn file.
	var lastOut string
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "PROG "); ok {
			if p, err := domain.ParsePercent(rest); err == nil && onProgress != nil {
				onProgress(p)
			}
			continue
		}
		lastOut = line
	}
	if err := cmd.Wait(); err != nil {
		return "", fmt.Errorf("yt-dlp: %s", clip(lastLine(stderr.String(), err.Error()), 200))
	}
	path := lastOut
	if path == "" {
		return "", y.inspectSkip(ctx, link)
	}
	if !strings.EqualFold(filepath.Ext(path), ".mp3") {
		return "", errors.New("kết quả không phải file .mp3")
	}
	if _, err := os.Stat(path); err != nil { // yt-dlp có thể in đường dẫn tương đối theo folder tạm
		path = filepath.Join(inc, filepath.Base(path))
		if _, err := os.Stat(path); err != nil {
			return "", err
		}
	}
	// Chuyển file hoàn chỉnh ra folder nhạc (cùng ổ phiên bản, rename là nguyên tử).
	dest := filepath.Join(y.dir, filepath.Base(path))
	if err := os.Rename(path, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// inspectSkip tìm lý do yt-dlp bỏ qua video (khi không tải được file nào).
// Chỉ gọi khi tải thất bại; lỗi của lần dò này thì trả về câu báo chung.
func (y *YTDLP) inspectSkip(ctx context.Context, link string) error {
	generic := errors.New("không tải được (video quá dài, đang live, hoặc bị chặn)")
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, y.bin,
		"--no-playlist", "--no-warnings", "--skip-download",
		"--print", "%(duration)s|%(is_live)s", "--", link)
	out, err := cmd.Output()
	if err != nil {
		return generic
	}
	durStr, liveStr, ok := strings.Cut(lastLine(string(out), ""), "|")
	if !ok {
		return generic
	}
	if strings.EqualFold(strings.TrimSpace(liveStr), "true") {
		return errors.New("video đang live, không tải được")
	}
	secs, err := strconv.ParseFloat(strings.TrimSpace(durStr), 64)
	if err == nil && secs > float64(y.maxMin*60) {
		return fmt.Errorf("video dài %s, vượt giới hạn %d phút", domain.FormatDuration(int(secs+0.5)), y.maxMin)
	}
	return generic
}

func lastLine(s, def string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return def
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
