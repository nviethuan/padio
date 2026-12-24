package main

import (
	"net"
	"strings"
	"testing"
)

func TestLanURLs(t *testing.T) {
	if got := lanURLs("bad-addr"); got != nil {
		t.Fatalf("addr sai = %v, want nil", got)
	}
	for _, u := range lanURLs(":8080") {
		if !strings.HasPrefix(u, "http://") || !strings.HasSuffix(u, ":8080/") {
			t.Fatalf("URL = %q", u)
		}
		host := strings.TrimSuffix(strings.TrimPrefix(u, "http://"), ":8080/")
		ip := net.ParseIP(host)
		if ip == nil || ip.To4() == nil {
			t.Fatalf("host khong phai IPv4: %q", host)
		}
	}
}
