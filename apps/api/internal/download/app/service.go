package app

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"sync"

	"github.com/nviethuan/realnet/apps/api/internal/disk"
	"github.com/nviethuan/realnet/apps/api/internal/download/domain"
)

// ErrQueueFull xảy ra khi hàng đợi tải đã đầy.
var ErrQueueFull = errors.New("hàng đợi tải đang đầy, thử lại sau")

// Enqueuer xếp bài mới tải xong "phát tiếp theo" trên radio.
type Enqueuer interface {
	Enqueue(path string) error
}

// SpaceChecker kiểm tra ổ đĩa còn chỗ nhận bài mới.
type SpaceChecker interface {
	HasSpaceFor(size uint64) bool
}

// LibraryNotifier báo danh sách bài có thể đã đổi.
type LibraryNotifier interface {
	TracksChanged()
}

// Fetcher tải audio từ link và trả về đường dẫn file .mp3 đã lưu.
type Fetcher interface {
	Available() bool
	CleanIncoming()
	Fetch(ctx context.Context, url string, onProgress func(percent int)) (string, error)
}

// Service quản lý hàng đợi job tải nhạc từ YouTube.
type Service struct {
	fetcher  Fetcher
	enqueuer Enqueuer
	space    SpaceChecker
	notifier LibraryNotifier

	onChange func() // gọi khi danh sách job có thể đã đổi

	in     chan *domain.Job
	mu     sync.Mutex
	jobs   []*domain.Job
	nextID int
}

// NewService tạo Service tải nhạc.
func NewService(fetcher Fetcher, enqueuer Enqueuer, space SpaceChecker, notifier LibraryNotifier) *Service {
	return &Service{
		fetcher:  fetcher,
		enqueuer: enqueuer,
		space:    space,
		notifier: notifier,
		in:       make(chan *domain.Job, 20),
	}
}

// SetOnChange đặt hàm được gọi khi danh sách job có thể đã đổi.
func (s *Service) SetOnChange(f func()) { s.onChange = f }

func (s *Service) changed() {
	if s.onChange != nil {
		s.onChange()
	}
}

// Available cho biết máy đã cài đủ công cụ tải (yt-dlp, ffmpeg) chưa.
func (s *Service) Available() bool { return s.fetcher.Available() }

// CleanIncoming dọn file tạm còn sót từ lần chạy trước.
func (s *Service) CleanIncoming() { s.fetcher.CleanIncoming() }

// Add xếp một link YouTube vào hàng đợi tải.
func (s *Service) Add(raw string) (domain.Job, error) {
	u, err := domain.ValidateYouTubeURL(raw)
	if err != nil {
		return domain.Job{}, err
	}
	if !s.space.HasSpaceFor(0) {
		return domain.Job{}, disk.ErrFull
	}
	s.mu.Lock()
	j := &domain.Job{ID: s.nextID + 1, URL: u, Status: domain.StatusQueued}
	select {
	case s.in <- j:
	default:
		s.mu.Unlock()
		return domain.Job{}, ErrQueueFull
	}
	s.nextID++
	s.jobs = append(s.jobs, j)
	if len(s.jobs) > 20 {
		s.jobs = s.jobs[len(s.jobs)-20:]
	}
	out := *j
	s.mu.Unlock()
	s.changed()
	return out, nil
}

// List trả về các job, mới nhất trước.
func (s *Service) List() []domain.Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.Job, 0, len(s.jobs))
	for i := len(s.jobs) - 1; i >= 0; i-- { // mới nhất trước
		out = append(out, *s.jobs[i])
	}
	return out
}

func (s *Service) update(j *domain.Job, f func(*domain.Job)) {
	s.mu.Lock()
	f(j)
	s.mu.Unlock()
}

// Run xử lý lần lượt từng job (mỗi lần một video).
func (s *Service) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-s.in:
			// Ổ đĩa có thể đã đầy trong lúc chờ job trong hàng đợi.
			if !s.space.HasSpaceFor(0) {
				log.Printf("không tải %s: ổ đĩa sắp đầy", j.URL)
				s.update(j, func(j *domain.Job) { j.Status, j.Error = domain.StatusError, disk.ErrFull.Error() })
				s.changed()
				continue
			}
			s.update(j, func(j *domain.Job) { j.Status, j.Progress = domain.StatusDownloading, 0 })
			s.changed()
			path, err := s.fetcher.Fetch(ctx, j.URL, func(p int) {
				s.update(j, func(j *domain.Job) { j.Progress = p })
				s.changed()
			})
			if err != nil {
				log.Printf("tải lỗi %s: %v", j.URL, err)
				msg := err.Error()
				s.update(j, func(j *domain.Job) { j.Status, j.Error = domain.StatusError, msg })
				s.changed()
				s.fetcher.CleanIncoming()
				continue
			}
			title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			s.update(j, func(j *domain.Job) { j.Status, j.Title = domain.StatusDone, title })
			s.changed()
			log.Printf("đã tải: %s", filepath.Base(path))
			if err := s.enqueuer.Enqueue(path); err != nil {
				log.Printf("không xếp hàng được %s: %v", filepath.Base(path), err)
			}
			s.notifier.TracksChanged()
			s.fetcher.CleanIncoming() // dọn file phụ (.part, video gốc...) còn sót sau khi chuyển đổi
		}
	}
}
