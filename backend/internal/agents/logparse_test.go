package agents

import (
	"bufio"
	"net/netip"
	"os"
	"testing"
	"time"
)

// fixtureNow is just after the fixtures' timestamps (2025-10-09).
var fixtureNow = time.Date(2025, 10, 10, 0, 0, 0, 0, time.UTC)

func parseLogFixture(t *testing.T, name string) []RawHit {
	t.Helper()
	return parseFixtureKinds(t, name, endpointKinds)
}

func parseLogFixtureFormat(t *testing.T, name string, f LogFormat) []RawHit {
	t.Helper()
	return parseFixtureKinds(t, name, f.kinds())
}

func parseFixtureKinds(t *testing.T, name string, kinds lineKinds) []RawHit {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []RawHit
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if h, ok := parseLineAt(sc.Bytes(), kinds, fixtureNow); ok {
			out = append(out, h)
		}
	}
	return out
}

func TestParseLogpushFixture(t *testing.T) {
	hits := parseLogFixture(t, "logpush.ndjson")
	// media 200 kept, page 200 skipped, page 503 skipped (the middleware owns
	// pages, 5xx included), media 404 IPv6 kept, garbage skipped
	if len(hits) != 2 {
		t.Fatalf("want 2 hits, got %d: %+v", len(hits), hits)
	}
	m := hits[0]
	if m.Path != "/media/abc/hero.png" || m.Status != 200 || m.Bytes != 5120 || m.Source != SourceLog ||
		m.IP != "20.171.206.1" || m.Method != "GET" {
		t.Fatalf("media hit: %+v", m)
	}
	if !m.At.Equal(time.Unix(0, 1760000000000000000)) {
		t.Fatalf("ns timestamp: %v", m.At)
	}
	if hits[1].IP != "2001:db8::1" || hits[1].Status != 404 {
		t.Fatalf("ipv6 hit: %+v", hits[1])
	}
}

func TestParseCaddyFixture(t *testing.T) {
	hits := parseLogFixture(t, "caddy.ndjson")
	if len(hits) != 2 { // the 200 /blog line is not media
		t.Fatalf("want 2 hits, got %d: %+v", len(hits), hits)
	}
	m := hits[0]
	if m.IP != "20.171.206.1" {
		t.Fatalf("client_ip must win over remote_ip: %q", m.IP)
	}
	if m.Path != "/media/abc/hero.png" || m.DurationMS != 12 || m.Bytes != 5120 || m.Source != SourceLog || m.Status != 200 {
		t.Fatalf("caddy media hit: %+v", m)
	}
	if m.UA == "" || m.At.Unix() != 1760000000 {
		t.Fatalf("ua/ts: %+v", m)
	}
	e := hits[1]
	if e.IP != "2001:db8::7" || e.Status != 502 || e.DurationMS != 1500 {
		t.Fatalf("media 5xx hit with remote_ip fallback: %+v", e)
	}
}

// Pages, sitemaps and robots are recorded by other sources even when they
// fail, so a log 5xx on them must not be stored a second time.
func TestParseLogLineSkipsNonMedia5xx(t *testing.T) {
	for _, uri := range []string{"/pricing", "/sitemap.xml", "/llms.txt", "/robots.txt", "/blog/x"} {
		line := `{"ClientRequestURI":"` + uri + `","ClientRequestUserAgent":"GPTBot/1.2","EdgeResponseStatus":503}`
		if h, ok := ParseLogLine([]byte(line)); ok {
			t.Errorf("5xx on %s must be skipped, got %+v", uri, h)
		}
	}
	media := `{"ClientRequestURI":"/media/a.png","ClientRequestUserAgent":"GPTBot/1.2","EdgeResponseStatus":503}`
	if _, ok := ParseLogLine([]byte(media)); !ok {
		t.Error("media 5xx must be kept")
	}
}

func TestParseLogLineGarbage(t *testing.T) {
	for _, in := range []string{"", "   ", "{", "[]", "null", `{"a":1}`, `{"request":"x"}`,
		`{"ClientRequestURI":5}`, `{"request":{"uri":"/media/x"},"status":200}`,
		`{"ClientRequestURI":"/media/x","ClientRequestUserAgent":"GPTBot","EdgeResponseStatus":0}`} {
		if h, ok := ParseLogLine([]byte(in)); ok {
			t.Errorf("%q should be skipped, got %+v", in, h)
		}
	}
}

func TestStripPort(t *testing.T) {
	for in, want := range map[string]string{
		"1.2.3.4": "1.2.3.4", "1.2.3.4:80": "1.2.3.4", "[::1]:80": "::1", "2001:db8::1": "2001:db8::1", "": "",
	} {
		if got := stripPort(in); got != want {
			t.Errorf("stripPort(%q)=%q want %q", in, got, want)
		}
	}
}

func TestParseLogLineTimestampBounds(t *testing.T) {
	now := time.Date(2025, 10, 10, 12, 0, 0, 0, time.UTC)
	logpush := func(ts time.Time) string {
		return `{"ClientRequestURI":"/media/a.png","ClientRequestUserAgent":"GPTBot/1.2","EdgeResponseStatus":200,"EdgeStartTimestamp":"` +
			ts.Format(time.RFC3339) + `"}`
	}
	cases := []struct {
		name string
		ts   time.Time
		keep bool
	}{
		{"fresh", now.Add(-time.Hour), true},
		{"6d23h old", now.Add(-7*24*time.Hour + time.Hour), true},
		{"8d old", now.Add(-8 * 24 * time.Hour), false},
		{"year old", now.AddDate(-1, 0, 0), false},
		{"4m future", now.Add(4 * time.Minute), true},
		{"10m future", now.Add(10 * time.Minute), false},
		{"far future", now.AddDate(5, 0, 0), false},
	}
	for _, c := range cases {
		if _, ok := parseLogLineAt([]byte(logpush(c.ts)), now); ok != c.keep {
			t.Errorf("%s: kept=%v want %v", c.name, ok, c.keep)
		}
	}
	// No timestamp at all means "now" and is kept.
	if _, ok := parseLogLineAt([]byte(`{"ClientRequestURI":"/media/a.png","ClientRequestUserAgent":"GPTBot/1.2","EdgeResponseStatus":200}`), now); !ok {
		t.Error("missing timestamp must be kept")
	}
}

func TestParseCaddyStringTimestamp(t *testing.T) {
	now := time.Date(2025, 10, 9, 9, 0, 0, 0, time.UTC)
	want := time.Date(2025, 10, 9, 8, 53, 20, 0, time.UTC)
	for _, ts := range []string{`"2025-10-09T08:53:20Z"`, `"1760000000"`, `1760000000`, `"1760000000.0"`} {
		line := `{"ts":` + ts + `,"request":{"client_ip":"1.2.3.4","method":"GET","uri":"/media/a.png","headers":{"User-Agent":["GPTBot/1.2"]}},"status":200}`
		h, ok := parseLogLineAt([]byte(line), now)
		if !ok || !h.At.Equal(want) {
			t.Errorf("ts %s: ok=%v at=%v want %v", ts, ok, h.At, want)
		}
	}
}

func withLogEdge(t *testing.T) {
	t.Helper()
	cf := CloudflareFallback()
	SetLogEdgeCheck(func(a netip.Addr) bool {
		for _, p := range cf {
			if p.Contains(a) {
				return true
			}
		}
		return false
	})
	t.Cleanup(func() { SetLogEdgeCheck(nil) })
}

// Without an edge check the logged address is used as is (existing behaviour),
// and the Logpush ClientIP is the visitor either way.
func TestLogIPNoEdgeCheck(t *testing.T) {
	hits := parseLogFixture(t, "logpush.ndjson")
	if hits[0].IP != "20.171.206.1" {
		t.Fatalf("logpush ClientIP: %q", hits[0].IP)
	}
	if hits = parseLogFixture(t, "caddy.ndjson"); hits[0].IP != "20.171.206.1" {
		t.Fatalf("caddy client_ip: %q", hits[0].IP)
	}
	cdn := parseLogFixture(t, "caddy-cdn.ndjson")
	if cdn[0].IP != "172.64.0.9" || cdn[2].IP != "203.0.113.50" {
		t.Fatalf("edge address must be kept when no check is set: %q %q", cdn[0].IP, cdn[2].IP)
	}
}

func TestLogIPBehindCDN(t *testing.T) {
	withLogEdge(t)
	hits := parseLogFixture(t, "caddy-cdn.ndjson")
	if len(hits) != 5 {
		t.Fatalf("want 5 hits, got %d", len(hits))
	}
	want := []struct{ path, ip string }{
		{"/media/a.png", "20.171.206.1"}, // edge + header: visitor
		{"/media/b.png", ""},             // edge, no header: no IP rather than the edge
		{"/media/c.png", "203.0.113.50"}, // forged header, non-edge peer: ignored
		{"/media/d.png", ""},             // header is itself an edge address
		{"/media/e.png", ""},             // header not an address
	}
	for i, w := range want {
		if hits[i].Path != w.path || hits[i].IP != w.ip {
			t.Errorf("hit %d: path=%s ip=%q, want %s %q", i, hits[i].Path, hits[i].IP, w.path, w.ip)
		}
	}
	// Logpush and a correct Caddy client_ip are untouched by the check.
	if h := parseLogFixture(t, "logpush.ndjson"); h[0].IP != "20.171.206.1" || h[1].IP != "2001:db8::1" {
		t.Fatalf("logpush: %+v", h)
	}
	if h := parseLogFixture(t, "caddy.ndjson"); h[0].IP != "20.171.206.1" {
		t.Fatalf("caddy client_ip: %+v", h[0])
	}
}

func TestParseCombinedFixturesEndToEnd(t *testing.T) {
	nginx := parseLogFixtureFormat(t, "nginx-combined.log", LogFormatCombined)
	if len(nginx) != 4 {
		t.Fatalf("nginx: want 4 hits, got %d: %+v", len(nginx), nginx)
	}
	h := nginx[0]
	if h.Path != "/media/2025/a.png" || h.IP != "20.171.206.1" || h.Status != 200 || h.Bytes != 4821 ||
		h.Method != "GET" || h.Source != SourceLog || !h.At.Equal(time.Date(2025, 10, 9, 20, 55, 36, 0, time.UTC)) {
		t.Fatalf("nginx hit: %+v", h)
	}
	apache := parseLogFixtureFormat(t, "apache-combined.log", LogFormatCombined)
	// common, "-" request and garbage lines are dropped; the three vhost_combined lines are kept
	if len(apache) != 4 {
		t.Fatalf("apache: want 4 hits, got %d: %+v", len(apache), apache)
	}
	if apache[1].IP != "203.0.113.9" {
		t.Fatalf("vhost hit must carry the client, not the vhost: %+v", apache[1])
	}
	if a := apache[0]; a.IP != "2001:db8::1" || a.Bytes != 0 || a.UA != `ClaudeBot/1.0 "quoted" back\slash` || a.Source != SourceLog {
		t.Fatalf("apache hit: %+v", a)
	}
}

func TestParseProxyJSONFixture(t *testing.T) {
	hits := parseLogFixture(t, "proxy-json.ndjson")
	if len(hits) != 5 {
		t.Fatalf("want 5 hits, got %d: %+v", len(hits), hits)
	}
	if h := hits[0]; h.Path != "/media/a.png" || h.IP != "20.171.206.1" || h.Bytes != 4821 || h.Source != SourceLog ||
		!h.At.Equal(time.Date(2025, 10, 9, 20, 55, 36, 0, time.UTC)) {
		t.Fatalf("nginx line: %+v", h)
	}
	if h := hits[1]; h.IP != "2001:db8::1" || h.Bytes != 0 || h.UA != `ClaudeBot/1.0 "q"` ||
		!h.At.Equal(time.Date(2025, 10, 9, 20, 1, 2, 0, time.UTC)) {
		t.Fatalf("apache line: %+v", h)
	}
	if h := hits[2]; h.IP != "172.64.0.9" { // no edge check: address kept
		t.Fatalf("edge line without check: %+v", h)
	}
	if h := hits[4]; h.Status != 200 || h.Bytes != 0 {
		t.Fatalf("string status and '-' bytes: %+v", h)
	}
}

func TestProxyJSONEdgeIP(t *testing.T) {
	withLogEdge(t)
	hits := parseLogFixture(t, "proxy-json.ndjson")
	if hits[2].IP != "20.171.206.1" {
		t.Fatalf("edge with header: %q", hits[2].IP)
	}
	if hits[3].IP != "" {
		t.Fatalf("edge without header: %q", hits[3].IP)
	}
	line := `172.64.0.9 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 1 "-" "UA"`
	if h, ok := parseLineAt([]byte(line), LogFormatCombined.kinds(), fixtureNow); !ok || h.IP != "" {
		t.Fatalf("combined edge: ok=%v %q", ok, h.IP)
	}
}

// New kinds must never accept a zero or out-of-window timestamp.
func TestParseNewKindsSafetyRules(t *testing.T) {
	now := time.Date(2025, 10, 10, 12, 0, 0, 0, time.UTC)
	combined := func(ts time.Time, path, status, ua string) string {
		return `198.51.100.1 - - [` + ts.Format(combinedTimeLayout) + `] "GET ` + path + ` HTTP/1.1" ` + status + ` 1 "-" "` + ua + `"`
	}
	proxy := func(ts time.Time, path, status, ua string) string {
		return `{"ts":"` + ts.Format(time.RFC3339) + `","remote_addr":"198.51.100.1","method":"GET","uri":"` + path +
			`","status":` + status + `,"bytes":1,"user_agent":"` + ua + `"}`
	}
	shapes := map[string]func(time.Time, string, string, string) string{"combined": combined, "json": proxy}
	for name, mk := range shapes {
		cases := []struct {
			desc string
			line string
			keep bool
		}{
			{"fresh", mk(now.Add(-time.Hour), "/media/a.png", "200", "UA"), true},
			{"8d old", mk(now.Add(-8*24*time.Hour), "/media/a.png", "200", "UA"), false},
			{"10m future", mk(now.Add(10*time.Minute), "/media/a.png", "200", "UA"), false},
			{"not media", mk(now, "/page", "200", "UA"), false},
			{"status 99", mk(now, "/media/a.png", "99", "UA"), false},
			{"status 600", mk(now, "/media/a.png", "600", "UA"), false},
			{"empty UA", mk(now, "/media/a.png", "200", ""), false},
		}
		for _, c := range cases {
			if _, ok := parseLineAt([]byte(c.line), LogFormatAuto.kinds(), now); ok != c.keep {
				t.Errorf("%s/%s: kept=%v want %v", name, c.desc, ok, c.keep)
			}
		}
	}
	for _, line := range []string{
		`{"remote_addr":"198.51.100.1","method":"GET","uri":"/media/a.png","status":200,"user_agent":"UA"}`,
		`{"ts":"garbage","remote_addr":"198.51.100.1","method":"GET","uri":"/media/a.png","status":200,"user_agent":"UA"}`,
		`{"ts":"2025-10-10T11:00:00Z","remote_addr":"198.51.100.1","method":"GET","uri":"/media/a.png","status":"abc","user_agent":"UA"}`,
	} {
		if _, ok := parseLineAt([]byte(line), LogFormatAuto.kinds(), now); ok {
			t.Errorf("must be rejected: %s", line)
		}
	}
}

func TestParseLineKindSeparation(t *testing.T) {
	combined := `198.51.100.1 - - [09/Oct/2025:13:55:36 -0700] "GET /media/a.png HTTP/1.1" 200 1 "-" "GPTBot/1.2"`
	proxy := readLines(t, "proxy-json.ndjson")[0]
	caddy := readLines(t, "caddy.ndjson")[0]
	logpush := readLines(t, "logpush.ndjson")[0]
	if _, ok := ParseLogLine([]byte(combined)); ok {
		t.Error("the endpoint must reject combined lines")
	}
	if _, ok := parseLineAt([]byte(proxy), LogFormatCaddy.kinds(), fixtureNow); ok {
		t.Error("caddy format must reject proxy JSON")
	}
	if _, ok := parseLineAt([]byte(caddy), LogFormatJSON.kinds(), fixtureNow); ok {
		t.Error("json format must reject caddy lines")
	}
	if _, ok := parseLineAt([]byte(proxy), LogFormatCombined.kinds(), fixtureNow); ok {
		t.Error("combined format must reject JSON")
	}
	for name, line := range map[string]string{"combined": combined, "proxy": proxy, "caddy": caddy, "logpush": logpush} {
		if _, ok := parseLineAt([]byte(line), LogFormatAuto.kinds(), fixtureNow); !ok {
			t.Errorf("auto must accept %s", name)
		}
	}
}
