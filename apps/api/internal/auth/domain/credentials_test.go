package domain

import "testing"

func TestCredentialsEnabled(t *testing.T) {
	cases := []struct {
		c    Credentials
		want bool
	}{
		{Credentials{Username: "u", Password: "p"}, true},
		{Credentials{Username: "u"}, false},
		{Credentials{Password: "p"}, false},
		{Credentials{}, false},
	}
	for _, tc := range cases {
		if got := tc.c.Enabled(); got != tc.want {
			t.Errorf("Enabled(%+v) = %v, want %v", tc.c, got, tc.want)
		}
	}
}

func TestCredentialsMatches(t *testing.T) {
	c := Credentials{Username: "admin", Password: "secret"}
	if !c.Matches("admin", "secret") {
		t.Fatal("dung thong tin phai khop")
	}
	bad := [][2]string{
		{"admin", "wrong"},
		{"wrong", "secret"},
		{"Admin", "secret"},
		{"admin", "Secret"},
		{"", ""},
		{"admin", ""},
		{"", "secret"},
	}
	for _, pair := range bad {
		if c.Matches(pair[0], pair[1]) {
			t.Errorf("Matches(%q, %q) = true, want false", pair[0], pair[1])
		}
	}
}
