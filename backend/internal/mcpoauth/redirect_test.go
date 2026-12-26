package mcpoauth

import (
	"strings"
	"testing"
)

func TestValidRedirectURI(t *testing.T) {
	long := "https://client.example/" + strings.Repeat("a", 2049-len("https://client.example/"))
	cases := []struct {
		uri string
		ok  bool
	}{
		{"https://client.example/cb", true},
		{"http://127.0.0.1:8123/cb", true},
		{"http://[::1]/cb", true},
		{"http://[::1]:8123/cb", true},
		{"", false},
		{long, false},
		{"http://localhost:8123/cb", false},
		{"http://10.0.0.1/cb", false},
		{"http://client.example/cb", false},
		{"vendor-app://cb", false},
		{"https://user@client.example/cb", false},
		{"//client.example/cb", false},
		{"/cb", false},
		{"https://client.example/cb#frag", false},
		{"http://127.0.0.1.example/cb", false},
		{"https:///cb", false},
	}
	for _, c := range cases {
		err := ValidRedirectURI(c.uri)
		if (err == nil) != c.ok {
			t.Errorf("ValidRedirectURI(%.40q) err=%v, want ok=%v", c.uri, err, c.ok)
		}
	}
}

func TestMatchRedirect(t *testing.T) {
	cases := []struct {
		name string
		reg  []string
		got  string
		want bool
	}{
		{"exact https", []string{"https://client.example/cb"}, "https://client.example/cb", true},
		{"other path", []string{"https://client.example/cb"}, "https://client.example/cb2", false},
		{"https port never relaxed", []string{"https://client.example/cb"}, "https://client.example:8443/cb", false},
		{"loopback port varies", []string{"http://127.0.0.1/cb"}, "http://127.0.0.1:5000/cb", true},
		{"loopback registered port", []string{"http://127.0.0.1:8123/cb"}, "http://127.0.0.1:5000/cb", true},
		{"loopback other path", []string{"http://127.0.0.1/cb"}, "http://127.0.0.1:5000/cb2", false},
		{"loopback other host", []string{"http://127.0.0.1/cb"}, "http://[::1]:5000/cb", false},
		{"loopback v6", []string{"http://[::1]/cb"}, "http://[::1]:5000/cb", true},
		{"loopback query differs", []string{"http://127.0.0.1/cb?a=1"}, "http://127.0.0.1:5000/cb?a=2", false},
		{"loopback fragment", []string{"http://127.0.0.1/cb"}, "http://127.0.0.1:5000/cb#x", false},
		{"loopback userinfo", []string{"http://127.0.0.1/cb"}, "http://u@127.0.0.1:5000/cb", false},
		{"localhost not relaxed", []string{"http://localhost/cb"}, "http://localhost:5000/cb", false},
		{"https vs http", []string{"https://127.0.0.1/cb"}, "http://127.0.0.1:5000/cb", false},
		{"empty list", nil, "http://127.0.0.1:5000/cb", false},
	}
	for _, c := range cases {
		if got := MatchRedirect(c.reg, c.got); got != c.want {
			t.Errorf("%s: MatchRedirect(%v, %q) = %v, want %v", c.name, c.reg, c.got, got, c.want)
		}
	}
}
