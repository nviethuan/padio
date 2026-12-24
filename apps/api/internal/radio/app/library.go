package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/nviethuan/realnet/apps/api/internal/disk"
	"github.com/nviethuan/realnet/apps/api/internal/radio/domain"
	"github.com/nviethuan/realnet/apps/api/internal/radio/port"
)

// ErrNotMP3 xảy ra khi file tải lên không phải MP3.
var ErrNotMP3 = errors.New("không phải file MP3")

// Library quản lý danh sách bài trong folder nhạc.
type Library struct {
	store          port.TrackStore
	space          port.SpaceChecker
	onTracksChange func() // gọi khi danh sách file có thể đã đổi
}

// NewLibrary tạo Library; onTracksChange được gọi sau mỗi thay đổi danh sách bài.
func NewLibrary(store port.TrackStore, space port.SpaceChecker, onTracksChange func()) *Library {
	return &Library{store: store, space: space, onTracksChange: onTracksChange}
}

// Names trả về tên các bài, theo thứ tự tên.
func (l *Library) Names() []string { return l.store.ListNames() }

// TrackPath trả về đường dẫn đầy đủ của bài name.
func (l *Library) TrackPath(name string) string {
	return filepath.Join(l.store.Dir(), name)
}

// TrackExists cho biết bài name có trong folder nhạc không.
func (l *Library) TrackExists(name string) bool {
	return domain.ValidTrackName(name) && l.store.Exists(name)
}

// HasSpaceFor kiểm tra ổ đĩa còn đủ chỗ cho thêm size byte.
func (l *Library) HasSpaceFor(size uint64) bool { return l.space.HasSpaceFor(size) }

// DiskStatus trả về tình trạng ổ đĩa chứa folder nhạc.
func (l *Library) DiskStatus() disk.Status { return l.space.Status() }

// TracksChanged báo danh sách bài có thể đã đổi.
func (l *Library) TracksChanged() {
	if l.onTracksChange != nil {
		l.onTracksChange()
	}
}

// Upload kiểm tra và lưu một file MP3 mới vào folder nhạc.
func (l *Library) Upload(filename string, size int64, r io.Reader) (string, error) {
	if !l.space.HasSpaceFor(0) {
		return "", disk.ErrFull
	}
	name, ok := domain.CleanTrackName(filename)
	if !ok {
		return "", domain.ErrInvalidTrackName
	}
	if l.store.Exists(name) {
		return "", domain.ErrTrackExists
	}
	if size > 0 && !l.space.HasSpaceFor(uint64(size)) {
		return "", disk.ErrFull
	}
	head := make([]byte, 3)
	n, _ := io.ReadFull(r, head)
	head = head[:n]
	if !((n == 3 && string(head) == "ID3") || (n > 0 && head[0] == 0xFF)) {
		return "", ErrNotMP3
	}
	if err := l.store.Save(name, io.MultiReader(bytes.NewReader(head), r)); err != nil {
		if errors.Is(err, domain.ErrTrackExists) {
			return "", err
		}
		return "", fmt.Errorf("không lưu được file: %w", err)
	}
	l.TracksChanged()
	return name, nil
}

// Rename đổi tên một bài đã có.
func (l *Library) Rename(oldName, newName string) (string, error) {
	if !domain.ValidTrackName(oldName) {
		return "", domain.ErrInvalidTrackName
	}
	if !l.store.Exists(oldName) {
		return "", domain.ErrTrackNotFound
	}
	name, ok := domain.CleanTrackName(newName)
	if !ok {
		return "", domain.ErrInvalidTrackName
	}
	if name == oldName {
		return name, nil
	}
	if l.store.Exists(name) {
		return "", domain.ErrTrackExists
	}
	if err := l.store.Rename(oldName, name); err != nil {
		if errors.Is(err, domain.ErrTrackExists) {
			return "", err
		}
		return "", fmt.Errorf("không đổi tên được: %w", err)
	}
	l.TracksChanged()
	return name, nil
}

// Delete xoá một bài khỏi folder nhạc.
func (l *Library) Delete(name string) error {
	if !domain.ValidTrackName(name) {
		return domain.ErrInvalidTrackName
	}
	if !l.store.Exists(name) {
		return domain.ErrTrackNotFound
	}
	if err := l.store.Delete(name); err != nil {
		return fmt.Errorf("không xoá được: %w", err)
	}
	l.TracksChanged()
	return nil
}
