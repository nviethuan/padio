package infra

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nviethuan/padio/apps/api/internal/radio/domain"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFileStoreList(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "b.mp3"), "bb")
	writeFile(t, filepath.Join(dir, "a.MP3"), "aa")
	writeFile(t, filepath.Join(dir, "c.txt"), "cc")
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	s := NewFileStore(dir)
	if s.Dir() != dir {
		t.Fatalf("Dir = %q, want %q", s.Dir(), dir)
	}
	paths, err := s.ListPaths()
	if err != nil {
		t.Fatalf("ListPaths: %v", err)
	}
	if len(paths) != 2 || paths[0] != filepath.Join(dir, "a.MP3") || paths[1] != filepath.Join(dir, "b.mp3") {
		t.Fatalf("paths = %v", paths)
	}
	names := s.ListNames()
	if len(names) != 2 || names[0] != "a.MP3" || names[1] != "b.mp3" {
		t.Fatalf("names = %v", names)
	}

	// folder khong ton tai phai tra mang rong, khong null
	missing := NewFileStore(filepath.Join(dir, "khong-co"))
	if got := missing.ListNames(); got == nil || len(got) != 0 {
		t.Fatalf("ListNames folder thieu = %#v, want []", got)
	}
}

func TestFileStoreStatReadExists(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.mp3"), "abcde")
	s := NewFileStore(dir)

	size, err := s.Stat(filepath.Join(dir, "a.mp3"))
	if err != nil || size != 5 {
		t.Fatalf("Stat = %d, %v", size, err)
	}
	if _, err := s.Stat(filepath.Join(dir, "missing.mp3")); err == nil {
		t.Fatal("Stat file thieu phai loi")
	}
	if size, err := s.Stat(dir); err != nil || size != 0 {
		t.Fatalf("Stat folder = %d, %v; want 0, nil", size, err)
	}

	b, err := s.Read(filepath.Join(dir, "a.mp3"))
	if err != nil || string(b) != "abcde" {
		t.Fatalf("Read = %q, %v", b, err)
	}
	if _, err := s.Read(filepath.Join(dir, "missing.mp3")); err == nil {
		t.Fatal("Read file thieu phai loi")
	}

	if !s.Exists("a.mp3") {
		t.Fatal("Exists a.mp3 phai true")
	}
	if s.Exists("missing.mp3") {
		t.Fatal("Exists missing phai false")
	}
	if s.Exists(".") {
		t.Fatal("Exists folder khong duoc tinh la bai")
	}
}

type failReader struct{}

func (failReader) Read([]byte) (int, error) { return 0, errors.New("loi doc") }

func TestFileStoreSave(t *testing.T) {
	dir := t.TempDir()
	s := NewFileStore(dir)

	if err := s.Save("x.mp3", strings.NewReader("noi dung")); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "x.mp3"))
	if err != nil || string(got) != "noi dung" {
		t.Fatalf("file = %q, %v", got, err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".upload-") {
			t.Fatalf("con file tam: %s", e.Name())
		}
	}

	if err := s.Save("x.mp3", strings.NewReader("khac")); !errors.Is(err, domain.ErrTrackExists) {
		t.Fatalf("Save trung ten = %v, want ErrTrackExists", err)
	}

	// thu muc khong ton tai
	if err := NewFileStore(filepath.Join(dir, "khong-co")).Save("y.mp3", strings.NewReader("z")); err == nil {
		t.Fatal("Save vao folder thieu phai loi")
	}

	// doc nguon loi: khong de lai file tam hay file dich
	if err := s.Save("z.mp3", failReader{}); err == nil {
		t.Fatal("Save voi nguon loi phai loi")
	}
	if _, err := os.Stat(filepath.Join(dir, "z.mp3")); !os.IsNotExist(err) {
		t.Fatalf("file dich khong duoc tao: %v", err)
	}
	entries, _ = os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".upload-") {
			t.Fatalf("con file tam sau loi: %s", e.Name())
		}
	}
}

func TestFileStoreRenameDelete(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.mp3"), "aa")
	writeFile(t, filepath.Join(dir, "b.mp3"), "bb")
	s := NewFileStore(dir)

	if err := s.Rename("a.mp3", "z.mp3"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.mp3")); !os.IsNotExist(err) {
		t.Fatalf("file cu con: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "z.mp3")); err != nil || string(b) != "aa" {
		t.Fatalf("file moi = %q, %v", b, err)
	}
	if err := s.Rename("missing.mp3", "y.mp3"); err == nil {
		t.Fatal("Rename file thieu phai loi")
	}
	if err := s.Rename("z.mp3", "b.mp3"); !errors.Is(err, domain.ErrTrackExists) {
		t.Fatalf("Rename den ten da co = %v, want ErrTrackExists", err)
	}

	if err := s.Delete("z.mp3"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if s.Exists("z.mp3") {
		t.Fatal("file chua bi xoa")
	}
	if err := s.Delete("z.mp3"); err == nil {
		t.Fatal("Delete lan 2 phai loi")
	}
}
