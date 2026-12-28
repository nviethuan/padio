package infra

import (
	"bytes"
	"context"
	"os/exec"
	"time"
)

// NormalizeMP3 chỉ chuyển mã trong bộ nhớ. Bỏ metadata thời lượng của file
// để trình duyệt nhận luồng MP3 liên tục.
func NormalizeMP3(ctx context.Context, data []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "mp3", "-i", "pipe:0",
		"-map", "0:a:0", "-ar", "44100", "-ac", "2", "-c:a", "libmp3lame", "-b:a", "192k",
		"-compression_level", "7", "-write_xing", "0", "-id3v2_version", "0", "-f", "mp3", "pipe:1")
	cmd.Stdin = bytes.NewReader(data)
	return cmd.Output()
}
