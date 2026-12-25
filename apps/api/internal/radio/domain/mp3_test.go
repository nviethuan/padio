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

func TestParseFrame(t *testing.T) {
	size, dur, ok := ParseFrame(oneFrame())
	if !ok || size != 417 || dur != time.Duration(1152)*time.Second/44100 {
		t.Fatalf("MPEG1: size=%d dur=%v ok=%v", size, dur, ok)
	}
	// MPEG2 Layer III 64 kbps 22050 Hz
	m2 := []byte{0xFF, 0xF3, 0x80, 0x00}
	size, dur, ok = ParseFrame(m2)
	if !ok || size != 208 || dur != time.Duration(576)*time.Second/22050 {
		t.Fatalf("MPEG2: size=%d dur=%v ok=%v", size, dur, ok)
	}
	// MPEG2.5 Layer III 64 kbps 11025 Hz
	m25 := []byte{0xFF, 0xE3, 0x80, 0x00}
	size, dur, ok = ParseFrame(m25)
	if !ok || size != 417 || dur != time.Duration(576)*time.Second/11025 {
		t.Fatalf("MPEG2.5: size=%d dur=%v ok=%v", size, dur, ok)
	}
	bad := [][]byte{
		{0xFF},
		{0x00, 0x00, 0x00, 0x00},
		{0xFF, 0xEB, 0x90, 0x00}, // version reserved
		{0xFF, 0xFD, 0x90, 0x00}, // Layer II
		{0xFF, 0xFB, 0x00, 0x00}, // bitrate 0
		{0xFF, 0xFB, 0xF0, 0x00}, // bitrate 15
		{0xFF, 0xFB, 0x9C, 0x00}, // sample rate reserved
	}
	for _, b := range bad {
		if _, _, ok := ParseFrame(b); ok {
			t.Errorf("ParseFrame(%x) = ok, want false", b)
		}
	}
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

func TestAudioBoundsEdge(t *testing.T) {
	// ID3v2 co footer: bo them 10 byte
	id3 := make([]byte, 20)
	copy(id3, "ID3")
	id3[3], id3[4] = 0x03, 0x00
	id3[5] = 0x10 // co footer
	body := frames(1)
	data := append(append([]byte{}, id3...), body...)
	start, end := AudioBounds(data)
	if start != 20 || end != len(data) {
		t.Fatalf("footer: bounds = %d,%d; want 20,%d", start, end, len(data))
	}

	// ID3v2 khai bao size lon hon file: start = len(data)
	big := make([]byte, 20)
	copy(big, "ID3")
	big[9] = 100
	start, end = AudioBounds(big)
	if start != len(big) || end != len(big) {
		t.Fatalf("size lon: bounds = %d,%d; want %d,%d", start, end, len(big), len(big))
	}

	// "TAG" o dau nhung file ngan hon 128 byte thi khong cat ID3v1
	short := make([]byte, 20)
	copy(short, "TAG")
	start, end = AudioBounds(short)
	if start != 0 || end != len(short) {
		t.Fatalf("TAG ngan: bounds = %d,%d", start, end)
	}
}
