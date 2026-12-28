package app

import (
	"context"
	"errors"
	"io"
	"os"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/nviethuan/padio/apps/api/internal/radio/domain"
	"github.com/nviethuan/padio/apps/api/internal/radio/port"
)

type playerStore struct {
	mu    sync.Mutex
	dir   string
	files map[string][]byte
}

func newPlayerStore(files map[string][]byte) *playerStore {
	m := map[string][]byte{}
	for k, v := range files {
		m[k] = v
	}
	return &playerStore{dir: "/music", files: m}
}

func (s *playerStore) Dir() string { return s.dir }

func (s *playerStore) ListPaths() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.files))
	for p := range s.files {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

func (s *playerStore) ListNames() []string {
	paths, _ := s.ListPaths()
	var out []string
	for _, p := range paths {
		out = append(out, p[len(s.dir)+1:])
	}
	return out
}

func (s *playerStore) Stat(path string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.files[path]
	if !ok {
		return 0, os.ErrNotExist
	}
	return int64(len(b)), nil
}

func (s *playerStore) Read(path string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.files[path]
	if !ok {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), b...), nil
}

func (s *playerStore) Save(string, io.Reader) error { return errors.New("khong dung") }

func (s *playerStore) Rename(string, string) error { return errors.New("khong dung") }

func (s *playerStore) Delete(string) error { return errors.New("khong dung") }

func (s *playerStore) Exists(name string) bool {
	return false
}

type fakeHub struct {
	mu        sync.Mutex
	notify    chan port.Chunk
	chunks    int
	stops     int
	listeners int
	lastChunk port.Chunk
}

func newFakeHub() *fakeHub {
	return &fakeHub{notify: make(chan port.Chunk, 100)}
}

func (h *fakeHub) Broadcast(c port.Chunk) {
	h.mu.Lock()
	h.chunks++
	h.lastChunk = c
	h.mu.Unlock()
	select {
	case h.notify <- c:
	default:
	}
}

func (h *fakeHub) Subscribe() (<-chan []byte, func()) {
	ch := make(chan []byte)
	h.mu.Lock()
	h.listeners++
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		h.listeners--
		h.mu.Unlock()
	}
}

func (h *fakeHub) StopAll() {
	h.mu.Lock()
	h.stops++
	h.mu.Unlock()
}

func (h *fakeHub) Listeners() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.listeners
}

func (h *fakeHub) setListeners(n int) {
	h.mu.Lock()
	h.listeners = n
	h.mu.Unlock()
}

func (h *fakeHub) Stops() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stops
}

func (h *fakeHub) ChunkCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.chunks
}

func makeMP3(n int) []byte { return makeMP3WithRate(0, n) }

// makeMP3WithRate tạo n frame MPEG1 Layer III 128 kbps stereo, si=0 -> 44100 Hz, si=1 -> 48000 Hz.
func makeMP3WithRate(si byte, n int) []byte {
	size := 417
	if si == 1 {
		size = 384
	}
	var out []byte
	for i := 0; i < n; i++ {
		f := make([]byte, size)
		f[0], f[1], f[2], f[3] = 0xFF, 0xFB, 0x90|(si<<2), 0x00
		out = append(out, f...)
	}
	return out
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("hết thời gian chờ điều kiện")
}

func TestPlayerQueueAndJump(t *testing.T) {
	store := newPlayerStore(map[string][]byte{
		"/music/a.mp3":     makeMP3(1),
		"/music/empty.mp3": {},
	})
	hub := newFakeHub()
	p := NewPlayer(store, hub, false)

	if !p.IsRunning() {
		t.Fatal("Player moi phai dang chay")
	}

	if err := p.Enqueue("/music/missing.mp3"); !errors.Is(err, domain.ErrTrackEmpty) {
		t.Fatalf("Enqueue missing: %v", err)
	}
	if err := p.Enqueue("/music/empty.mp3"); !errors.Is(err, domain.ErrTrackEmpty) {
		t.Fatalf("Enqueue empty: %v", err)
	}
	if err := p.Enqueue("/music/a.mp3"); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if path, ok := p.popQueued(); !ok || path != "/music/a.mp3" {
		t.Fatalf("popQueued = %q, %v", path, ok)
	}
	if _, ok := p.popQueued(); ok {
		t.Fatal("hang doi phai rong")
	}

	for i := 0; i < maxQueueLen; i++ {
		if err := p.Enqueue("/music/a.mp3"); err != nil {
			t.Fatalf("Enqueue %d: %v", i, err)
		}
	}
	if err := p.Enqueue("/music/a.mp3"); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("Enqueue khi day: %v, want ErrQueueFull", err)
	}

	p.RequestJump(domain.Jump{Kind: domain.JumpNext})
	if !p.hasJump() {
		t.Fatal("phai co jump")
	}
	p.RequestJump(domain.Jump{Kind: domain.JumpPrev}) // yeu cau moi thay the yeu cau cu
	j := p.takeJump()
	if j == nil || j.Kind != domain.JumpPrev {
		t.Fatalf("takeJump = %+v, want JumpPrev", j)
	}
	if p.hasJump() {
		t.Fatal("takeJump phai xoa jump")
	}
	p.RequestJump(domain.Jump{Kind: domain.JumpTrack, Name: "a.mp3"})
	p.clearJump()
	if p.hasJump() {
		t.Fatal("clearJump phai xoa jump")
	}
}

func TestPlayerStopStartAndStatus(t *testing.T) {
	store := newPlayerStore(map[string][]byte{"/music/a.mp3": makeMP3(1)})
	hub := newFakeHub()
	p := NewPlayer(store, hub, false)
	changes := 0
	p.SetOnChange(func() { changes++ })

	p.setTrack("a.mp3", time.Now().Add(-2*time.Second), 10*time.Second)
	hub.setListeners(2)
	st := p.Status()
	if st.Track != "a.mp3" || st.Duration != 10 || st.Listeners != 2 || !st.Running {
		t.Fatalf("status = %+v", st)
	}
	if st.Position < 1.9 || st.Position > 3 {
		t.Fatalf("Position = %v, want ~2", st.Position)
	}

	// vi tri bi chan tren thoi luong bai
	p.setTrack("a.mp3", time.Now().Add(-20*time.Second), 10*time.Second)
	if got := p.Status().Position; got != 10 {
		t.Fatalf("Position = %v, want 10", got)
	}
	// moc bat dau o tuong lai -> vi tri 0
	p.setTrack("a.mp3", time.Now().Add(time.Hour), 10*time.Second)
	if got := p.Status().Position; got != 0 {
		t.Fatalf("Position = %v, want 0", got)
	}

	p.Stop()
	if hub.Stops() != 1 {
		t.Fatalf("StopAll = %d, want 1", hub.Stops())
	}
	st = p.Status()
	if st.Running || st.Track != "" || st.Duration != 0 || st.Position != 0 {
		t.Fatalf("status sau Stop = %+v", st)
	}

	p.Start()
	if !p.IsRunning() || !p.Status().Running {
		t.Fatal("Start phai bat radio")
	}
	if changes != 5 {
		t.Fatalf("changes = %d, want 5", changes)
	}
}

func TestPlayerRunPlaysTrack(t *testing.T) {
	frames := 4
	store := newPlayerStore(map[string][]byte{"/music/a.mp3": makeMP3(frames)})
	hub := newFakeHub()
	p := NewPlayer(store, hub, false)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Run(ctx)
	}()

	select {
	case c := <-hub.notify:
		if len(c.Data) != frames*417 {
			t.Fatalf("chunk dai %d, want %d", len(c.Data), frames*417)
		}
		if c.Dur < 100*time.Millisecond {
			t.Fatalf("chunk dur = %v, want >= 100ms", c.Dur)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("khong nhan duoc chunk")
	}

	st := p.Status()
	if st.Track != "a.mp3" || st.Duration <= 0 || st.Position < 0 {
		t.Fatalf("status = %+v", st)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run khong dung khi huy ctx")
	}
}

func TestPlayerRunJumpNext(t *testing.T) {
	store := newPlayerStore(map[string][]byte{
		"/music/a.mp3": makeMP3(10),
		"/music/b.mp3": makeMP3(10),
	})
	hub := newFakeHub()
	p := NewPlayer(store, hub, false)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Run(ctx)
	}()

	select {
	case <-hub.notify:
	case <-time.After(3 * time.Second):
		t.Fatal("khong nhan duoc chunk dau")
	}
	p.RequestJump(domain.Jump{Kind: domain.JumpNext})
	waitFor(t, func() bool { return p.Status().Track == "b.mp3" })

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run khong dung khi huy ctx")
	}
}

func TestPlayerRunQueuePriority(t *testing.T) {
	store := newPlayerStore(map[string][]byte{
		"/music/a.mp3": makeMP3(40), // ~1s
		"/music/b.mp3": makeMP3(2),
		"/music/c.mp3": makeMP3(2),
	})
	hub := newFakeHub()
	p := NewPlayer(store, hub, false)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Run(ctx)
	}()

	select {
	case <-hub.notify:
	case <-time.After(3 * time.Second):
		t.Fatal("khong nhan duoc chunk dau")
	}
	if err := p.Enqueue("/music/c.mp3"); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	// c.mp3 phai duoc phat truoc b.mp3 du b.mp3 dung truoc trong danh sach
	waitFor(t, func() bool { return p.Status().Track == "c.mp3" })

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run khong dung khi huy ctx")
	}
}

func TestPlayerPlayFileErrors(t *testing.T) {
	store := newPlayerStore(map[string][]byte{
		"/music/empty.mp3": {},
		"/music/junk.mp3":  []byte("not mp3"),
	})
	hub := newFakeHub()
	p := NewPlayer(store, hub, false)
	ctx := context.Background()

	for _, path := range []string{"/music/missing.mp3", "/music/empty.mp3", "/music/junk.mp3"} {
		if err := p.playFile(ctx, path); err == nil {
			t.Errorf("playFile(%q) = nil, want error", path)
		}
	}
	if hub.ChunkCount() != 0 || hub.Stops() != 0 {
		t.Fatalf("khong duoc phat gi: chunks=%d stops=%d", hub.ChunkCount(), hub.Stops())
	}
}

func TestPlayerSignatureChangeStopsStreams(t *testing.T) {
	store := newPlayerStore(map[string][]byte{
		"/music/a.mp3": makeMP3WithRate(0, 2), // 44100 Hz
		"/music/b.mp3": makeMP3WithRate(1, 2), // 48000 Hz
	})
	hub := newFakeHub()
	p := NewPlayer(store, hub, false)
	ctx := context.Background()

	if err := p.playFile(ctx, "/music/a.mp3"); err != nil {
		t.Fatalf("playFile a: %v", err)
	}
	if hub.Stops() != 0 {
		t.Fatalf("Stops = %d, want 0 (bai dau chua doi cau hinh)", hub.Stops())
	}
	if err := p.playFile(ctx, "/music/b.mp3"); err != nil {
		t.Fatalf("playFile b: %v", err)
	}
	if hub.Stops() != 1 {
		t.Fatalf("Stops = %d, want 1 (doi cau hinh am thanh)", hub.Stops())
	}
	if err := p.playFile(ctx, "/music/b.mp3"); err != nil {
		t.Fatalf("playFile b lan 2: %v", err)
	}
	if hub.Stops() != 1 {
		t.Fatalf("Stops = %d, want 1 (cung cau hinh)", hub.Stops())
	}
}

func TestPlayerContinuousMixedRates(t *testing.T) {
	stereo := makeMP3WithRate(0, 2)
	joint := makeMP3WithRate(0, 2)
	joint[3] = 0x40
	store := newPlayerStore(map[string][]byte{"a": stereo, "b": joint, "c": makeMP3WithRate(1, 2)})
	hub := newFakeHub()
	p := NewPlayer(store, hub, false)
	calls := 0
	p.SetNormalizer(func(ctx context.Context, data []byte) ([]byte, error) {
		calls++
		if data[2] != 0x94 {
			t.Fatal("chỉ chuyển mã bài 48 kHz")
		}
		return stereo, nil
	})
	for _, name := range []string{"a", "b", "c", "a"} {
		if err := p.playFile(context.Background(), name); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 || hub.Stops() != 0 || hub.ChunkCount() != 4 {
		t.Fatalf("normalize=%d stops=%d chunks=%d", calls, hub.Stops(), hub.ChunkCount())
	}
}
