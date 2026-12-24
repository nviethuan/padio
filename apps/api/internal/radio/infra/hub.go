package infra

import (
	"sync"
	"time"

	"github.com/nviethuan/realnet/apps/api/internal/radio/port"
)

const clientBuf = 40 // ~4s đệm mỗi client; đầy thì bỏ chunk cũ nhất để luôn bám sát live

// Hub phát chunk audio cho nhiều client và giữ một đoạn lịch sử nhỏ.
type Hub struct {
	mu       sync.Mutex
	clients  map[chan []byte]struct{}
	history  []port.Chunk
	histDur  time.Duration
	keep     time.Duration // lượng audio "quá khứ" gửi sẵn cho client mới (0 = độ trễ thấp nhất)
	onChange func()        // gọi khi trạng thái /now có thể đã đổi
}

// NewHub tạo Hub với lượng audio quá khứ keep gửi sẵn cho client mới.
func NewHub(keep time.Duration) *Hub {
	return &Hub{clients: make(map[chan []byte]struct{}), keep: keep}
}

// SetOnChange đặt hàm được gọi khi trạng thái /now có thể đã đổi.
func (h *Hub) SetOnChange(f func()) {
	h.mu.Lock()
	h.onChange = f
	h.mu.Unlock()
}

func (h *Hub) notifyChange() {
	h.mu.Lock()
	f := h.onChange
	h.mu.Unlock()
	if f != nil {
		f()
	}
}

// Subscribe thêm một client nghe stream và gửi sẵn phần audio quá khứ.
func (h *Hub) Subscribe() (<-chan []byte, func()) {
	ch := make(chan []byte, clientBuf)
	h.mu.Lock()
	for _, c := range h.history {
		select {
		case ch <- c.Data:
		default:
			// Lịch sử dài hơn đệm: bỏ chunk cũ nhất để luôn giữ các chunk mới.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- c.Data:
			default:
			}
		}
	}
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	h.notifyChange()

	cancel := func() {
		h.mu.Lock()
		delete(h.clients, ch)
		h.mu.Unlock()
		h.notifyChange()
	}
	return ch, cancel
}

// Broadcast gửi một chunk cho mọi client đang nghe.
func (h *Hub) Broadcast(c port.Chunk) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.history = append(h.history, c)
	h.histDur += c.Dur
	for h.histDur > h.keep && len(h.history) > 0 {
		h.histDur -= h.history[0].Dur
		h.history = h.history[1:]
	}
	for ch := range h.clients {
		select {
		case ch <- c.Data:
		default:
			// Client quá chậm: bỏ chunk cũ nhất rồi đẩy chunk mới,
			// để độ trễ không bao giờ vượt quá clientBuf.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- c.Data:
			default:
			}
		}
	}
}

// StopAll ngắt mọi client đang nghe và xoá đệm lịch sử.
func (h *Hub) StopAll() {
	h.mu.Lock()
	h.history = nil
	h.histDur = 0
	for ch := range h.clients {
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- nil:
		default:
		}
	}
	h.mu.Unlock()
	h.notifyChange()
}

// Listeners trả về số client đang nghe stream.
func (h *Hub) Listeners() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}
