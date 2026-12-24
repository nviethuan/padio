package port

import (
	"io"
	"time"

	"github.com/nviethuan/realnet/apps/api/internal/disk"
)

// Chunk là một đoạn audio đã gom (~100ms) kèm thời lượng.
type Chunk struct {
	Data []byte
	Dur  time.Duration
}

// Broadcaster phát audio tới mọi client đang nghe.
type Broadcaster interface {
	Broadcast(c Chunk)
	Subscribe() (<-chan []byte, func())
	StopAll()
	Listeners() int
}

// TrackStore đọc và thay đổi các file MP3 trong folder nhạc.
type TrackStore interface {
	Dir() string
	ListPaths() ([]string, error)
	ListNames() []string
	Stat(path string) (size int64, err error)
	Read(path string) ([]byte, error)
	Save(name string, src io.Reader) error
	Rename(oldName, newName string) error
	Delete(name string) error
	Exists(name string) bool
}

// SpaceChecker kiểm tra dung lượng ổ đĩa cho bài mới.
type SpaceChecker interface {
	HasSpaceFor(size uint64) bool
	Status() disk.Status
}
