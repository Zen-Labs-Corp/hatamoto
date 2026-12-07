package agents

import (
	"bufio"
	"os"
	"testing"
	"time"
)

func readLines(t *testing.T, name string) []string {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out
}

func TestParseCombinedFixtures(t *testing.T) {
	const ua = "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; GPTBot/1.2; +https://openai.com/gptbot)"
	nginx := readLines(t, "nginx-combined.log")
	apache := readLines(t, "apache-combined.log")
	cases := []struct {
		name string
		line string
		want RawHit
	}{
		{"nginx query kept raw", nginx[0], RawHit{At: time.Date(2025, 10, 9, 20, 55, 36, 0, time.UTC), UA: ua,
			IP: "20.171.206.1", Method: "GET", Path: "/media/2025/a.png?w=640", Status: 200, Bytes: 4821}},
		{"trailing XFF ignored", nginx[1], RawHit{At: time.Date(2025, 10, 9, 20, 56, 1, 0, time.UTC), UA: "ClaudeBot/1.0",
			IP: "198.51.100.4", Method: "GET", Path: "/media/c.jpg", Status: 200, Bytes: 1024}},
		{"nginx x22 escapes", nginx[2], RawHit{At: time.Date(2025, 10, 9, 20, 57, 10, 0, time.UTC), UA: `Bot "quoted" agent/1.0`,
			IP: "198.51.100.5", Method: "GET", Path: "/media/d.png", Status: 200, Bytes: 512}},
		{"304 size 0", nginx[3], RawHit{At: time.Date(2025, 10, 9, 20, 58, 20, 0, time.UTC), UA: "PerplexityBot/1.0",
			IP: "198.51.100.6", Method: "GET", Path: "/media/e.png", Status: 304}},
		{"apache ipv6, dash size, utc, escapes", apache[0], RawHit{At: time.Date(2025, 10, 9, 20, 1, 2, 0, time.UTC),
			UA: `ClaudeBot/1.0 "quoted" back\slash`, IP: "2001:db8::1", Method: "GET", Path: "/media/b.pdf", Status: 200}},
		{"vhost https", apache[4], RawHit{At: time.Date(2025, 10, 9, 20, 1, 2, 0, time.UTC), UA: "GPTBot/1.2",
			IP: "203.0.113.9", Method: "GET", Path: "/media/a.png", Status: 200, Bytes: 4821}},
		{"vhost http 304", apache[5], RawHit{At: time.Date(2025, 10, 9, 20, 4, 5, 0, time.UTC), UA: "ClaudeBot/1.0",
			IP: "198.51.100.7", Method: "GET", Path: "/media/v.png", Status: 304}},
		{"vhost ipv6 client", apache[6], RawHit{At: time.Date(2025, 10, 9, 20, 5, 6, 0, time.UTC), UA: "PerplexityBot/1.0",
			IP: "2001:db8::2", Method: "GET", Path: "/media/w.pdf", Status: 200}},
	}
	for _, c := range cases {
		got, ok := parseCombined([]byte(c.line))
		if !ok || got != c.want {
			t.Errorf("%s: ok=%v\n got %+v\nwant %+v", c.name, ok, got, c.want)
		}
	}
}

func TestParseCombinedInvalidUTF8(t *testing.T) {
	line := `198.51.100.1 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 1 "-" "bad\xFFbyte"`
	got, ok := parseCombined([]byte(line))
	if !ok || got.UA != "bad\uFFFDbyte" {
		t.Fatalf("ok=%v ua=%q", ok, got.UA)
	}
}

func TestParseCombinedRejects(t *testing.T) {
	apache := readLines(t, "apache-combined.log")
	good := `198.51.100.1 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 1 "-" "UA"`
	if _, ok := parseCombined([]byte(good)); !ok {
		t.Fatal("control line must parse")
	}
	for name, line := range map[string]string{
		"common format":      apache[1],
		"dash request":       apache[2],
		"garbage":            apache[3],
		"empty":              "",
		"unterminated quote": `198.51.100.1 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1 200 1 "-" "UA"`,
		"unterminated ua":    `198.51.100.1 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 1 "-" "UA`,
		"bad time":           `198.51.100.1 - - [yesterday] "GET /media/a.png HTTP/1.1" 200 1 "-" "UA"`,
		"no time":            `198.51.100.1 - - "GET /media/a.png HTTP/1.1" 200 1 "-" "UA"`,
		"bad status":         `198.51.100.1 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" ok 1 "-" "UA"`,
		"bad size":           `198.51.100.1 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 big "-" "UA"`,
		"vhost common":       apache[7],
		"vhost no time":      `example.com:443 198.51.100.1 - - "GET /media/a.png HTTP/1.1" 200 1 "-" "UA"`,
		"ipv6 common":        `2001:db8::1 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 1`,
		"vhost bad port":     `example.com:http 198.51.100.1 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 1 "-" "UA"`,
		"one-word request":   `198.51.100.1 - - [09/Oct/2025:13:55:36 -0700] "GET" 200 1 "-" "UA"`,
	} {
		if _, ok := parseCombined([]byte(line)); ok {
			t.Errorf("%s: must be rejected", name)
		}
	}
}

func TestParseCombinedEdgeIP(t *testing.T) {
	line := `172.64.0.9 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 1 "-" "UA"`
	if h, _ := parseCombined([]byte(line)); h.IP != "172.64.0.9" {
		t.Fatalf("no edge check keeps the address: %q", h.IP)
	}
	withLogEdge(t)
	if h, ok := parseCombined([]byte(line)); !ok || h.IP != "" {
		t.Fatalf("edge address must give an empty IP: ok=%v %q", ok, h.IP)
	}
}

func TestLogFormatKinds(t *testing.T) {
	all := kindLogpush | kindCaddy | kindProxyJSON | kindCombined
	for f, want := range map[LogFormat]lineKinds{
		"": all, LogFormatAuto: all, "bogus": all,
		LogFormatCaddy: kindLogpush | kindCaddy, LogFormatCombined: kindCombined, LogFormatJSON: kindProxyJSON,
	} {
		if got := f.kinds(); got != want {
			t.Errorf("%q kinds=%b want %b", f, got, want)
		}
	}
	if LogFormat("").String() != "auto" || LogFormatJSON.String() != "json" {
		t.Error("String()")
	}
}
