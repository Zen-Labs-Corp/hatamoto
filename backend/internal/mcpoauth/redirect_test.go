package mcpoauth

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/idna"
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
		{"https://my_app.example/cb", false},
		{"https://ab--cd.example/cb", false},
		{"https://bü.example/cb", true},
	}
	for _, c := range cases {
		err := ValidRedirectURI(c.uri)
		if (err == nil) != c.ok {
			t.Errorf("ValidRedirectURI(%.40q) err=%v, want ok=%v", c.uri, err, c.ok)
		}
		if err == nil {
			if RedirectOrigin(c.uri) == "" {
				t.Errorf("accepted %.40q has an empty RedirectOrigin", c.uri)
			}
			if _, err := RedirectWith(c.uri, nil); err != nil {
				t.Errorf("accepted %.40q: RedirectWith: %v", c.uri, err)
			}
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

func TestRedirectWith(t *testing.T) {
	asciiB, err := idna.Lookup.ToASCII("bü.example")
	if err != nil {
		t.Fatal(err)
	}
	p := url.Values{"code": {"c1"}, "state": {"s1"}, "iss": {"https://site.example"}}
	tail := "code=c1&iss=https%3A%2F%2Fsite.example&state=s1"
	cases := []struct{ name, raw, want string }{
		{"plain", "https://client.example/cb", "https://client.example/cb?" + tail},
		{"query kept", "https://client.example/cb?x=1&y", "https://client.example/cb?x=1&y&" + tail},
		{"space", "https://client.example/cb?a=b c", "https://client.example/cb?a=b%20c&" + tail},
		{"non-ascii", "https://client.example/cb?a=é", "https://client.example/cb?a=%C3%A9&" + tail},
		{"specials", "https://client.example/cb?a=\"<>'", "https://client.example/cb?a=%22%3C%3E%27&" + tail},
		{"stray percent", "https://client.example/cb?a=%zz", "https://client.example/cb?a=%25zz&" + tail},
		{"trailing percent", "https://client.example/cb?a=%4", "https://client.example/cb?a=%254&" + tail},
		{"valid escape kept", "https://client.example/cb?a=%41", "https://client.example/cb?a=%41&" + tail},
		{"path space", "https://client.example/a b", "https://client.example/a%20b?" + tail},
		{"idn host", "https://bü.example/cb", "https://" + asciiB + "/cb?" + tail},
		{"loopback port", "http://127.0.0.1:8123/cb", "http://127.0.0.1:8123/cb?" + tail},
		{"ipv6 port", "http://[::1]:8123/cb", "http://[::1]:8123/cb?" + tail},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := RedirectWith(c.raw, p)
			if err != nil || got != c.want {
				t.Fatalf("RedirectWith(%q) = %q, %v; want %q", c.raw, got, err, c.want)
			}
			if strings.Contains(got, "#") {
				t.Fatalf("fragment in %q", got)
			}
		})
	}
	t.Run("no params keeps query", func(t *testing.T) {
		got, err := RedirectWith("https://client.example/cb?x=1", nil)
		if err != nil || got != "https://client.example/cb?x=1" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("state round-trips", func(t *testing.T) {
		state := "a b&c=é"
		got, err := RedirectWith("https://client.example/cb?x=1", url.Values{"state": {state}})
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(got)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Get("state") != state || q.Get("x") != "1" {
			t.Fatalf("query = %v", q)
		}
	})
	for _, raw := range []string{"https://client.example/cb#f", "mailto:a@client.example", "/cb", "https:///cb", ""} {
		if _, err := RedirectWith(raw, p); !errors.Is(err, ErrRedirectURI) {
			t.Errorf("RedirectWith(%q) err = %v, want ErrRedirectURI", raw, err)
		}
	}
}

func TestRedirectOrigin(t *testing.T) {
	asciiB, _ := idna.Lookup.ToASCII("bü.example")
	cases := map[string]string{
		"https://client.example/cb?x=1": "https://client.example",
		"https://bü.example/cb":         "https://" + asciiB,
		"http://127.0.0.1:8123/cb":      "http://127.0.0.1:8123",
		"http://[::1]:8123/cb":          "http://[::1]:8123",
		"/cb":                           "",
		"%zz":                           "",
	}
	for raw, want := range cases {
		if got := RedirectOrigin(raw); got != want {
			t.Errorf("RedirectOrigin(%q) = %q, want %q", raw, got, want)
		}
	}
}
