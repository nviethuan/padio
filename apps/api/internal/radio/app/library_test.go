package app

import (
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nviethuan/padio/apps/api/internal/disk"
	"github.com/nviethuan/padio/apps/api/internal/radio/domain"
)

type memStore struct {
	dir         string
	files       map[string][]byte
	names       []string
	saveErr     error
	renameErr   error
	deleteErr   error
	saveCalls   int
	renameCalls int
	deleteCalls int
	lastSaved   []byte
}

func newMemStore() *memStore {
	return &memStore{dir: "/music", files: map[string][]byte{}}
}

func (s *memStore) Dir() string { return s.dir }

func (s *memStore) ListPaths() ([]string, error) { return nil, nil }

func (s *memStore) ListNames() []string { return s.names }

func (s *memStore) Stat(path string) (int64, error) {
	b, ok := s.files[path]
	if !ok {
		return 0, errors.New("khong co file")
	}
	return int64(len(b)), nil
}

func (s *memStore) Read(path string) ([]byte, error) {
	b, ok := s.files[path]
	if !ok {
		return nil, errors.New("khong co file")
	}
	return b, nil
}

func (s *memStore) Save(name string, src io.Reader) error {
	s.saveCalls++
	if s.saveErr != nil {
		return s.saveErr
	}
	if _, ok := s.files[name]; ok {
		return domain.ErrTrackExists
	}
	b, err := io.ReadAll(src)
	if err != nil {
		return err
	}
	s.lastSaved = b
	s.files[name] = b
	return nil
}

func (s *memStore) Rename(oldName, newName string) error {
	s.renameCalls++
	if s.renameErr != nil {
		return s.renameErr
	}
	if _, ok := s.files[newName]; ok {
		return domain.ErrTrackExists
	}
	b, ok := s.files[oldName]
	if !ok {
		return errors.New("khong co file")
	}
	delete(s.files, oldName)
	s.files[newName] = b
	return nil
}

func (s *memStore) Delete(name string) error {
	s.deleteCalls++
	if s.deleteErr != nil {
		return s.deleteErr
	}
	if _, ok := s.files[name]; !ok {
		return errors.New("khong co file")
	}
	delete(s.files, name)
	return nil
}

func (s *memStore) Exists(name string) bool {
	_, ok := s.files[name]
	return ok
}

type memSpace struct {
	full    bool
	status  disk.Status
	allowFn func(size uint64) bool
	sizes   []uint64
}

func (s *memSpace) HasSpaceFor(size uint64) bool {
	s.sizes = append(s.sizes, size)
	if s.allowFn != nil {
		return s.allowFn(size)
	}
	return !s.full
}

func (s *memSpace) Status() disk.Status { return s.status }

func newTestLibrary(store *memStore, space *memSpace) (*Library, *int) {
	changes := 0
	lib := NewLibrary(store, space, func() { changes++ })
	return lib, &changes
}

func TestLibraryBasics(t *testing.T) {
	store := newMemStore()
	store.names = []string{"a.mp3", "b.mp3"}
	store.files["a.mp3"] = []byte("data")
	space := &memSpace{full: true, status: disk.Status{Free: 10, Total: 20, Pct: 50, MinFree: 5}}
	lib, changes := newTestLibrary(store, space)

	if got := lib.Names(); len(got) != 2 || got[0] != "a.mp3" {
		t.Fatalf("Names = %v", got)
	}
	if got := lib.TrackPath("a.mp3"); got != filepath.Join("/music", "a.mp3") {
		t.Fatalf("TrackPath = %q", got)
	}
	if !lib.TrackExists("a.mp3") {
		t.Fatal("TrackExists a.mp3 phai true")
	}
	if lib.TrackExists("missing.mp3") {
		t.Fatal("TrackExists missing phai false")
	}
	if lib.TrackExists("bad.txt") {
		t.Fatal("TrackExists ten khong hop le phai false")
	}
	if lib.HasSpaceFor(0) {
		t.Fatal("HasSpaceFor phai theo space")
	}
	if got := lib.DiskStatus(); got.Total != 20 || got.MinFree != 5 {
		t.Fatalf("DiskStatus = %+v", got)
	}
	lib.TracksChanged()
	if *changes != 1 {
		t.Fatalf("changes = %d, want 1", *changes)
	}

	// callback nil khong panic
	libNil := NewLibrary(store, space, nil)
	libNil.TracksChanged()
}

func TestLibraryUpload(t *testing.T) {
	t.Run("o dia day", func(t *testing.T) {
		store := newMemStore()
		space := &memSpace{full: true}
		lib, changes := newTestLibrary(store, space)
		_, err := lib.Upload("a.mp3", 5, strings.NewReader("ID3xx"))
		if !errors.Is(err, disk.ErrFull) {
			t.Fatalf("err = %v, want disk.ErrFull", err)
		}
		if store.saveCalls != 0 || *changes != 0 {
			t.Fatalf("saveCalls=%d changes=%d", store.saveCalls, *changes)
		}
	})

	t.Run("ten khong hop le", func(t *testing.T) {
		store := newMemStore()
		lib, _ := newTestLibrary(store, &memSpace{})
		_, err := lib.Upload(".hidden", 5, strings.NewReader("ID3xx"))
		if !errors.Is(err, domain.ErrInvalidTrackName) {
			t.Fatalf("err = %v, want ErrInvalidTrackName", err)
		}
	})

	t.Run("trung ten", func(t *testing.T) {
		store := newMemStore()
		store.files["a.mp3"] = []byte("x")
		lib, _ := newTestLibrary(store, &memSpace{})
		_, err := lib.Upload("a.mp3", 5, strings.NewReader("ID3xx"))
		if !errors.Is(err, domain.ErrTrackExists) {
			t.Fatalf("err = %v, want ErrTrackExists", err)
		}
	})

	t.Run("khong du cho cho kich thuoc file", func(t *testing.T) {
		store := newMemStore()
		space := &memSpace{allowFn: func(size uint64) bool { return size == 0 }}
		lib, changes := newTestLibrary(store, space)
		_, err := lib.Upload("a.mp3", 100, strings.NewReader("ID3xx"))
		if !errors.Is(err, disk.ErrFull) {
			t.Fatalf("err = %v, want disk.ErrFull", err)
		}
		if store.saveCalls != 0 || *changes != 0 {
			t.Fatalf("saveCalls=%d changes=%d", store.saveCalls, *changes)
		}
	})

	t.Run("khong phai mp3", func(t *testing.T) {
		store := newMemStore()
		lib, changes := newTestLibrary(store, &memSpace{})
		_, err := lib.Upload("a.mp3", 5, strings.NewReader("hello"))
		if !errors.Is(err, ErrNotMP3) {
			t.Fatalf("err = %v, want ErrNotMP3", err)
		}
		if store.saveCalls != 0 || *changes != 0 {
			t.Fatalf("saveCalls=%d changes=%d", store.saveCalls, *changes)
		}
	})

	t.Run("file rong", func(t *testing.T) {
		store := newMemStore()
		lib, _ := newTestLibrary(store, &memSpace{})
		_, err := lib.Upload("a.mp3", 0, strings.NewReader(""))
		if !errors.Is(err, ErrNotMP3) {
			t.Fatalf("err = %v, want ErrNotMP3", err)
		}
	})

	t.Run("ID3 hop le", func(t *testing.T) {
		store := newMemStore()
		lib, changes := newTestLibrary(store, &memSpace{})
		content := []byte("ID3tail-data")
		name, err := lib.Upload("Beat It", int64(len(content)), strings.NewReader(string(content)))
		if err != nil || name != "Beat It.mp3" {
			t.Fatalf("Upload = %q, %v", name, err)
		}
		if string(store.lastSaved) != string(content) {
			t.Fatalf("noi dung luu = %q, want %q", store.lastSaved, content)
		}
		if *changes != 1 {
			t.Fatalf("changes = %d, want 1", *changes)
		}
	})

	t.Run("frame 0xFF hop le", func(t *testing.T) {
		store := newMemStore()
		lib, _ := newTestLibrary(store, &memSpace{})
		content := []byte{0xFF, 0xFB, 0x90, 0x00}
		name, err := lib.Upload("a.mp3", int64(len(content)), strings.NewReader(string(content)))
		if err != nil || name != "a.mp3" {
			t.Fatalf("Upload = %q, %v", name, err)
		}
		if string(store.lastSaved) != string(content) {
			t.Fatalf("noi dung luu = %q", store.lastSaved)
		}
	})

	t.Run("loi luu file", func(t *testing.T) {
		store := newMemStore()
		cause := errors.New("loi dia")
		store.saveErr = cause
		lib, changes := newTestLibrary(store, &memSpace{})
		_, err := lib.Upload("a.mp3", 6, strings.NewReader("ID3data"))
		if err == nil || !strings.Contains(err.Error(), "không lưu được file") || !errors.Is(err, cause) {
			t.Fatalf("err = %v", err)
		}
		if *changes != 0 {
			t.Fatalf("changes = %d, want 0", *changes)
		}
	})

	t.Run("trung ten khi luu", func(t *testing.T) {
		store := newMemStore()
		store.saveErr = domain.ErrTrackExists
		lib, changes := newTestLibrary(store, &memSpace{})
		_, err := lib.Upload("a.mp3", 6, strings.NewReader("ID3data"))
		if !errors.Is(err, domain.ErrTrackExists) {
			t.Fatalf("err = %v, want ErrTrackExists", err)
		}
		if *changes != 0 {
			t.Fatalf("changes = %d, want 0", *changes)
		}
	})
}

func TestLibraryRename(t *testing.T) {
	newReady := func() (*memStore, *Library, *int) {
		store := newMemStore()
		store.files["a.mp3"] = []byte("x")
		store.files["b.mp3"] = []byte("y")
		lib, changes := newTestLibrary(store, &memSpace{})
		return store, lib, changes
	}

	t.Run("ten cu khong hop le", func(t *testing.T) {
		store, lib, _ := newReady()
		if _, err := lib.Rename("bad.txt", "c"); !errors.Is(err, domain.ErrInvalidTrackName) {
			t.Fatalf("err = %v", err)
		}
		if store.renameCalls != 0 {
			t.Fatalf("renameCalls = %d", store.renameCalls)
		}
	})

	t.Run("khong tim thay bai", func(t *testing.T) {
		_, lib, _ := newReady()
		if _, err := lib.Rename("missing.mp3", "c"); !errors.Is(err, domain.ErrTrackNotFound) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("ten moi khong hop le", func(t *testing.T) {
		_, lib, _ := newReady()
		if _, err := lib.Rename("a.mp3", ".hidden"); !errors.Is(err, domain.ErrInvalidTrackName) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("cung ten", func(t *testing.T) {
		store, lib, changes := newReady()
		name, err := lib.Rename("a.mp3", "a.mp3")
		if err != nil || name != "a.mp3" {
			t.Fatalf("Rename = %q, %v", name, err)
		}
		if store.renameCalls != 0 || *changes != 0 {
			t.Fatalf("renameCalls=%d changes=%d", store.renameCalls, *changes)
		}
	})

	t.Run("ten moi da ton tai", func(t *testing.T) {
		_, lib, _ := newReady()
		if _, err := lib.Rename("a.mp3", "b"); !errors.Is(err, domain.ErrTrackExists) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("loi doi ten", func(t *testing.T) {
		store, lib, changes := newReady()
		cause := errors.New("loi he thong")
		store.renameErr = cause
		_, err := lib.Rename("a.mp3", "c")
		if err == nil || !strings.Contains(err.Error(), "không đổi tên được") || !errors.Is(err, cause) {
			t.Fatalf("err = %v", err)
		}
		if *changes != 0 {
			t.Fatalf("changes = %d, want 0", *changes)
		}
	})

	t.Run("trung ten khi doi", func(t *testing.T) {
		store, lib, _ := newReady()
		store.renameErr = domain.ErrTrackExists
		if _, err := lib.Rename("a.mp3", "c"); !errors.Is(err, domain.ErrTrackExists) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("thanh cong", func(t *testing.T) {
		store, lib, changes := newReady()
		name, err := lib.Rename("a.mp3", "New Song")
		if err != nil || name != "New Song.mp3" {
			t.Fatalf("Rename = %q, %v", name, err)
		}
		if store.Exists("a.mp3") || !store.Exists("New Song.mp3") {
			t.Fatalf("files = %v", store.files)
		}
		if *changes != 1 {
			t.Fatalf("changes = %d, want 1", *changes)
		}
	})
}

func TestLibraryDelete(t *testing.T) {
	newReady := func() (*memStore, *Library, *int) {
		store := newMemStore()
		store.files["a.mp3"] = []byte("x")
		lib, changes := newTestLibrary(store, &memSpace{})
		return store, lib, changes
	}

	t.Run("ten khong hop le", func(t *testing.T) {
		store, lib, _ := newReady()
		if err := lib.Delete("bad.txt"); !errors.Is(err, domain.ErrInvalidTrackName) {
			t.Fatalf("err = %v", err)
		}
		if store.deleteCalls != 0 {
			t.Fatalf("deleteCalls = %d", store.deleteCalls)
		}
	})

	t.Run("khong tim thay", func(t *testing.T) {
		_, lib, _ := newReady()
		if err := lib.Delete("missing.mp3"); !errors.Is(err, domain.ErrTrackNotFound) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("loi xoa", func(t *testing.T) {
		store, lib, changes := newReady()
		cause := errors.New("loi he thong")
		store.deleteErr = cause
		err := lib.Delete("a.mp3")
		if err == nil || !strings.Contains(err.Error(), "không xoá được") || !errors.Is(err, cause) {
			t.Fatalf("err = %v", err)
		}
		if *changes != 0 {
			t.Fatalf("changes = %d, want 0", *changes)
		}
	})

	t.Run("thanh cong", func(t *testing.T) {
		store, lib, changes := newReady()
		if err := lib.Delete("a.mp3"); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if store.Exists("a.mp3") {
			t.Fatal("file chua bi xoa")
		}
		if *changes != 1 {
			t.Fatalf("changes = %d, want 1", *changes)
		}
	})
}
