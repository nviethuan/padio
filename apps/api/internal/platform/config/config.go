package config

import (
	"flag"
	"time"
)

// Config là toàn bộ cấu hình của server, đọc từ cờ dòng lệnh.
type Config struct {
	Addr         string
	MusicDir     string
	Shuffle      bool
	Prebuffer    time.Duration
	YTDLP        string
	MaxMinutes   int
	MinFreeBytes uint64
	Token        string
	EnvFile      string
	CORSOrigin   string
}

// Parse đọc cờ dòng lệnh và trả về cấu hình.
func Parse() Config {
	dir := flag.String("dir", "./music", "folder chứa file .mp3")
	addr := flag.String("addr", ":8080", "địa chỉ lắng nghe")
	shuffle := flag.Bool("shuffle", false, "xáo trộn thứ tự mỗi vòng")
	prebuffer := flag.Duration("prebuffer", 0, "gửi sẵn audio quá khứ cho client mới (vd 1s); 0 = trễ thấp nhất")
	ytdlp := flag.String("ytdlp", "yt-dlp", "đường dẫn hoặc tên lệnh yt-dlp")
	maxMin := flag.Int("maxmin", 15, "độ dài tối đa (phút) của video YouTube được nhận")
	minFreeMB := flag.Int("minfree", 300, "dung lượng trống tối thiểu (MB) để nhận thêm bài mới; 0 = không chặn")
	token := flag.String("token", "", "nếu khác rỗng, /api/v1/downloads còn chấp nhận header X-Token")
	envFile := flag.String("env", ".env", "file chứa USN và PASS để đăng nhập")
	cors := flag.String("cors", "", "origin được phép gọi API cross-origin (chỉ dùng khi dev), vd http://localhost:3000")
	flag.Parse()

	var minFree uint64
	if *minFreeMB > 0 {
		minFree = uint64(*minFreeMB) << 20
	}
	return Config{
		Addr:         *addr,
		MusicDir:     *dir,
		Shuffle:      *shuffle,
		Prebuffer:    *prebuffer,
		YTDLP:        *ytdlp,
		MaxMinutes:   *maxMin,
		MinFreeBytes: minFree,
		Token:        *token,
		EnvFile:      *envFile,
		CORSOrigin:   *cors,
	}
}
