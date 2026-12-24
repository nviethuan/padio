package infra

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nviethuan/realnet/apps/api/internal/radio/domain"
)

// FileStore đọc và ghi file MP3 trực tiếp trong folder nhạc.
type FileStore struct {
	dir string
}

// NewFileStore tạo FileStore cho folder dir.
func NewFileStore(dir string) *FileStore {
	return &FileStore{dir: dir}
}

// Dir trả về folder nhạc.
func (s *FileStore) Dir() string { return s.dir }

// ListPaths liệt kê đường dẫn các file .mp3 trong folder nhạc, theo thứ tự tên.
func (s *FileStore) ListPaths() ([]string, error) {
	files, err := filepath.Glob(filepath.Join(s.dir, "*"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range files {
		if strings.EqualFold(filepath.Ext(f), ".mp3") {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out, nil
}

// ListNames liệt kê tên các file .mp3 trong folder nhạc, theo thứ tự tên.
func (s *FileStore) ListNames() []string {
	paths, err := s.ListPaths()
	if err != nil {
		return []string{}
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, filepath.Base(p))
	}
	return out
}

// Stat trả về kích thước file; folder được coi là kích thước 0.
func (s *FileStore) Stat(path string) (int64, error) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if st.IsDir() {
		return 0, nil
	}
	return st.Size(), nil
}

// Read đọc toàn bộ nội dung file.
func (s *FileStore) Read(path string) ([]byte, error) {
	return os.ReadFile(path)
}

// Exists cho biết bài name có trong folder nhạc không.
func (s *FileStore) Exists(name string) bool {
	st, err := os.Stat(filepath.Join(s.dir, name))
	return err == nil && !st.IsDir()
}

// Save ghi bài mới: ghi file tạm trong cùng folder rồi rename (nguyên tử).
func (s *FileStore) Save(name string, src io.Reader) error {
	dest := filepath.Join(s.dir, name)
	if _, err := os.Stat(dest); err == nil {
		return domain.ErrTrackExists
	}
	tf, err := os.CreateTemp(s.dir, ".upload-*.tmp")
	if err != nil {
		return err
	}
	tmp := tf.Name()
	_, werr := io.Copy(tf, src)
	if cerr := tf.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp, dest)
	}
	if werr != nil {
		os.Remove(tmp)
	}
	return werr
}

// Rename đổi tên bài trong folder nhạc.
func (s *FileStore) Rename(oldName, newName string) error {
	dest := filepath.Join(s.dir, newName)
	if _, err := os.Stat(dest); err == nil {
		return domain.ErrTrackExists
	}
	return os.Rename(filepath.Join(s.dir, oldName), dest)
}

// Delete xoá bài khỏi folder nhạc.
func (s *FileStore) Delete(name string) error {
	return os.Remove(filepath.Join(s.dir, name))
}
