package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"path/filepath"
	"sync"
	"time"

	"github.com/nviethuan/padio/apps/api/internal/radio/domain"
	"github.com/nviethuan/padio/apps/api/internal/radio/port"
)

const (
	chunkTarget = 100 * time.Millisecond // gom frame thành chunk ~100ms
	maxQueueLen = 20                     // số bài tối đa chờ trong hàng đợi Enqueue
)

var (
	// ErrQueueFull xảy ra khi hàng đợi "phát tiếp theo" đã đầy.
	ErrQueueFull = errors.New("hàng đợi đã đầy")
	errJump      = errors.New("chuyển bài theo yêu cầu")
)

// Status là trạng thái phát hiện tại của radio.
type Status struct {
	Track     string  `json:"track"`
	Position  float64 `json:"position"` // giây, vị trí đang phát "live" tại thời điểm gọi
	Duration  float64 `json:"duration"`
	Listeners int     `json:"listeners"`
	Running   bool    `json:"running"`
}

// Player đọc playlist, phát theo thời gian thực và xử lý yêu cầu chuyển bài.
type Player struct {
	normalize port.NormalizeMP3
	store     port.TrackStore
	hub       port.Broadcaster
	shuffle   bool
	next      time.Time // thời điểm chunk kế tiếp cần được phát

	mu        sync.Mutex
	queue     []string     // bài chèn trước, phát ngay sau bài hiện tại
	jump      *domain.Jump // yêu cầu chuyển bài đang chờ xử lý
	streamSig string       // cấu hình giải mã MP3 của stream hiện tại
	running   bool         // false = radio đang dừng
	wake      chan struct{}
	track     string
	trackAt   time.Time     // thời điểm (theo đồng hồ stream) bài hiện tại bắt đầu
	trackD    time.Duration // thời lượng bài hiện tại
	onChange  func()        // gọi khi trạng thái có thể đã đổi
}

// NewPlayer tạo Player ở trạng thái đang chạy.
func NewPlayer(store port.TrackStore, hub port.Broadcaster, shuffle bool) *Player {
	return &Player{
		store:   store,
		hub:     hub,
		shuffle: shuffle,
		running: true,
		wake:    make(chan struct{}, 1),
	}
}

// SetNormalizer cấu hình bộ chuyển mã trước khi chạy Run.
func (p *Player) SetNormalizer(normalize port.NormalizeMP3) {
	p.normalize = normalize
}

// SetOnChange đặt hàm được gọi khi trạng thái có thể đã đổi.
func (p *Player) SetOnChange(f func()) {
	p.mu.Lock()
	p.onChange = f
	p.mu.Unlock()
}

func (p *Player) notifyChange() {
	p.mu.Lock()
	f := p.onChange
	p.mu.Unlock()
	if f != nil {
		f()
	}
}

// IsRunning cho biết radio đang phát hay đang dừng.
func (p *Player) IsRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// Start cho radio phát tiếp từ bài hiện tại (hoặc bài đầu tiên).
func (p *Player) Start() {
	p.mu.Lock()
	if !p.running {
		p.running = true
		p.next = time.Now()
	}
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
	p.notifyChange()
}

// Stop dừng radio và ngắt các client đang nghe stream.
func (p *Player) Stop() {
	p.mu.Lock()
	p.running = false
	p.jump = nil
	p.mu.Unlock()
	p.setTrack("", time.Time{}, 0)
	p.hub.StopAll()
}

func (p *Player) waitRunning(ctx context.Context) bool {
	if p.IsRunning() {
		return true
	}
	p.setTrack("", time.Time{}, 0)
	for !p.IsRunning() {
		select {
		case <-ctx.Done():
			return false
		case <-p.wake:
		}
	}
	return true
}

// Enqueue xếp một file vào hàng đợi "phát tiếp theo".
func (p *Player) Enqueue(path string) error {
	size, err := p.store.Stat(path)
	if err != nil || size == 0 {
		return domain.ErrTrackEmpty
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.queue) >= maxQueueLen {
		return ErrQueueFull
	}
	p.queue = append(p.queue, path)
	return nil
}

func (p *Player) popQueued() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.queue) == 0 {
		return "", false
	}
	path := p.queue[0]
	p.queue = p.queue[1:]
	return path, true
}

// RequestJump ghi yêu cầu chuyển bài; yêu cầu cũ chưa xử lý bị thay thế.
func (p *Player) RequestJump(j domain.Jump) {
	p.mu.Lock()
	p.jump = &j
	p.mu.Unlock()
}

func (p *Player) hasJump() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.jump != nil
}

func (p *Player) takeJump() *domain.Jump {
	p.mu.Lock()
	defer p.mu.Unlock()
	j := p.jump
	p.jump = nil
	return j
}

func (p *Player) clearJump() { p.takeJump() }

func (p *Player) listTracks() ([]string, error) {
	tracks, err := p.store.ListPaths()
	if err != nil {
		return nil, err
	}
	if p.shuffle {
		rand.Shuffle(len(tracks), func(i, j int) { tracks[i], tracks[j] = tracks[j], tracks[i] })
	}
	return tracks, nil
}

// Status trả về trạng thái phát hiện tại.
func (p *Player) Status() Status {
	p.mu.Lock()
	st := Status{Track: p.track, Duration: p.trackD.Seconds(), Running: p.running}
	if p.track != "" {
		elapsed := time.Since(p.trackAt)
		if elapsed < 0 {
			elapsed = 0
		}
		if elapsed > p.trackD {
			elapsed = p.trackD
		}
		st.Position = elapsed.Seconds()
	}
	p.mu.Unlock()
	st.Listeners = p.hub.Listeners()
	return st
}

func (p *Player) setTrack(name string, start time.Time, dur time.Duration) {
	p.mu.Lock()
	p.track, p.trackAt, p.trackD = name, start, dur
	p.mu.Unlock()
	p.notifyChange()
}

// shiftTrackStart dời mốc bắt đầu khi đồng hồ stream bị reset giữa bài.
func (p *Player) shiftTrackStart(d time.Duration) {
	p.mu.Lock()
	p.trackAt = p.trackAt.Add(d)
	p.mu.Unlock()
}

// Run phát lặp vô hạn. Mỗi vòng quét lại folder nên thêm/xoá file không cần restart.
func (p *Player) Run(ctx context.Context) {
	p.next = time.Now()
	for ctx.Err() == nil {
		if !p.waitRunning(ctx) {
			return
		}
		// played: các bài đã phát từ hàng đợi trong vòng quét này, để không phát trùng lần nữa khi gặp lại trong folder.
		played := make(map[string]bool)
		// Ưu tiên bài vừa được chèn, kể cả khi folder chưa có file nào.
		p.drainQueue(ctx, played)

		tracks, err := p.listTracks()
		if len(tracks) == 0 {
			p.clearJump() // không còn bài nào để chuyển tới
			if len(played) == 0 {
				log.Printf("không có file .mp3 trong %q (err=%v), thử lại sau 3s", p.store.Dir(), err)
				p.setTrack("", time.Time{}, 0)
				if !sleepCtx(ctx, 3*time.Second) {
					return
				}
				p.next = time.Now()
			}
			continue
		}
		for i := 0; i < len(tracks); {
			if ctx.Err() != nil {
				return
			}
			if !p.IsRunning() {
				break
			}
			path := tracks[i]
			if played[path] {
				i++
				continue // vừa phát từ hàng đợi trong vòng quét này
			}
			p.drainQueue(ctx, played)
			if played[path] {
				i++
				continue
			}
			if err := p.playFile(ctx, path); errors.Is(err, errJump) {
				i = domain.NextIndex(p.takeJump(), i, tracks, played)
				continue
			} else if err != nil {
				log.Printf("bỏ qua %s: %v", filepath.Base(path), err)
			}
			i++
		}
	}
}

// drainQueue phát hết các bài đang chờ trong hàng đợi, ghi lại vào played.
func (p *Player) drainQueue(ctx context.Context, played map[string]bool) {
	for ctx.Err() == nil && p.IsRunning() {
		path, ok := p.popQueued()
		if !ok {
			return
		}
		played[path] = true
		if err := p.playFile(ctx, path); err != nil && !errors.Is(err, errJump) {
			log.Printf("bỏ qua %s: %v", filepath.Base(path), err)
		}
		if p.hasJump() {
			return
		}
	}
}

func (p *Player) playFile(ctx context.Context, path string) error {
	if p.hasJump() {
		return errJump
	}
	size, err := p.store.Stat(path)
	if err != nil {
		return fmt.Errorf("file không còn: %w", err)
	}
	if size == 0 {
		return errors.New("file rỗng hoặc không hợp lệ")
	}
	data, err := p.store.Read(path)
	if err != nil {
		return err
	}
	name := filepath.Base(path)
	pos, end := domain.AudioBounds(data)
	if pos >= end {
		return errors.New("không có dữ liệu MP3")
	}
	// Giữ cùng cấu hình giải mã để Safari không phải mở lại stream giữa hai bài.
	sig := domain.MP3Signature(data[pos:end])
	if p.normalize != nil && sig != "" && sig != domain.StreamSignature {
		converted, err := p.normalize(ctx, data[pos:end])
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if p.hasJump() {
			return errJump
		}
		if !p.IsRunning() {
			return nil
		}
		if err != nil {
			log.Printf("không thể chuyển mã %s, phát bản gốc: %v", name, err)
		} else if domain.MP3Signature(converted) == domain.StreamSignature && domain.TrackDuration(converted) > 0 {
			data, pos, end, sig = converted, 0, len(converted), domain.StreamSignature
		}
	}
	dur := domain.TrackDuration(data[pos:end])
	if dur == 0 {
		return errors.New("không có frame MP3 hợp lệ")
	}
	if time.Since(p.next) > time.Second {
		p.next = time.Now()
	}
	// Trình duyệt dừng stream nếu sample rate/kênh đổi giữa chừng (lỗi giải mã).
	// Khi cấu hình âm thanh khác bài trước, đóng các stream hiện có để client nối lại.
	if sig != "" {
		p.mu.Lock()
		changed := p.streamSig != "" && p.streamSig != sig
		p.streamSig = sig
		p.mu.Unlock()
		if changed {
			log.Printf("đổi cấu hình âm thanh, ngắt stream để client nối lại")
			p.hub.StopAll()
		}
	}
	p.setTrack(name, p.next, dur)
	log.Printf("đang phát: %s", name)

	chunkStart := pos
	var chunkDur time.Duration
	jumped := false

	emit := func() bool {
		if pos == chunkStart {
			return true
		}
		if p.hasJump() {
			jumped = true
			return false
		}
		if !p.IsRunning() {
			return false
		}
		// Nếu bị trễ quá nhiều (đọc đĩa chậm, tạm dừng...) thì reset đồng hồ.
		if time.Since(p.next) > time.Second {
			now := time.Now()
			p.shiftTrackStart(now.Sub(p.next))
			p.next = now
		}
		if !sleepUntil(ctx, p.next) {
			return false
		}
		p.hub.Broadcast(port.Chunk{Data: data[chunkStart:pos], Dur: chunkDur})
		p.next = p.next.Add(chunkDur)
		chunkStart, chunkDur = pos, 0
		return true
	}

	for pos < end {
		if p.hasJump() {
			jumped = true
			break
		}
		size, dur, ok := domain.ParseFrame(data[pos:end])
		if !ok { // không phải header hợp lệ: dò tiếp từng byte
			pos++
			continue
		}
		if pos+size > end { // frame cuối bị cắt
			break
		}
		pos += size
		chunkDur += dur
		if chunkDur >= chunkTarget && !emit() {
			if jumped {
				return errJump
			}
			return ctx.Err()
		}
	}
	if jumped {
		return errJump
	}
	if !emit() {
		if jumped {
			return errJump
		}
		return ctx.Err()
	}
	return nil
}

// ---------- Helpers ----------

func sleepUntil(ctx context.Context, t time.Time) bool {
	d := time.Until(t)
	if d <= 0 {
		return ctx.Err() == nil
	}
	return sleepCtx(ctx, d)
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
