package disk

import (
	"errors"
	"syscall"
)

// ErrFull là lỗi chung khi ổ đĩa không đủ chỗ nhận bài mới.
var ErrFull = errors.New("Ổ đĩa sắp đầy, không đủ chỗ lưu bài mới")

// Status là tình trạng dung lượng ổ đĩa chứa folder nhạc (đơn vị byte).
type Status struct {
	Free    uint64  `json:"free"`    // còn trống (ghi được)
	Total   uint64  `json:"total"`   // tổng dung lượng ổ
	Pct     float64 `json:"pct"`     // phần trăm đã dùng
	MinFree uint64  `json:"minfree"` // mức trống tối thiểu để nhận bài mới; dưới mức này là sắp đầy
}

// usage là dung lượng đọc được từ hệ điều hành.
type usage struct {
	Free  uint64
	Total uint64
	Pct   float64
}

// Checker kiểm tra dung lượng ổ đĩa chứa folder nhạc.
type Checker struct {
	dir     string
	minFree uint64
}

// NewChecker tạo Checker cho folder dir với mức trống tối thiểu minFree (byte).
func NewChecker(dir string, minFree uint64) *Checker {
	return &Checker{dir: dir, minFree: minFree}
}

// HasSpaceFor kiểm tra ổ đĩa còn đủ chỗ cho thêm size byte mà vẫn giữ mức trống tối thiểu.
func (c *Checker) HasSpaceFor(size uint64) bool {
	if c.minFree == 0 {
		return true
	}
	u, err := c.usage()
	if err != nil {
		return true // không đọc được thì để việc ghi tự báo lỗi
	}
	return u.Free >= c.minFree && u.Free-c.minFree >= size
}

// Status trả về tình trạng ổ đĩa kèm mức trống tối thiểu đã cấu hình.
func (c *Checker) Status() Status {
	st := Status{MinFree: c.minFree}
	u, err := c.usage()
	if err != nil {
		return st
	}
	st.Free, st.Total, st.Pct = u.Free, u.Total, u.Pct
	return st
}

// usage đọc dung lượng ổ đĩa chứa folder nhạc.
func (c *Checker) usage() (usage, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(c.dir, &st); err != nil {
		return usage{}, err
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
	return usage{Free: free, Total: total, Pct: pct}, nil
}
