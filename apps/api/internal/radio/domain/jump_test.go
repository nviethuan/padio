package domain

import "testing"

func TestNextIndex(t *testing.T) {
	tracks := []string{"a.mp3", "b.mp3", "c.mp3"}

	if got := NextIndex(nil, 0, tracks, map[string]bool{}); got != 1 {
		t.Fatalf("khong co jump: got %d, want 1", got)
	}
	if got := NextIndex(&Jump{Kind: JumpNext}, 1, tracks, map[string]bool{}); got != 2 {
		t.Fatalf("next: got %d, want 2", got)
	}

	played := map[string]bool{"c.mp3": true}
	if got := NextIndex(&Jump{Kind: JumpPrev}, 0, tracks, played); got != 2 {
		t.Fatalf("prev tu 0: got %d, want 2", got)
	}
	if played["c.mp3"] {
		t.Fatal("prev phai xoa bai duoc chon khoi played")
	}

	played = map[string]bool{"b.mp3": true}
	if got := NextIndex(&Jump{Kind: JumpTrack, Name: "b.mp3"}, 2, tracks, played); got != 1 {
		t.Fatalf("play b: got %d, want 1", got)
	}
	if played["b.mp3"] {
		t.Fatal("play track phai xoa khoi played")
	}

	if got := NextIndex(&Jump{Kind: JumpTrack, Name: "x.mp3"}, 1, tracks, map[string]bool{}); got != 2 {
		t.Fatalf("play bai khong co: got %d, want 2", got)
	}
}
