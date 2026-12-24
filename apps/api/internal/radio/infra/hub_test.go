package infra

import (
	"sync"
	"testing"
	"time"

	"github.com/nviethuan/padio/apps/api/internal/radio/port"
)

func TestHubSubscribeBroadcastListeners(t *testing.T) {
	h := NewHub(0)
	var mu sync.Mutex
	changes := 0
	h.SetOnChange(func() {
		mu.Lock()
		changes++
		mu.Unlock()
	})
	changeCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return changes
	}

	if h.Listeners() != 0 {
		t.Fatalf("Listeners = %d, want 0", h.Listeners())
	}
	ch, cancel := h.Subscribe()
	if h.Listeners() != 1 {
		t.Fatalf("Listeners = %d, want 1", h.Listeners())
	}
	if changeCount() != 1 {
		t.Fatalf("changes = %d, want 1", changeCount())
	}

	h.Broadcast(port.Chunk{Data: []byte("x"), Dur: time.Millisecond})
	select {
	case got := <-ch:
		if string(got) != "x" {
			t.Fatalf("chunk = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("khong nhan duoc chunk")
	}

	cancel()
	if h.Listeners() != 0 {
		t.Fatalf("Listeners sau cancel = %d, want 0", h.Listeners())
	}
	if changeCount() != 2 {
		t.Fatalf("changes = %d, want 2", changeCount())
	}
	// khong con client: Broadcast khong panic
	h.Broadcast(port.Chunk{Data: []byte("y"), Dur: time.Millisecond})
}

func TestHubHistory(t *testing.T) {
	h := NewHub(250 * time.Millisecond)
	h.Broadcast(port.Chunk{Data: []byte("1"), Dur: 100 * time.Millisecond})
	h.Broadcast(port.Chunk{Data: []byte("2"), Dur: 100 * time.Millisecond})
	h.Broadcast(port.Chunk{Data: []byte("3"), Dur: 100 * time.Millisecond}) // tong 300ms > 250ms -> bo "1"

	ch, cancel := h.Subscribe()
	defer cancel()
	for _, want := range []string{"2", "3"} {
		select {
		case got := <-ch:
			if string(got) != want {
				t.Fatalf("chunk = %q, want %q", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("khong nhan duoc chunk %q", want)
		}
	}
	select {
	case extra := <-ch:
		t.Fatalf("thua chunk %q", extra)
	default:
	}
}

func TestHubKeepZeroNoHistory(t *testing.T) {
	h := NewHub(0)
	h.Broadcast(port.Chunk{Data: []byte("x"), Dur: 100 * time.Millisecond})
	ch, cancel := h.Subscribe()
	defer cancel()
	select {
	case got := <-ch:
		t.Fatalf("keep=0 khong duoc gui lich su, nhan %q", got)
	default:
	}
}

func TestHubSlowClientDropsOldest(t *testing.T) {
	h := NewHub(0)
	ch, cancel := h.Subscribe()
	defer cancel()

	total := clientBuf + 5
	for i := 0; i < total; i++ {
		h.Broadcast(port.Chunk{Data: []byte{byte(i)}, Dur: time.Millisecond})
	}
	for i := total - clientBuf; i < total; i++ {
		select {
		case got := <-ch:
			if len(got) != 1 || got[0] != byte(i) {
				t.Fatalf("chunk = %v, want [%d]", got, i)
			}
		default:
			t.Fatalf("channel thieu chunk %d", i)
		}
	}
}

func TestHubStopAll(t *testing.T) {
	h := NewHub(time.Second)
	ch, cancel := h.Subscribe()
	defer cancel()

	h.Broadcast(port.Chunk{Data: []byte("old"), Dur: 10 * time.Millisecond})
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("khong nhan duoc chunk")
	}

	h.StopAll()
	gotNil := false
	deadline := time.After(time.Second)
	for !gotNil {
		select {
		case msg := <-ch:
			if msg == nil {
				gotNil = true
			}
		case <-deadline:
			t.Fatal("khong nhan duoc tin dung (nil)")
		}
	}

	// lich su da bi xoa
	ch2, cancel2 := h.Subscribe()
	defer cancel2()
	select {
	case msg := <-ch2:
		t.Fatalf("lich su chua bi xoa: %q", msg)
	default:
	}
}
