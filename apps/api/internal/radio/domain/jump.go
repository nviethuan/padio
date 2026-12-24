package domain

import "path/filepath"

// JumpKind là loại yêu cầu chuyển bài từ client đã đăng nhập.
type JumpKind int

const (
	JumpNext JumpKind = iota + 1
	JumpPrev
	JumpTrack
)

// Jump là yêu cầu chuyển bài đang chờ xử lý.
type Jump struct {
	Kind JumpKind
	Name string // tên file (kèm .mp3) khi Kind == JumpTrack
}

// NextIndex xử lý yêu cầu chuyển bài và trả về vị trí bài kế tiếp trong tracks.
func NextIndex(j *Jump, i int, tracks []string, played map[string]bool) int {
	if j == nil {
		return i + 1
	}
	switch j.Kind {
	case JumpNext:
		// Bài trong hàng đợi (nếu có) được ưu tiên ở vòng lặp kế tiếp.
		return i + 1
	case JumpPrev:
		n := (i - 1 + len(tracks)) % len(tracks)
		delete(played, tracks[n])
		return n
	case JumpTrack:
		for k, t := range tracks {
			if filepath.Base(t) == j.Name {
				delete(played, t)
				return k
			}
		}
	}
	return i + 1
}
