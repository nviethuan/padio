package domain

import "testing"

func TestCleanTrackName(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"Beat It", "Beat It.mp3", true},
		{" Beat It.mp3 ", "Beat It.mp3", true},
		{"song.MP3", "song.MP3", true},
		{`C:\music\a\b.mp3`, "b.mp3", true},
		{"folder/sub/song", "song.mp3", true},
		{"", "", false},
		{".", "", false},
		{"/", "", false},
		{".hidden", "", false},
		{".mp3", "", false},
		{"a\x01b.mp3", "", false},
		{"a\nb", "", false},
	}
	for _, c := range cases {
		got, ok := CleanTrackName(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("CleanTrackName(%q) = %q,%v; want %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestValidTrackName(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"a.mp3", true},
		{"Beat It.MP3", true},
		{"a.wav", false},
		{"", false},
		{"../a.mp3", false},
		{"dir/a.mp3", false},
		{".a.mp3", false},
		{"a\x01.mp3", false},
	}
	for _, c := range cases {
		if got := ValidTrackName(c.name); got != c.want {
			t.Errorf("ValidTrackName(%q) = %v; want %v", c.name, got, c.want)
		}
	}
}
