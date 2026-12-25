package app

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nviethuan/padio/apps/api/internal/disk"
	"github.com/nviethuan/padio/apps/api/internal/download/domain"
)

type fakeFetcher struct {
	mu        sync.Mutex
	available bool
	clean     int
	fetchFn   func(ctx context.Context, url string, onProgress func(int)) (string, error)
}

func (f *fakeFetcher) Available() bool { return f.available }

func (f *fakeFetcher) CleanIncoming() {
	f.mu.Lock()
	f.clean++
	f.mu.Unlock()
}

func (f *fakeFetcher) CleanCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clean
}

func (f *fakeFetcher) Fetch(ctx context.Context, url string, onProgress func(int)) (string, error) {
	if f.fetchFn != nil {
		return f.fetchFn(ctx, url, onProgress)
	}
	return "", errors.New("chua dat fetchFn")
}

type fakeEnqueuer struct {
	mu    sync.Mutex
	paths []string
	err   error
}

func (e *fakeEnqueuer) Enqueue(p string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.paths = append(e.paths, p)
	return e.err
}

func (e *fakeEnqueuer) Paths() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]string, len(e.paths))
	copy(out, e.paths)
	return out
}

type fakeSpace struct {
	mu   sync.Mutex
	full bool
	fn   func(size uint64) bool
}

func (s *fakeSpace) HasSpaceFor(size uint64) bool {
	s.mu.Lock()
	fn, full := s.fn, s.full
	s.mu.Unlock()
	if fn != nil {
		return fn(size)
	}
	return !full
}

type fakeNotifier struct {
	mu sync.Mutex
	n  int
}

func (n *fakeNotifier) TracksChanged() {
	n.mu.Lock()
	n.n++
	n.mu.Unlock()
}

func (n *fakeNotifier) Count() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.n
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("hết thời gian chờ điều kiện")
}

func TestServiceDelegatesToFetcher(t *testing.T) {
	f := &fakeFetcher{available: true}
	svc := NewService(f, &fakeEnqueuer{}, &fakeSpace{}, &fakeNotifier{})
	if !svc.Available() {
		t.Fatal("Available phai theo fetcher")
	}
	svc.CleanIncoming()
	if f.CleanCalls() != 1 {
		t.Fatalf("CleanCalls = %d, want 1", f.CleanCalls())
	}
}

func TestAddValidationAndSpace(t *testing.T) {
	svc := NewService(&fakeFetcher{}, &fakeEnqueuer{}, &fakeSpace{}, &fakeNotifier{})
	if _, err := svc.Add("https://vimeo.com/1"); err == nil {
		t.Fatal("link khong phai YouTube phai bao loi")
	}
	if len(svc.List()) != 0 {
		t.Fatalf("List = %v, want rong", svc.List())
	}

	fullSvc := NewService(&fakeFetcher{}, &fakeEnqueuer{}, &fakeSpace{full: true}, &fakeNotifier{})
	if _, err := fullSvc.Add("https://youtu.be/abc"); !errors.Is(err, disk.ErrFull) {
		t.Fatalf("err = %v, want disk.ErrFull", err)
	}
	if len(fullSvc.List()) != 0 {
		t.Fatal("khong duoc them job khi o dia day")
	}
}

func TestAddAndListNewestFirst(t *testing.T) {
	changes := 0
	svc := NewService(&fakeFetcher{}, &fakeEnqueuer{}, &fakeSpace{}, &fakeNotifier{})
	svc.SetOnChange(func() { changes++ })

	j1, err := svc.Add("  https://youtu.be/abc  ")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if j1.ID != 1 || j1.URL != "https://youtu.be/abc" || j1.Status != domain.StatusQueued || j1.Progress != 0 {
		t.Fatalf("job = %+v", j1)
	}
	j2, err := svc.Add("https://www.youtube.com/watch?v=def")
	if err != nil {
		t.Fatalf("Add 2: %v", err)
	}
	if j2.ID != 2 {
		t.Fatalf("ID = %d, want 2", j2.ID)
	}
	list := svc.List()
	if len(list) != 2 || list[0].ID != 2 || list[1].ID != 1 {
		t.Fatalf("List = %+v", list)
	}
	if changes != 2 {
		t.Fatalf("changes = %d, want 2", changes)
	}
}

func TestAddQueueFull(t *testing.T) {
	svc := NewService(&fakeFetcher{}, &fakeEnqueuer{}, &fakeSpace{}, &fakeNotifier{})
	for i := 0; i < 20; i++ {
		if _, err := svc.Add("https://youtu.be/v" + strconv.Itoa(i)); err != nil {
			t.Fatalf("Add %d: %v", i, err)
		}
	}
	if _, err := svc.Add("https://youtu.be/overflow"); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("err = %v, want ErrQueueFull", err)
	}
	if len(svc.List()) != 20 {
		t.Fatalf("len(List) = %d, want 20", len(svc.List()))
	}
}

func TestRunSuccess(t *testing.T) {
	progressSeen := make(chan struct{})
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()

	fetcher := &fakeFetcher{fetchFn: func(ctx context.Context, url string, onProgress func(int)) (string, error) {
		onProgress(40)
		close(progressSeen)
		<-release
		return filepath.Join("/music", "Bài hát [id].mp3"), nil
	}}
	enq := &fakeEnqueuer{}
	notif := &fakeNotifier{}
	svc := NewService(fetcher, enq, &fakeSpace{}, notif)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Run(ctx)
	}()

	if _, err := svc.Add("https://youtu.be/abc"); err != nil {
		t.Fatalf("Add: %v", err)
	}
	select {
	case <-progressSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("khong nhan duoc progress")
	}
	waitFor(t, func() bool {
		list := svc.List()
		return len(list) == 1 && list[0].Status == domain.StatusDownloading && list[0].Progress == 40
	})
	close(release)
	waitFor(t, func() bool {
		list := svc.List()
		return len(list) == 1 && list[0].Status == domain.StatusDone
	})

	j := svc.List()[0]
	if j.Title != "Bài hát [id]" {
		t.Fatalf("Title = %q", j.Title)
	}
	if j.Error != "" {
		t.Fatalf("Error = %q, want rong", j.Error)
	}
	if j.Progress != 40 {
		t.Fatalf("Progress = %d, want 40", j.Progress)
	}
	if paths := enq.Paths(); len(paths) != 1 || paths[0] != "/music/Bài hát [id].mp3" {
		t.Fatalf("enqueued = %v", paths)
	}
	if notif.Count() != 1 {
		t.Fatalf("TracksChanged = %d, want 1", notif.Count())
	}
	if fetcher.CleanCalls() != 1 {
		t.Fatalf("CleanIncoming = %d, want 1", fetcher.CleanCalls())
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run khong dung khi huy ctx")
	}
}

func TestRunFetchError(t *testing.T) {
	fetcher := &fakeFetcher{fetchFn: func(ctx context.Context, url string, onProgress func(int)) (string, error) {
		return "", errors.New("mạng lỗi")
	}}
	enq := &fakeEnqueuer{}
	notif := &fakeNotifier{}
	svc := NewService(fetcher, enq, &fakeSpace{}, notif)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Run(ctx)
	}()

	if _, err := svc.Add("https://youtu.be/abc"); err != nil {
		t.Fatalf("Add: %v", err)
	}
	waitFor(t, func() bool {
		list := svc.List()
		return len(list) == 1 && list[0].Status == domain.StatusError
	})
	j := svc.List()[0]
	if j.Error != "mạng lỗi" {
		t.Fatalf("Error = %q", j.Error)
	}
	if len(enq.Paths()) != 0 {
		t.Fatalf("khong duoc xep hang khi loi: %v", enq.Paths())
	}
	if notif.Count() != 0 {
		t.Fatalf("TracksChanged = %d, want 0", notif.Count())
	}
	if fetcher.CleanCalls() != 1 {
		t.Fatalf("CleanIncoming = %d, want 1", fetcher.CleanCalls())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run khong dung khi huy ctx")
	}
}

func TestRunNoSpace(t *testing.T) {
	var calls int32
	// Add hoi HasSpaceFor(0) lan dau (true); Run hoi lan sau (false).
	space := &fakeSpace{fn: func(uint64) bool { return atomic.AddInt32(&calls, 1) == 1 }}
	fetcher := &fakeFetcher{fetchFn: func(ctx context.Context, url string, onProgress func(int)) (string, error) {
		t.Error("khong duoc goi Fetch khi o dia day")
		return "", nil
	}}
	enq := &fakeEnqueuer{}
	notif := &fakeNotifier{}
	svc := NewService(fetcher, enq, space, notif)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Run(ctx)
	}()

	if _, err := svc.Add("https://youtu.be/abc"); err != nil {
		t.Fatalf("Add: %v", err)
	}
	waitFor(t, func() bool {
		list := svc.List()
		return len(list) == 1 && list[0].Status == domain.StatusError
	})
	j := svc.List()[0]
	if j.Error != disk.ErrFull.Error() {
		t.Fatalf("Error = %q", j.Error)
	}
	if len(enq.Paths()) != 0 || notif.Count() != 0 {
		t.Fatalf("khong duoc xep hang hay thong bao: enq=%v notif=%d", enq.Paths(), notif.Count())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run khong dung khi huy ctx")
	}
}

func TestRunEnqueueErrorStillDone(t *testing.T) {
	fetcher := &fakeFetcher{fetchFn: func(ctx context.Context, url string, onProgress func(int)) (string, error) {
		return filepath.Join("/music", "s.mp3"), nil
	}}
	enq := &fakeEnqueuer{err: errors.New("hang doi day")}
	notif := &fakeNotifier{}
	svc := NewService(fetcher, enq, &fakeSpace{}, notif)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Run(ctx)
	}()

	if _, err := svc.Add("https://youtu.be/abc"); err != nil {
		t.Fatalf("Add: %v", err)
	}
	waitFor(t, func() bool {
		list := svc.List()
		return len(list) == 1 && list[0].Status == domain.StatusDone
	})
	if notif.Count() != 1 {
		t.Fatalf("TracksChanged = %d, want 1", notif.Count())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run khong dung khi huy ctx")
	}
}

func TestListKeepsLast20(t *testing.T) {
	fetcher := &fakeFetcher{fetchFn: func(ctx context.Context, url string, onProgress func(int)) (string, error) {
		return filepath.Join("/music", "s.mp3"), nil
	}}
	svc := NewService(fetcher, &fakeEnqueuer{}, &fakeSpace{}, &fakeNotifier{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Run(ctx)
	}()

	for i := 1; i <= 25; i++ {
		j, err := svc.Add("https://youtu.be/v" + strconv.Itoa(i))
		if err != nil {
			t.Fatalf("Add %d: %v", i, err)
		}
		id := j.ID
		waitFor(t, func() bool {
			for _, x := range svc.List() {
				if x.ID == id && x.Status == domain.StatusDone {
					return true
				}
			}
			return false
		})
	}
	list := svc.List()
	if len(list) != 20 {
		t.Fatalf("len(List) = %d, want 20", len(list))
	}
	if list[0].ID != 25 || list[len(list)-1].ID != 6 {
		t.Fatalf("IDs = %d..%d, want 25..6", list[0].ID, list[len(list)-1].ID)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run khong dung khi huy ctx")
	}
}

func TestRunStopsOnCancelledContext(t *testing.T) {
	svc := NewService(&fakeFetcher{}, &fakeEnqueuer{}, &fakeSpace{}, &fakeNotifier{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Run(ctx)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run khong dung khi ctx da huy")
	}
}
