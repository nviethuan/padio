package ws

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestPushLatestKeepsNewest(t *testing.T) {
	ch := make(chan []byte, 1)
	pushLatest(ch, []byte("a"))
	pushLatest(ch, []byte("b"))
	if len(ch) != 1 || string(<-ch) != "b" {
		t.Fatal("pushLatest phai giu ban moi nhat")
	}

	ch2 := make(chan []byte, 2)
	pushLatest(ch2, []byte("1"))
	pushLatest(ch2, []byte("2"))
	pushLatest(ch2, []byte("3"))
	if len(ch2) != 1 || string(<-ch2) != "3" {
		t.Fatalf("ch2 con %d ban, want 1 ban moi nhat", len(ch2))
	}
}

func TestBroadcastNilSafe(t *testing.T) {
	var nilRoom *Room
	nilRoom.Broadcast()

	room := NewRoom(nil)
	room.Broadcast()
}

func TestThrottle(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	done := make(chan struct{}, 10)
	f := Throttle(func() {
		mu.Lock()
		calls++
		mu.Unlock()
		done <- struct{}{}
	}, 50*time.Millisecond)

	for i := 0; i < 5; i++ {
		f()
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Throttle khong goi fn")
	}
	time.Sleep(120 * time.Millisecond)
	mu.Lock()
	n := calls
	mu.Unlock()
	if n != 1 {
		t.Fatalf("calls = %d, want 1", n)
	}

	// sau khoang cho co the goi lai
	f()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Throttle khong goi lai lan hai")
	}
}

func TestRoomServe(t *testing.T) {
	var mu sync.Mutex
	payload := `{"n":1}`
	room := NewRoom(func() []byte {
		mu.Lock()
		defer mu.Unlock()
		return []byte(payload)
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		room.Serve(w, r, func(msg []byte) []byte {
			if string(msg) == "ping" {
				return []byte(`{"pong":true}`)
			}
			return nil
		})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))

	read := func() string {
		t.Helper()
		_, msg, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("ReadMessage: %v", err)
		}
		return string(msg)
	}

	// nhan ngay trang thai dau tien
	if got := read(); got != `{"n":1}` {
		t.Fatalf("ban tin dau = %q", got)
	}

	// ping -> pong
	if err := c.WriteMessage(websocket.TextMessage, []byte("ping")); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != `{"pong":true}` {
		t.Fatalf("pong = %q", got)
	}

	// Broadcast day ban tin moi
	mu.Lock()
	payload = `{"n":2}`
	mu.Unlock()
	room.Broadcast()
	if got := read(); got != `{"n":2}` {
		t.Fatalf("broadcast = %q", got)
	}

	// thong diep khong co tra loi, Broadcast tiep theo moi den
	if err := c.WriteMessage(websocket.TextMessage, []byte("khac")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	payload = `{"n":3}`
	mu.Unlock()
	room.Broadcast()
	if got := read(); got != `{"n":3}` {
		t.Fatalf("sau thong diep khac = %q", got)
	}

	// dong ket noi: phong xoa client
	_ = c.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		room.mu.Lock()
		n := len(room.clients)
		room.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("client chua bi xoa, con %d", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
