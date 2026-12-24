package ws

// Room đẩy bản tin mới nhất qua WebSocket khi trạng thái đổi; client gửi
// "ping" để nhận bản tin trả lời (đo độ trễ / lấy dữ liệu mới nhất).

import (
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	writeWait = 10 * time.Second
	pongWait  = 60 * time.Second
	pingEvery = 25 * time.Second // phải nhỏ hơn pongWait
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(*http.Request) bool { return true },
}

type conn struct {
	ws   *websocket.Conn
	send chan []byte
}

// Room giữ danh sách client đang nối tới một kênh WebSocket.
type Room struct {
	mu      sync.Mutex
	clients map[*conn]struct{}
	payload func() []byte // nội dung JSON mới nhất
}

// NewRoom tạo phòng mới; payload trả về nội dung JSON mới nhất.
func NewRoom(payload func() []byte) *Room {
	return &Room{clients: make(map[*conn]struct{}), payload: payload}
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

// Broadcast gửi nội dung mới nhất tới mọi client đang nối.
func (room *Room) Broadcast() {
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

// Serve nâng cấp kết nối HTTP thành WebSocket rồi đẩy bản tin.
// onMsg (nếu có) trả về bản tin trả lời cho thông điệp client gửi lên.
func (room *Room) Serve(w http.ResponseWriter, r *http.Request, onMsg func([]byte) []byte) {
	wsConn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &conn{ws: wsConn, send: make(chan []byte, 4)}
	room.mu.Lock()
	room.clients[c] = struct{}{}
	room.mu.Unlock()
	defer func() {
		room.mu.Lock()
		delete(room.clients, c)
		room.mu.Unlock()
		wsConn.Close()
	}()

	// Gửi ngay trạng thái hiện tại cho client mới.
	pushLatest(c.send, room.payload())

	done := make(chan struct{})
	go func() {
		defer close(done)
		wsConn.SetReadLimit(4096)
		_ = wsConn.SetReadDeadline(time.Now().Add(pongWait))
		wsConn.SetPongHandler(func(string) error {
			return wsConn.SetReadDeadline(time.Now().Add(pongWait))
		})
		for {
			_, msg, err := wsConn.ReadMessage()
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

	ticker := time.NewTicker(pingEvery)
	defer ticker.Stop()
	for {
		select {
		case msg := <-c.send:
			_ = wsConn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := wsConn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = wsConn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := wsConn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-done:
			return
		}
	}
}

// Throttle gọi fn không thường xuyên hơn mỗi khoảng d (gộp các lần gọi liền nhau).
func Throttle(fn func(), d time.Duration) func() {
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
