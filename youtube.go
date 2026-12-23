package main

// Thêm bài từ link YouTube: dùng yt-dlp + ffmpeg để lấy audio, chuyển thành
// MP3 CBR 128 kbps, lưu vào folder nhạc rồi xếp vào hàng đợi "phát tiếp theo".
//
// Yêu cầu: cài sẵn `yt-dlp` và `ffmpeg` trên máy chạy service (nên giữ yt-dlp
// luôn mới: yt-dlp -U). Chỉ dùng cho nội dung bạn có quyền tải/phát; việc tải
// audio từ YouTube có thể vi phạm điều khoản của YouTube.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Job struct {
	ID       int    `json:"id"`
	URL      string `json:"url"`
	Status   string `json:"status"` // queued | downloading | done | error
	Progress int    `json:"progress"` // phần trăm tải được (0-100), chỉ có nghĩa khi đang tải
	Title    string `json:"title,omitempty"`
	Error    string `json:"error,omitempty"`
}

type Downloader struct {
	bin    string // đường dẫn yt-dlp
	dir     string // folder nhạc
	maxMin  int    // giới hạn độ dài video (phút)
	token   string // nếu khác rỗng, /add chấp nhận thêm header X-Token
	auth    *Auth  // phiên đăng nhập
	radio   *Radio
	minFree uint64 // dung lượng trống tối thiểu (byte) để nhận tải mới; 0 = không chặn

	onChange func() // gọi khi danh sách job có thể đã đổi

	in     chan *Job
	mu     sync.Mutex
	jobs   []*Job
	nextID int
}

func NewDownloader(bin, dir string, maxMin int, token string, radio *Radio, auth *Auth, minFree uint64) *Downloader {
	return &Downloader{bin: bin, dir: dir, maxMin: maxMin, token: token, auth: auth, radio: radio, minFree: minFree, in: make(chan *Job, 20)}
}

// SetOnChange đặt hàm được gọi khi danh sách job có thể đã đổi.
func (d *Downloader) SetOnChange(f func()) { d.onChange = f }

func (d *Downloader) changed() {
	if d.onChange != nil {
		d.onChange()
	}
}

func (d *Downloader) Available() bool {
	if _, err := exec.LookPath(d.bin); err != nil {
		return false
	}
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}

var ytHosts = map[string]bool{
	"youtube.com": true, "www.youtube.com": true, "m.youtube.com": true,
	"music.youtube.com": true, "youtu.be": true,
}

func validateYouTubeURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !ytHosts[strings.ToLower(u.Hostname())] {
		return "", errors.New("chỉ nhận link YouTube (youtube.com hoặc youtu.be)")
	}
	return u.String(), nil
}

func (d *Downloader) Add(raw string) (Job, error) {
	u, err := validateYouTubeURL(raw)
	if err != nil {
		return Job{}, err
	}
	if !d.radio.hasSpaceFor(0) {
		return Job{}, errDiskFull
	}
	d.mu.Lock()
	j := &Job{ID: d.nextID + 1, URL: u, Status: "queued"}
	select {
	case d.in <- j:
	default:
		d.mu.Unlock()
		return Job{}, errors.New("hàng đợi tải đang đầy, thử lại sau")
	}
	d.nextID++
	d.jobs = append(d.jobs, j)
	if len(d.jobs) > 20 {
		d.jobs = d.jobs[len(d.jobs)-20:]
	}
	out := *j
	d.mu.Unlock()
	d.changed()
	return out, nil
}

func (d *Downloader) list() []Job {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]Job, 0, len(d.jobs))
	for i := len(d.jobs) - 1; i >= 0; i-- { // mới nhất trước
		out = append(out, *d.jobs[i])
	}
	return out
}

func (d *Downloader) update(j *Job, f func(*Job)) {
	d.mu.Lock()
	f(j)
	d.mu.Unlock()
}

// Run xử lý lần lượt từng job (mỗi lần một video).
func (d *Downloader) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-d.in:
			// Ổ đĩa có thể đã đầy trong lúc chờ job trong hàng đợi.
			if !d.radio.hasSpaceFor(0) {
				log.Printf("không tải %s: ổ đĩa sắp đầy", j.URL)
				d.update(j, func(j *Job) { j.Status, j.Error = "error", errDiskFull.Error() })
				d.changed()
				continue
			}
			d.update(j, func(j *Job) { j.Status, j.Progress = "downloading", 0 })
			d.changed()
			path, err := d.fetch(ctx, j)
			if err != nil {
				log.Printf("tải lỗi %s: %v", j.URL, err)
				msg := err.Error()
				d.update(j, func(j *Job) { j.Status, j.Error = "error", msg })
				d.changed()
				d.cleanIncoming()
				continue
			}
			title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			d.update(j, func(j *Job) { j.Status, j.Title = "done", title })
			d.changed()
			log.Printf("đã tải: %s", filepath.Base(path))
			if err := d.radio.Enqueue(path); err != nil {
				log.Printf("không xếp hàng được %s: %v", filepath.Base(path), err)
			}
			d.cleanIncoming() // dọn file phụ (.part, video gốc...) còn sót sau khi chuyển đổi
		}
	}
}

// cleanIncoming xoá các file còn sót trong folder tạm .incoming.
// Chỉ gọi khi không có job nào đang tải (lúc khởi động, sau mỗi job).
func (d *Downloader) cleanIncoming() {
	inc := filepath.Join(d.dir, incomingDir)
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

// incomingDir là folder tạm (nằm trong folder nhạc) cho file đang tải.
// Folder scan không quét folder con nên file tải dở không bao giờ bị phát.
const incomingDir = ".incoming"

func (d *Downloader) fetch(ctx context.Context, j *Job) (string, error) {
	link := j.URL
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()

	inc, err := filepath.Abs(filepath.Join(d.dir, incomingDir))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(inc, 0o755); err != nil {
		return "", err
	}

	args := []string{
		"--no-playlist", "--no-warnings", "--windows-filenames",
		"--match-filter", fmt.Sprintf("!is_live & duration<=%d", d.maxMin*60),
		"-x", "--audio-format", "mp3", "--audio-quality", "128K", // CBR: seek chính xác cho chế độ đồng bộ
		"-P", "home:" + inc, // tải và chuyển đổi trong folder tạm
		"-o", "%(title).70s [%(id)s].%(ext)s", // cắt tên để không vượt giới hạn 255 byte
		"--newline",
		"--progress", // --print làm yt-dlp im lặng; cờ này bật lại dòng tiến độ
		"--progress-template", "download:PROG %(progress._percent_str)s",
		"--print", "after_move:filepath",
		"--", link, // "--" để link không bị hiểu là tuỳ chọn
	}
	cmd := exec.CommandContext(ctx, d.bin, args...)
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
			if p, err := parsePercent(rest); err == nil {
				d.update(j, func(j *Job) { j.Progress = p })
				d.changed()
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
		return "", d.inspectSkip(ctx, link)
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
	dest := filepath.Join(d.dir, filepath.Base(path))
	if err := os.Rename(path, dest); err != nil {
		return "", err
	}
	d.radio.tracksChanged()
	return dest, nil
}

// inspectSkip tìm lý do yt-dlp bỏ qua video (khi không tải được file nào).
// Chỉ gọi khi tải thất bại; lỗi của lần dò này thì trả về câu báo chung.
func (d *Downloader) inspectSkip(ctx context.Context, link string) error {
	generic := errors.New("không tải được (video quá dài, đang live, hoặc bị chặn)")
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, d.bin,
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
	if err == nil && secs > float64(d.maxMin*60) {
		return fmt.Errorf("video dài %s, vượt giới hạn %d phút", formatDuration(int(secs+0.5)), d.maxMin)
	}
	return generic
}

// formatDuration đổi số giây thành chuỗi dễ đọc, ví dụ "39 phút 01 giây".
func formatDuration(sec int) string {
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

// parsePercent đổi chuỗi kiểu " 42.3%" (hoặc "42.3%") thành số nguyên 0-100.
func parsePercent(s string) (int, error) {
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

// ---------- HTTP ----------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (d *Downloader) handleAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "dùng POST"})
		return
	}
	if !d.auth.LoggedIn(r) && !(d.token != "" && r.Header.Get("X-Token") == d.token) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "cần đăng nhập"})
		return
	}
	if !d.Available() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "server chưa cài yt-dlp hoặc ffmpeg"})
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body không hợp lệ"})
		return
	}
	job, err := d.Add(body.URL)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, errDiskFull) {
			code = http.StatusInsufficientStorage
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (d *Downloader) handleJobs(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, d.list())
}
