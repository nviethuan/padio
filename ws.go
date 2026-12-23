package main

// WebSocket cho /now và /jobs: server đẩy bản tin mới khi trạng thái đổi,
// client gửi "ping" để nhận bản tin trả lời (đo độ trễ / lấy dữ liệu mới nhất).

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	wsWriteWait = 10 * time.Second
	wsPongWait  = 60 * time.Second
	wsPingEvery = 25 * time.Second // phải nhỏ hơn wsPongWait
)

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(*http.Request) bool { return true },
}

type wsConn struct {
	conn *websocket.Conn
	send chan []byte
}

// wsRoom giữ danh sách client đang nối tới một kênh WebSocket.
type wsRoom struct {
	mu      sync.Mutex
	clients map[*wsConn]struct{}
	payload func() []byte // nội dung JSON mới nhất
}

func newWSRoom(payload func() []byte) *wsRoom {
	return &wsRoom{clients: make(map[*wsConn]struct{}), payload: payload}
}

// pushLatest ghi msg vào hàng đợi gửi; nếu đầy thì bỏ bản cũ nhất để luôn gửi bản mới.
func pushLatest(ch chan []byte, msg []byte) {
	select {
	case <-ch:
	default:
	}
	select {
	case ch <- msg:
	default:
	}
}

// broadcast gửi nội dung mới nhất tới mọi client đang nối.
func (room *wsRoom) broadcast() {
	if room == nil || room.payload == nil {
		return
	}
	msg := room.payload()
	room.mu.Lock()
	defer room.mu.Unlock()
	for c := range room.clients {
		pushLatest(c.send, msg)
	}
}

// serve nâng cấp kết nối HTTP thành WebSocket rồi đẩy bản tin.
// onMsg (nếu có) trả về bản tin trả lời cho thông điệp client gửi lên.
func (room *wsRoom) serve(w http.ResponseWriter, r *http.Request, onMsg func([]byte) []byte) {
	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &wsConn{conn: conn, send: make(chan []byte, 4)}
	room.mu.Lock()
	room.clients[c] = struct{}{}
	room.mu.Unlock()
	defer func() {
		room.mu.Lock()
		delete(room.clients, c)
		room.mu.Unlock()
		conn.Close()
	}()

	// Gửi ngay trạng thái hiện tại cho client mới.
	pushLatest(c.send, room.payload())

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn.SetReadLimit(4096)
		_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
		conn.SetPongHandler(func(string) error {
			return conn.SetReadDeadline(time.Now().Add(wsPongWait))
		})
		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if onMsg != nil {
				if resp := onMsg(msg); resp != nil {
					pushLatest(c.send, resp)
				}
			}
		}
	}()

	ticker := time.NewTicker(wsPingEvery)
	defer ticker.Stop()
	for {
		select {
		case msg := <-c.send:
			_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-done:
			return
		}
	}
}

// nowMsg là bản tin gửi cho client /now: giống JSON của HTTP /now, thêm cờ pong.
type nowMsg struct {
	Status
	Running bool `json:"running"`
	Pong    bool `json:"pong,omitempty"`
}

func nowJSON(hub *Hub, radio *Radio, pong bool) []byte {
	b, _ := json.Marshal(nowMsg{Status: hub.status(), Running: radio.isRunning(), Pong: pong})
	return b
}

func jobsJSON(d *Downloader) []byte {
	b, _ := json.Marshal(d.list())
	return b
}

func tracksJSON(r *Radio) []byte {
	b, _ := json.Marshal(r.trackNames())
	return b
}

func diskJSON(r *Radio) []byte {
	d, err := diskUsage(r.dir)
	if err != nil {
		return []byte("{}")
	}
	d.MinFree = r.minFree
	b, _ := json.Marshal(d)
	return b
}

// throttle gọi fn không thường xuyên hơn mỗi khoảng d (gộp các lần gọi liền nhau).
func throttle(fn func(), d time.Duration) func() {
	var mu sync.Mutex
	var timer *time.Timer
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if timer != nil {
			return
		}
		timer = time.AfterFunc(d, func() {
			mu.Lock()
			timer = nil
			mu.Unlock()
			fn()
		})
	}
}
