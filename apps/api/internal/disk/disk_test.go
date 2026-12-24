package disk

import (
	"math"
	"testing"
)

func TestHasSpaceForNoMinFree(t *testing.T) {
	c := NewChecker("/khong-ton-tai", 0)
	if !c.HasSpaceFor(1 << 50) {
		t.Fatal("minfree = 0 thi luon du cho")
	}
	st := c.Status()
	if st.MinFree != 0 {
		t.Fatalf("MinFree = %d, want 0", st.MinFree)
	}
}

func TestHasSpaceForRealDir(t *testing.T) {
	dir := t.TempDir()
	c := NewChecker(dir, 1)
	if !c.HasSpaceFor(0) {
		t.Fatal("con cho voi size 0")
	}
	if c.HasSpaceFor(math.MaxUint64) {
		t.Fatal("size qua lon phai tra false")
	}
	st := c.Status()
	if st.MinFree != 1 || st.Total == 0 || st.Free == 0 {
		t.Fatalf("status = %+v", st)
	}
	if st.Pct < 0 || st.Pct > 100 {
		t.Fatalf("Pct = %v, want 0..100", st.Pct)
	}
}

func TestHasSpaceForUnknownDir(t *testing.T) {
	c := NewChecker("/khong-ton-tai", 5)
	if !c.HasSpaceFor(1 << 40) {
		t.Fatal("khong doc duoc o dia thi cho ghi")
	}
	st := c.Status()
	if st.MinFree != 5 || st.Total != 0 || st.Free != 0 || st.Pct != 0 {
		t.Fatalf("status = %+v", st)
	}
}
