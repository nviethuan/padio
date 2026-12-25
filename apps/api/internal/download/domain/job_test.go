package domain

import "testing"

func TestValidateYouTubeURL(t *testing.T) {
	good := []string{
		"https://www.youtube.com/watch?v=abc",
		"https://youtu.be/abc",
		"https://music.youtube.com/watch?v=abc",
		"  http://m.youtube.com/watch?v=abc  ",
	}
	for _, raw := range good {
		if _, err := ValidateYouTubeURL(raw); err != nil {
			t.Errorf("ValidateYouTubeURL(%q) = %v, want nil", raw, err)
		}
	}
	bad := []string{
		"",
		"https://vimeo.com/123",
		"ftp://youtube.com/watch?v=abc",
		"javascript:alert(1)",
		"https://youtube.com.evil.com/watch?v=abc",
	}
	for _, raw := range bad {
		if _, err := ValidateYouTubeURL(raw); err == nil {
			t.Errorf("ValidateYouTubeURL(%q) = nil, want error", raw)
		}
	}
}

func TestParsePercent(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{" 42.3%", 42, true},
		{"42.5%", 43, true},
		{"101%", 100, true},
		{"-4%", 0, true},
		{"abc", 0, false},
	}
	for _, c := range cases {
		got, err := ParsePercent(c.in)
		if (err == nil) != c.ok || (c.ok && got != c.want) {
			t.Errorf("ParsePercent(%q) = %d,%v; want %d,%v", c.in, got, err, c.want, c.ok)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	cases := map[int]string{
		-5:   "0 giây",
		0:    "0 giây",
		59:   "59 giây",
		61:   "1 phút 01 giây",
		3661: "1 giờ 01 phút",
	}
	for sec, want := range cases {
		if got := FormatDuration(sec); got != want {
			t.Errorf("FormatDuration(%d) = %q; want %q", sec, got, want)
		}
	}
}
