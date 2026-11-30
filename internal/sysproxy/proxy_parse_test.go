package sysproxy

import "testing"

func TestParseWindowsProxyServer(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"127.0.0.1:7897", "http://127.0.0.1:7897"},
		{"http://127.0.0.1:7897", "http://127.0.0.1:7897"},
		{"http=127.0.0.1:7890;https=127.0.0.1:7891", "http://127.0.0.1:7891"},
		{"http=127.0.0.1:7890", "http://127.0.0.1:7890"},
		{"socks=127.0.0.1:1080", "socks5://127.0.0.1:1080"},
		{"ftp=127.0.0.1:21;https=127.0.0.1:8080", "http://127.0.0.1:8080"},
	}
	for _, tc := range cases {
		if got := ParseWindowsProxyServer(tc.raw); got != tc.want {
			t.Fatalf("ParseWindowsProxyServer(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
