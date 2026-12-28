package domain

// Parse MP3 (MPEG 1/2/2.5 Layer III) để tính thời lượng và cấu hình giải mã.

import (
	"fmt"
	"time"
)

var (
	bitrateV1 = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	bitrateV2 = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	rateV1    = [3]int{44100, 48000, 32000}
	rateV2    = [3]int{22050, 24000, 16000}
)

// StreamSignature là MPEG1 Layer III, hai kênh, 44100 Hz.
const StreamSignature = "v3-l1-m0-s0"

// MP3Signature mô tả cấu hình giải mã của frame MP3 đầu tiên trong b
// (phiên bản MPEG, layer, số kênh, sample rate).
func MP3Signature(b []byte) string {
	for pos := 0; pos+4 <= len(b); {
		if _, _, ok := ParseFrame(b[pos:]); !ok {
			pos++
			continue
		}
		h := b[pos:]
		// Stereo, joint stereo và dual channel đều giải mã ra hai kênh.
		mode := h[3] >> 6
		if mode != 3 {
			mode = 0
		}
		return fmt.Sprintf("v%d-l%d-m%d-s%d", (h[1]>>3)&3, (h[1]>>1)&3, mode, (h[2]>>2)&3)
	}
	return ""
}

// ParseFrame đọc header frame ở đầu b, trả về kích thước byte và thời lượng.
func ParseFrame(b []byte) (size int, dur time.Duration, ok bool) {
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

// TrackDuration cộng thời lượng của mọi frame hợp lệ.
func TrackDuration(b []byte) time.Duration {
	var total time.Duration
	for pos := 0; pos < len(b); {
		size, dur, ok := ParseFrame(b[pos:])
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

// AudioBounds bỏ ID3v2 ở đầu và ID3v1 ở cuối file.
func AudioBounds(d []byte) (start, end int) {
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
