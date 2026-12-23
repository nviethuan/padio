// mp3radio: đọc các file .mp3 trong một folder và stream lặp vô hạn
// (kiểu internet radio) qua HTTP. Không cần thư viện ngoài.
//
// Chạy:   go run . -dir ./music -addr :8080
// Nghe:   http://localhost:8080/        (trang có player)
//
//	http://localhost:8080/stream  (raw audio/mpeg, dùng cho VLC, ffplay...)
//	http://localhost:8080/now     (JSON: bài đang phát, vị trí giây, thời lượng, số người nghe)
//	http://localhost:8080/track/<file>.mp3 (file gốc, hỗ trợ Range; dùng cho chế độ đồng bộ)
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

const (
	chunkTarget = 100 * time.Millisecond // gom frame thành chunk ~100ms
	clientBuf   = 40                     // ~4s đệm mỗi client; đầy thì bỏ chunk cũ nhất để luôn bám sát live
	maxQueueLen = 20                     // số bài tối đa chờ trong hàng đợi Enqueue
)

// ---------- Hub: phát chunk cho nhiều client ----------

type chunk struct {
	data []byte
	dur  time.Duration
}

type Hub struct {
	mu      sync.Mutex
	clients map[chan []byte]struct{}
	history []chunk
	histDur time.Duration
	keep    time.Duration // lượng audio "quá khứ" gửi sẵn cho client mới (0 = độ trễ thấp nhất)
	track   string
	trackAt time.Time      // thời điểm (theo đồng hồ stream) bài hiện tại bắt đầu
	trackD  time.Duration  // thời lượng bài hiện tại

	onChange func() // gọi khi trạng thái /now có thể đã đổi
}

func NewHub(prebuffer time.Duration) *Hub {
	return &Hub{clients: make(map[chan []byte]struct{}), keep: prebuffer}
}

func (h *Hub) subscribe() chan []byte {
	ch := make(chan []byte, clientBuf)
	h.mu.Lock()
	for _, c := range h.history {
		ch <- c.data
	}
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	h.notifyChange()
	return ch
}

func (h *Hub) unsubscribe(ch chan []byte) {
	h.mu.Lock()
	delete(h.clients, ch)
	h.mu.Unlock()
	h.notifyChange()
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

func (h *Hub) broadcast(c chunk) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.history = append(h.history, c)
	h.histDur += c.dur
	for h.histDur > h.keep && len(h.history) > 0 {
		h.histDur -= h.history[0].dur
		h.history = h.history[1:]
	}
	for ch := range h.clients {
		select {
		case ch <- c.data:
		default:
			// Client quá chậm: bỏ chunk cũ nhất rồi đẩy chunk mới,
			// để độ trễ không bao giờ vượt quá clientBuf.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- c.data:
			default:
			}
		}
	}
}

func (h *Hub) setTrack(name string, start time.Time, dur time.Duration) {
	h.mu.Lock()
	h.track, h.trackAt, h.trackD = name, start, dur
	h.mu.Unlock()
	h.notifyChange()
}

// shiftTrackStart dời mốc bắt đầu khi đồng hồ stream bị reset giữa bài.
func (h *Hub) shiftTrackStart(d time.Duration) {
	h.mu.Lock()
	h.trackAt = h.trackAt.Add(d)
	h.mu.Unlock()
}

// stopAll ngắt mọi client đang nghe và xoá đệm lịch sử.
func (h *Hub) stopAll() {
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

type Status struct {
	Track     string  `json:"track"`
	Pos       float64 `json:"pos"` // giây, vị trí đang phát "live" tại thời điểm gọi
	Dur       float64 `json:"dur"`
	Listeners int     `json:"listeners"`
}

func (h *Hub) status() Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := Status{Track: h.track, Dur: h.trackD.Seconds(), Listeners: len(h.clients)}
	if h.track != "" {
		p := time.Since(h.trackAt)
		if p < 0 {
			p = 0
		}
		if p > h.trackD {
			p = h.trackD
		}
		st.Pos = p.Seconds()
	}
	return st
}

// ---------- Radio: đọc playlist, pace theo thời gian thực ----------

// jumpKind là loại yêu cầu chuyển bài từ client đã đăng nhập.
type jumpKind int

const (
	jumpNext  jumpKind = iota + 1
	jumpPrev
	jumpTrack
)

type jumpReq struct {
	kind jumpKind
	name string // tên file (kèm .mp3) khi kind == jumpTrack
}

var errJump = errors.New("chuyển bài theo yêu cầu")

type Radio struct {
	dir     string
	shuffle bool
	hub     *Hub
	next    time.Time // thời điểm chunk kế tiếp cần được phát

	mu        sync.Mutex
	queue     []string // bài chèn trước (vd vừa tải từ YouTube), phát ngay sau bài hiện tại
	jump      *jumpReq // yêu cầu chuyển bài đang chờ xử lý
	minFree   uint64   // dung lượng trống tối thiểu (byte) để nhận bài mới; 0 = không chặn
	streamSig string   // cấu hình giải mã MP3 của /stream hiện tại
	running   bool     // false = radio đang dừng
	wake      chan struct{}
	auth      *Auth

	onTracksChange func() // gọi khi danh sách file trong folder nhạc có thể đã đổi
}

// SetOnTracksChange đặt hàm được gọi khi danh sách bài có thể đã đổi.
func (r *Radio) SetOnTracksChange(f func()) {
	r.mu.Lock()
	r.onTracksChange = f
	r.mu.Unlock()
}

func (r *Radio) tracksChanged() {
	r.mu.Lock()
	f := r.onTracksChange
	r.mu.Unlock()
	if f != nil {
		f()
	}
}

// requestJump ghi yêu cầu chuyển bài; yêu cầu cũ chưa xử lý bị thay thế.
func (r *Radio) requestJump(j jumpReq) {
	r.mu.Lock()
	r.jump = &j
	r.mu.Unlock()
}

func (r *Radio) hasJump() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.jump != nil
}

func (r *Radio) takeJump() *jumpReq {
	r.mu.Lock()
	defer r.mu.Unlock()
	j := r.jump
	r.jump = nil
	return j
}

func (r *Radio) clearJump() { r.takeJump() }

func (r *Radio) isRunning() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

// Start cho radio phát tiếp từ bài hiện tại (hoặc bài đầu tiên).
func (r *Radio) Start() {
	r.mu.Lock()
	if !r.running {
		r.running = true
		r.next = time.Now()
	}
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
	r.hub.notifyChange()
}

// Stop dừng radio và ngắt các client đang nghe /stream.
func (r *Radio) Stop() {
	r.mu.Lock()
	r.running = false
	r.jump = nil
	r.mu.Unlock()
	r.hub.setTrack("", time.Time{}, 0)
	r.hub.stopAll()
}

func (r *Radio) waitRunning(ctx context.Context) bool {
	if r.isRunning() {
		return true
	}
	r.hub.setTrack("", time.Time{}, 0)
	for !r.isRunning() {
		select {
		case <-ctx.Done():
			return false
		case <-r.wake:
		}
	}
	return true
}

var (
	errQueueFull    = errors.New("hàng đợi đã đầy")
	errQueueMissing = errors.New("file không tồn tại hoặc rỗng")
)

// Enqueue xếp một file vào hàng đợi "phát tiếp theo".
// Trả lỗi nếu file không có, rỗng, hoặc hàng đợi đã đầy.
func (r *Radio) Enqueue(path string) error {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() == 0 {
		return errQueueMissing
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.queue) >= maxQueueLen {
		return errQueueFull
	}
	r.queue = append(r.queue, path)
	return nil
}

func (r *Radio) popQueued() (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.queue) == 0 {
		return "", false
	}
	p := r.queue[0]
	r.queue = r.queue[1:]
	return p, true
}

func (r *Radio) listTracks() ([]string, error) {
	files, err := filepath.Glob(filepath.Join(r.dir, "*"))
	if err != nil {
		return nil, err
	}
	var tracks []string
	for _, f := range files {
		if strings.EqualFold(filepath.Ext(f), ".mp3") {
			tracks = append(tracks, f)
		}
	}
	sort.Strings(tracks)
	if r.shuffle {
		rand.Shuffle(len(tracks), func(i, j int) { tracks[i], tracks[j] = tracks[j], tracks[i] })
	}
	return tracks, nil
}

// Run phát lặp vô hạn. Mỗi vòng quét lại folder nên thêm/xoá file không cần restart.
func (r *Radio) Run(ctx context.Context) {
	r.next = time.Now()
	for ctx.Err() == nil {
		if !r.waitRunning(ctx) {
			return
		}
		// played: các bài đã phát từ hàng đợi trong vòng quét này, để không phát trùng lần nữa khi gặp lại trong folder.
		played := make(map[string]bool)
		// Ưu tiên bài vừa được chèn, kể cả khi folder chưa có file nào.
		r.drainQueue(ctx, played)

		tracks, err := r.listTracks()
		if len(tracks) == 0 {
			r.clearJump() // không còn bài nào để chuyển tới
			if len(played) == 0 {
				log.Printf("không có file .mp3 trong %q (err=%v), thử lại sau 3s", r.dir, err)
				r.hub.setTrack("", time.Time{}, 0)
				if !sleepCtx(ctx, 3*time.Second) {
					return
				}
				r.next = time.Now()
			}
			continue
		}
		for i := 0; i < len(tracks); {
			if ctx.Err() != nil {
				return
			}
			if !r.isRunning() {
				break
			}
			p := tracks[i]
			if played[p] {
				i++
				continue // vừa phát từ hàng đợi trong vòng quét này
			}
			r.drainQueue(ctx, played)
			if played[p] {
				i++
				continue
			}
			if err := r.playFile(ctx, p); errors.Is(err, errJump) {
				i = r.applyJump(i, tracks, played)
				continue
			} else if err != nil {
				log.Printf("bỏ qua %s: %v", filepath.Base(p), err)
			}
			i++
		}
	}
}

// applyJump xử lý yêu cầu chuyển bài đang chờ và trả về vị trí bài kế tiếp trong tracks.
func (r *Radio) applyJump(i int, tracks []string, played map[string]bool) int {
	j := r.takeJump()
	if j == nil {
		return i + 1
	}
	switch j.kind {
	case jumpNext:
		// Bài trong hàng đợi (nếu có) được ưu tiên ở vòng lặp kế tiếp.
		return i + 1
	case jumpPrev:
		n := (i - 1 + len(tracks)) % len(tracks)
		delete(played, tracks[n])
		return n
	case jumpTrack:
		for k, t := range tracks {
			if filepath.Base(t) == j.name {
				delete(played, t)
				return k
			}
		}
	}
	return i + 1
}

// drainQueue phát hết các bài đang chờ trong hàng đợi, ghi lại vào played.
func (r *Radio) drainQueue(ctx context.Context, played map[string]bool) {
	for ctx.Err() == nil && r.isRunning() {
		p, ok := r.popQueued()
		if !ok {
			return
		}
		played[p] = true
		if err := r.playFile(ctx, p); err != nil && !errors.Is(err, errJump) {
			log.Printf("bỏ qua %s: %v", filepath.Base(p), err)
		}
		if r.hasJump() {
			return
		}
	}
}

func (r *Radio) playFile(ctx context.Context, path string) error {
	if r.hasJump() {
		return errJump
	}
	if st, err := os.Stat(path); err != nil {
		return fmt.Errorf("file không còn: %w", err)
	} else if st.IsDir() || st.Size() == 0 {
		return errors.New("file rỗng hoặc không hợp lệ")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	name := filepath.Base(path)
	pos, end := audioBounds(data)
	if pos >= end {
		return errors.New("không có dữ liệu MP3")
	}
	dur := trackDuration(data[pos:end])
	if dur == 0 {
		return errors.New("không có frame MP3 hợp lệ")
	}
	if time.Since(r.next) > time.Second {
		r.next = time.Now()
	}
	// Trình duyệt dừng /stream nếu sample rate/kênh đổi giữa chừng (lỗi giải mã).
	// Khi cấu hình âm thanh khác bài trước, đóng các stream hiện có để client nối lại.
	if sig := mp3Signature(data[pos:end]); sig != "" {
		r.mu.Lock()
		changed := r.streamSig != "" && r.streamSig != sig
		r.streamSig = sig
		r.mu.Unlock()
		if changed {
			log.Printf("đổi cấu hình âm thanh, ngắt stream để client nối lại")
			r.hub.stopAll()
		}
	}
	r.hub.setTrack(name, r.next, dur)
	log.Printf("đang phát: %s", name)

	chunkStart := pos
	var chunkDur time.Duration
	jumped := false

	emit := func() bool {
		if pos == chunkStart {
			return true
		}
		if r.hasJump() {
			jumped = true
			return false
		}
		if !r.isRunning() {
			return false
		}
		// Nếu bị trễ quá nhiều (đọc đĩa chậm, tạm dừng...) thì reset đồng hồ.
		if time.Since(r.next) > time.Second {
			now := time.Now()
			r.hub.shiftTrackStart(now.Sub(r.next))
			r.next = now
		}
		if !sleepUntil(ctx, r.next) {
			return false
		}
		r.hub.broadcast(chunk{data: data[chunkStart:pos], dur: chunkDur})
		r.next = r.next.Add(chunkDur)
		chunkStart, chunkDur = pos, 0
		return true
	}

	for pos < end {
		if r.hasJump() {
			jumped = true
			break
		}
		size, dur, ok := parseFrame(data[pos:end])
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

// ---------- Parse MP3 (MPEG 1/2/2.5 Layer III) ----------

var (
	bitrateV1 = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	bitrateV2 = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	rateV1    = [3]int{44100, 48000, 32000}
	rateV2    = [3]int{22050, 24000, 16000}
)

// mp3Signature mô tả cấu hình giải mã của các frame MP3 trong b
// (phiên bản MPEG, layer, chế độ kênh, sample rate).
func mp3Signature(b []byte) string {
	for pos := 0; pos+4 <= len(b); {
		if _, _, ok := parseFrame(b[pos:]); !ok {
			pos++
			continue
		}
		h := b[pos:]
		return fmt.Sprintf("v%d-l%d-m%d-s%d", (h[1]>>3)&3, (h[1]>>1)&3, (h[3]>>6)&3, (h[2]>>2)&3)
	}
	return ""
}

// parseFrame đọc header frame ở đầu b, trả về kích thước byte và thời lượng.
func parseFrame(b []byte) (size int, dur time.Duration, ok bool) {
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return
	}
	ver := (b[1] >> 3) & 3 // 3 = MPEG1, 2 = MPEG2, 0 = MPEG2.5, 1 = reserved
	layer := (b[1] >> 1) & 3
	if ver == 1 || layer != 1 { // chỉ hỗ trợ Layer III
		return
	}
	bi, si := b[2]>>4, (b[2]>>2)&3
	if bi == 0 || bi == 15 || si == 3 {
		return
	}
	pad := int(b[2]>>1) & 1

	var br, sr, samples int
	if ver == 3 {
		br, sr, samples = bitrateV1[bi]*1000, rateV1[si], 1152
		size = 144*br/sr + pad
	} else {
		br, sr, samples = bitrateV2[bi]*1000, rateV2[si], 576
		if ver == 0 {
			sr /= 2
		}
		size = 72*br/sr + pad
	}
	dur = time.Duration(samples) * time.Second / time.Duration(sr)
	return size, dur, true
}

// trackDuration cộng thời lượng của mọi frame hợp lệ.
func trackDuration(b []byte) time.Duration {
	var total time.Duration
	for pos := 0; pos < len(b); {
		size, dur, ok := parseFrame(b[pos:])
		if !ok {
			pos++
			continue
		}
		if pos+size > len(b) {
			break
		}
		pos += size
		total += dur
	}
	return total
}

// audioBounds bỏ ID3v2 ở đầu và ID3v1 ở cuối file.
func audioBounds(d []byte) (start, end int) {
	end = len(d)
	if len(d) >= 10 && string(d[:3]) == "ID3" {
		sz := int(d[6]&0x7F)<<21 | int(d[7]&0x7F)<<14 | int(d[8]&0x7F)<<7 | int(d[9]&0x7F)
		start = 10 + sz
		if d[5]&0x10 != 0 { // có footer
			start += 10
		}
		if start > len(d) {
			start = len(d)
		}
	}
	if end-start >= 128 && string(d[end-128:end-125]) == "TAG" {
		end -= 128
	}
	return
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

// ---------- HTTP ----------

//go:embed index.html
var indexHTML string


func (h *Hub) handleStream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming không được hỗ trợ", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(http.StatusOK)
	fl.Flush()

	ch := h.subscribe()
	defer h.unsubscribe(ch)

	for {
		select {
		case <-r.Context().Done():
			return
		case c := <-ch:
			if len(c) == 0 { // radio dừng: đóng stream
				return
			}
			if _, err := w.Write(c); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

// handleTrack phục vụ file mp3 gốc (có Range) để client seek tới đúng vị trí.
func (r *Radio) handleTrack(w http.ResponseWriter, req *http.Request) {
	name := strings.TrimPrefix(req.URL.Path, "/track/")
	if name == "" || name != filepath.Base(name) || !strings.EqualFold(filepath.Ext(name), ".mp3") {
		http.NotFound(w, req)
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, req, filepath.Join(r.dir, name))
}

// trackNames liệt kê tên các file .mp3 trong folder nhạc, theo thứ tự tên.
func (r *Radio) trackNames() []string {
	files, err := filepath.Glob(filepath.Join(r.dir, "*"))
	if err != nil {
		return []string{}
	}
	out := []string{}
	for _, f := range files {
		if strings.EqualFold(filepath.Ext(f), ".mp3") {
			out = append(out, filepath.Base(f))
		}
	}
	sort.Strings(out)
	return out
}

// handleTracks: GET trả danh sách bài; POST (cần đăng nhập) tải file .mp3 lên.
func (r *Radio) handleTracks(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, r.trackNames())
	case http.MethodPost:
		if !r.auth.require(w, req) {
			return
		}
		r.handleUpload(w, req)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "dùng GET hoặc POST"})
	}
}

// cleanTrackName chuẩn hoá tên bài: chỉ giữ tên file, thêm .mp3 nếu thiếu.
func cleanTrackName(raw string) (string, bool) {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	name := filepath.Base(raw)
	if name == "" || name == "." || name == "/" || strings.HasPrefix(name, ".") {
		return "", false
	}
	for _, c := range name {
		if c < 0x20 {
			return "", false
		}
	}
	if !strings.EqualFold(filepath.Ext(name), ".mp3") {
		name += ".mp3"
	}
	if name == ".mp3" {
		return "", false
	}
	return name, true
}

func (r *Radio) handleUpload(w http.ResponseWriter, req *http.Request) {
	// Từ chối sớm, trước khi nhận nội dung file, để không ghi file tạm khi ổ đã đầy.
	if !r.hasSpaceFor(0) {
		writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": errDiskFull.Error()})
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, 300<<20)
	if err := req.ParseMultipartForm(32 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "file quá lớn hoặc form không hợp lệ"})
		return
	}
	f, hdr, err := req.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "thiếu file"})
		return
	}
	defer f.Close()
	name, ok := cleanTrackName(hdr.Filename)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tên file không hợp lệ"})
		return
	}
	dest := filepath.Join(r.dir, name)
	if _, err := os.Stat(dest); err == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "bài này đã có trong folder"})
		return
	}
	if !r.hasSpaceFor(uint64(hdr.Size)) {
		writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": errDiskFull.Error()})
		return
	}
	head := make([]byte, 3)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if !((n == 3 && string(head) == "ID3") || (n > 0 && head[0] == 0xFF)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "không phải file MP3"})
		return
	}
	// Ghi file tạm ngay trong folder nhạc (tên bắt đầu bằng "." và đuôi .tmp nên không bị
	// liệt kê là bài), rồi rename sang tên thật. Cùng folder nên rename là nguyên tử.
	tf, err := os.CreateTemp(r.dir, ".upload-*.tmp")
	if err != nil {
		log.Printf("upload %s: không tạo được file tạm: %v", name, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "không tạo được file tạm"})
		return
	}
	tmp := tf.Name()
	_, werr := tf.Write(head)
	if werr == nil {
		_, werr = io.Copy(tf, f)
	}
	if cerr := tf.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp, dest)
	}
	if werr != nil {
		os.Remove(tmp)
		log.Printf("upload %s: không lưu được file: %v", name, werr)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "không lưu được file"})
		return
	}
	r.tracksChanged()
	writeJSON(w, http.StatusCreated, map[string]string{"name": name})
}

// handleTrackItem: PUT đổi tên, DELETE xoá một bài (cần đăng nhập).
func (r *Radio) handleTrackItem(w http.ResponseWriter, req *http.Request) {
	if !r.auth.require(w, req) {
		return
	}
	old := strings.TrimPrefix(req.URL.Path, "/tracks/")
	if old == "" || old != filepath.Base(old) || strings.HasPrefix(old, ".") || !strings.EqualFold(filepath.Ext(old), ".mp3") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tên bài không hợp lệ"})
		return
	}
	src := filepath.Join(r.dir, old)
	if st, err := os.Stat(src); err != nil || st.IsDir() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "không tìm thấy bài"})
		return
	}
	switch req.Method {
	case http.MethodPut:
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body không hợp lệ"})
			return
		}
		name, ok := cleanTrackName(body.Name)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tên mới không hợp lệ"})
			return
		}
		if name == old {
			writeJSON(w, http.StatusOK, map[string]string{"name": name})
			return
		}
		dest := filepath.Join(r.dir, name)
		if _, err := os.Stat(dest); err == nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "đã có bài trùng tên"})
			return
		}
		if err := os.Rename(src, dest); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "không đổi tên được"})
			return
		}
		r.tracksChanged()
		writeJSON(w, http.StatusOK, map[string]string{"name": name})
	case http.MethodDelete:
		if err := os.Remove(src); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "không xoá được"})
			return
		}
		r.tracksChanged()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "dùng PUT hoặc DELETE"})
	}
}

// handleJump: POST (cần đăng nhập) yêu cầu chuyển bài: next, prev hoặc play một bài cụ thể.
func (r *Radio) handleJump(w http.ResponseWriter, req *http.Request, kind jumpKind) {
	if req.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "dùng POST"})
		return
	}
	if !r.auth.require(w, req) {
		return
	}
	if !r.isRunning() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "radio đang dừng"})
		return
	}
	j := jumpReq{kind: kind}
	if kind == jumpTrack {
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body không hợp lệ"})
			return
		}
		name, ok := cleanTrackName(body.Name)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tên bài không hợp lệ"})
			return
		}
		if st, err := os.Stat(filepath.Join(r.dir, name)); err != nil || st.IsDir() {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "không tìm thấy bài"})
			return
		}
		j.name = name
	}
	r.requestJump(j)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// errDiskFull là lỗi chung khi ổ đĩa không đủ chỗ nhận bài mới.
var errDiskFull = errors.New("Ổ đĩa sắp đầy, không đủ chỗ lưu bài mới")

// DiskStatus là tình trạng dung lượng ổ đĩa chứa folder nhạc (đơn vị byte).
type DiskStatus struct {
	Free    uint64  `json:"free"`    // còn trống (ghi được)
	Total   uint64  `json:"total"`   // tổng dung lượng ổ
	Pct     float64 `json:"pct"`     // phần trăm đã dùng
	MinFree uint64  `json:"minfree"` // mức trống tối thiểu để nhận bài mới; dưới mức này là sắp đầy
}

// hasSpaceFor kiểm tra ổ đĩa còn đủ chỗ cho thêm size byte mà vẫn giữ mức trống tối thiểu.
func (r *Radio) hasSpaceFor(size uint64) bool {
	if r.minFree == 0 {
		return true
	}
	d, err := diskUsage(r.dir)
	if err != nil {
		return true // không đọc được thì để việc ghi tự báo lỗi
	}
	return d.Free >= r.minFree && d.Free-r.minFree >= size
}

// diskUsage đọc dung lượng ổ đĩa chứa dir.
func diskUsage(dir string) (DiskStatus, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return DiskStatus{}, err
	}
	bsize := uint64(st.Bsize)
	total := uint64(st.Blocks) * bsize
	free := uint64(st.Bavail) * bsize
	var used uint64
	if total > free {
		used = total - free
	}
	pct := 0.0
	if total > 0 {
		pct = float64(used) / float64(total) * 100
	}
	return DiskStatus{Free: free, Total: total, Pct: pct}, nil
}

// lanURLs liệt kê các URL truy cập được qua IPv4 của máy trong mạng nội bộ.
func lanURLs(addr string) []string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var urls []string
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.IsLoopback() {
			continue
		}
		if ip4 := ipn.IP.To4(); ip4 != nil {
			urls = append(urls, "http://"+net.JoinHostPort(ip4.String(), port)+"/")
		}
	}
	return urls
}

func main() {
	dir := flag.String("dir", "./music", "folder chứa file .mp3")
	addr := flag.String("addr", ":8080", "địa chỉ lắng nghe")
	shuffle := flag.Bool("shuffle", false, "xáo trộn thứ tự mỗi vòng")
	prebuffer := flag.Duration("prebuffer", 0, "gửi sẵn audio quá khứ cho client mới (vd 1s); 0 = trễ thấp nhất")
	ytdlp := flag.String("ytdlp", "yt-dlp", "đường dẫn hoặc tên lệnh yt-dlp")
	maxMin := flag.Int("maxmin", 15, "độ dài tối đa (phút) của video YouTube được nhận")
	minFreeMB := flag.Int("minfree", 300, "dung lượng trống tối thiểu (MB) để nhận thêm bài mới; dưới mức này sẽ chặn tải lên/tải YouTube; 0 = không chặn")
	token := flag.String("token", "", "nếu khác rỗng, /add còn chấp nhận header X-Token (ngoài đăng nhập)")
	envFile := flag.String("env", ".env", "file chứa USN và PASS để đăng nhập")
	flag.Parse()

	auth := NewAuth(*envFile)
	if !auth.Enabled() {
		log.Printf("đăng nhập: chưa có USN và PASS trong %s — nút đăng nhập sẽ báo lỗi", *envFile)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var minFree uint64
	if *minFreeMB > 0 {
		minFree = uint64(*minFreeMB) << 20
	}

	hub := NewHub(*prebuffer)
	radio := &Radio{dir: *dir, shuffle: *shuffle, hub: hub, running: true, wake: make(chan struct{}, 1), auth: auth, minFree: minFree}
	go radio.Run(ctx)

	dl := NewDownloader(*ytdlp, *dir, *maxMin, *token, radio, auth, minFree)

	// /now và /jobs dùng WebSocket: server đẩy bản tin khi trạng thái đổi.
	nowRoom := newWSRoom(func() []byte { return nowJSON(hub, radio, false) })
	hub.SetOnChange(nowRoom.broadcast)
	jobsRoom := newWSRoom(func() []byte { return jobsJSON(dl) })
	dl.SetOnChange(throttle(jobsRoom.broadcast, 200*time.Millisecond))

	// /tracks và /disk cũng dùng WebSocket: đẩy lại khi bài đổi, và quét định kỳ
	// ở phía server để vẫn thấy file được thêm/xoá ngoài app.
	tracksRoom := newWSRoom(func() []byte { return tracksJSON(radio) })
	diskRoom := newWSRoom(func() []byte { return diskJSON(radio) })
	radio.SetOnTracksChange(func() {
		tracksRoom.broadcast()
		diskRoom.broadcast()
	})
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				tracksRoom.broadcast()
				diskRoom.broadcast()
			}
		}
	}()

	dl.cleanIncoming() // dọn file tải dở từ lần chạy trước, kể cả khi thiếu yt-dlp
	if dl.Available() {
		go dl.Run(ctx)
		log.Printf("YouTube: đã bật (yt-dlp=%s, tối đa %d phút/video)", *ytdlp, *maxMin)
	} else {
		log.Printf("YouTube: thiếu yt-dlp hoặc ffmpeg trong PATH — /add sẽ báo lỗi")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/stream", hub.handleStream)
	mux.HandleFunc("/now", func(w http.ResponseWriter, r *http.Request) {
		if websocket.IsWebSocketUpgrade(r) {
			nowRoom.serve(w, r, func([]byte) []byte { return nowJSON(hub, radio, true) })
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		st := hub.status()
		_ = json.NewEncoder(w).Encode(struct {
			Status
			Running bool `json:"running"`
		}{st, radio.isRunning()})
	})
	mux.HandleFunc("/track/", radio.handleTrack)
	mux.HandleFunc("/add", dl.handleAdd)
	mux.HandleFunc("/jobs", func(w http.ResponseWriter, r *http.Request) {
		if websocket.IsWebSocketUpgrade(r) {
			jobsRoom.serve(w, r, func([]byte) []byte { return jobsJSON(dl) })
			return
		}
		dl.handleJobs(w, r)
	})
	mux.HandleFunc("/tracks", func(w http.ResponseWriter, r *http.Request) {
		if websocket.IsWebSocketUpgrade(r) {
			tracksRoom.serve(w, r, func([]byte) []byte { return tracksJSON(radio) })
			return
		}
		radio.handleTracks(w, r)
	})
	mux.HandleFunc("/tracks/", radio.handleTrackItem)
	mux.HandleFunc("/api/login", auth.handleLogin)
	mux.HandleFunc("/api/logout", auth.handleLogout)
	mux.HandleFunc("/api/me", auth.handleMe)
	mux.HandleFunc("/api/radio/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "dùng POST"})
			return
		}
		if !auth.require(w, r) {
			return
		}
		radio.Start()
		writeJSON(w, http.StatusOK, map[string]bool{"running": true})
	})
	mux.HandleFunc("/api/radio/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "dùng POST"})
			return
		}
		if !auth.require(w, r) {
			return
		}
		radio.Stop()
		writeJSON(w, http.StatusOK, map[string]bool{"running": false})
	})
	mux.HandleFunc("/api/radio/next", func(w http.ResponseWriter, r *http.Request) { radio.handleJump(w, r, jumpNext) })
	mux.HandleFunc("/api/radio/prev", func(w http.ResponseWriter, r *http.Request) { radio.handleJump(w, r, jumpPrev) })
	mux.HandleFunc("/api/radio/play", func(w http.ResponseWriter, r *http.Request) { radio.handleJump(w, r, jumpTrack) })
	mux.HandleFunc("/disk", func(w http.ResponseWriter, r *http.Request) {
		if websocket.IsWebSocketUpgrade(r) {
			diskRoom.serve(w, r, func([]byte) []byte { return diskJSON(radio) })
			return
		}
		d, err := diskUsage(radio.dir)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "không đọc được dung lượng ổ đĩa"})
			return
		}
		d.MinFree = radio.minFree
		writeJSON(w, http.StatusOK, d)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(indexHTML))
	})

	// Không đặt WriteTimeout vì stream chạy vô hạn.
	srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if srv.Shutdown(sctx) != nil {
			srv.Close() // ép đóng các kết nối stream đang mở
		}
	}()

	log.Printf("radio chạy tại %s, folder nhạc: %s", *addr, *dir)
	for _, u := range lanURLs(*addr) {
		log.Printf("  mở từ máy khác cùng WiFi: %s", u)
	}
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
