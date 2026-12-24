package domain

import (
	"testing"
	"time"
)

// oneFrame tạo một frame MPEG1 Layer III 128 kbps, 44100 Hz, stereo (417 byte).
func oneFrame() []byte {
	f := make([]byte, 417)
	f[0], f[1], f[2], f[3] = 0xFF, 0xFB, 0x90, 0x00
	return f
}

func frames(n int) []byte {
	var out []byte
	for i := 0; i < n; i++ {
		out = append(out, oneFrame()...)
	}
	return out
}

func TestTrackDuration(t *testing.T) {
	frameDur := time.Duration(1152) * time.Second / 44100
	for _, n := range []int{1, 3, 10} {
		got := TrackDuration(frames(n))
		want := frameDur * time.Duration(n)
		if got != want {
			t.Fatalf("%d frame: got %v, want %v", n, got, want)
		}
	}
	if TrackDuration([]byte("not an mp3")) != 0 {
		t.Fatal("du lieu khong phai mp3 phai co thoi luong 0")
	}
}

func TestMP3Signature(t *testing.T) {
	got := MP3Signature(frames(2))
	if got != "v3-l1-m0-s0" {
		t.Fatalf("signature = %q", got)
	}
	if MP3Signature([]byte("abc")) != "" {
		t.Fatal("du lieu khong hop le phai tra chuoi rong")
	}
}

func TestAudioBounds(t *testing.T) {
	id3 := make([]byte, 20)
	copy(id3, "ID3")
	id3[3], id3[4] = 0x03, 0x00
	id3[9] = 10 // size 10 byte
	body := frames(2)
	tag := make([]byte, 128)
	copy(tag, "TAG")

	data := append(append(append([]byte{}, id3...), body...), tag...)
	start, end := AudioBounds(data)
	if start != 20 {
		t.Fatalf("start = %d, want 20", start)
	}
	if end != 20+len(body) {
		t.Fatalf("end = %d, want %d", end, 20+len(body))
	}
	if TrackDuration(data[start:end]) == 0 {
		t.Fatal("du lieu sau khi cat ID3 phai co frame hop le")
	}

	plain := frames(1)
	start, end = AudioBounds(plain)
	if start != 0 || end != len(plain) {
		t.Fatalf("khong co ID3: bounds = %d,%d", start, end)
	}
}
