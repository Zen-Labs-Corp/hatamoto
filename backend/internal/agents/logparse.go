package agents

import (
	"bytes"
	"encoding/json/jsontext"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"hatamoto.dev/core/internal/jsonx"
)

// logEdge reports whether an address is a CDN edge. Unset (the default) keeps
// the logged address as is.
var logEdge atomic.Pointer[func(netip.Addr) bool]

// SetLogEdgeCheck installs the CDN edge check used for log lines. nil
// clears it. The agents package cannot import the middleware that owns the
// trust set, so the server wires the two together.
func SetLogEdgeCheck(f func(netip.Addr) bool) {
	if f == nil {
		logEdge.Store(nil)
		return
	}
	logEdge.Store(&f)
}

func isLogEdge(ip string) bool {
	f := logEdge.Load()
	if f == nil {
		return false
	}
	a, err := netip.ParseAddr(ip)
	return err == nil && (*f)(a.Unmap().WithZone(""))
}

// caddyClientIP picks the visitor address of a Caddy line. Caddy's client_ip
// (else remote_ip) is the visitor only when Caddy itself trusts the CDN;
// otherwise it is the edge. When that address is a CDN edge, the logged
// Cf-Connecting-Ip header is used if it is a valid non-edge address. The header
// is read only behind an edge hop, so a forged one from any other peer is
// ignored. Without a usable header the IP is left empty (the hit is still
// recorded and verifies as unverifiable) rather than storing the edge address.
func caddyClientIP(ip string, headers map[string][]string) string {
	ip = stripPort(ip)
	if !isLogEdge(ip) {
		return ip
	}
	for name, v := range headers {
		if !strings.EqualFold(name, "Cf-Connecting-Ip") || len(v) == 0 {
			continue
		}
		h := stripPort(strings.TrimSpace(v[0]))
		if a, err := netip.ParseAddr(h); err == nil && !isLogEdge(h) {
			return a.Unmap().String()
		}
	}
	return ""
}

// logpushLine is a Cloudflare Logpush http_requests record (the fields we use).
type logpushLine struct {
	ClientIP  string         `json:"ClientIP"`
	URI       string         `json:"ClientRequestURI"`
	Method    string         `json:"ClientRequestMethod"`
	UserAgent string         `json:"ClientRequestUserAgent"`
	Status    int            `json:"EdgeResponseStatus"`
	Bytes     int64          `json:"EdgeResponseBytes"`
	StartedAt jsontext.Value `json:"EdgeStartTimestamp"`
}

// caddyLine is a Caddy JSON access-log record.
type caddyLine struct {
	TS       jsontext.Value `json:"ts"` // float seconds (default), or a string with time_format
	Status   int            `json:"status"`
	Size     int64          `json:"size"`
	Duration float64        `json:"duration"` // seconds
	Request  struct {
		ClientIP string              `json:"client_ip"`
		RemoteIP string              `json:"remote_ip"`
		Method   string              `json:"method"`
		URI      string              `json:"uri"`
		Headers  map[string][]string `json:"headers"`
	} `json:"request"`
}

// proxyJSONLine is the documented nginx/Apache JSON shape (docs: access-log-ingest.md).
type proxyJSONLine struct {
	TS             jsontext.Value `json:"ts"`
	RemoteAddr     string         `json:"remote_addr"`
	CFConnectingIP string         `json:"cf_connecting_ip"`
	Method         string         `json:"method"`
	URI            string         `json:"uri"`
	Status         jsontext.Value `json:"status"` // number or numeric string
	Bytes          jsontext.Value `json:"bytes"`  // number, numeric string, "-" or "" (=0)
	UserAgent      string         `json:"user_agent"`
}

// ParseLogLine parses one access-log line (Cloudflare Logpush, Caddy JSON or
// the proxy JSON shape, auto-detected) into a RawHit. Combined lines are read
// only through ParseLogLineFormat. It reports false for lines that are not
// parseable or that decision 19 (as amended in the P5 review) assigns to
// another capture source: only /media/* lines (any status) are kept, because
// pages, sitemaps, llms.txt and robots.txt, 5xx included, are already recorded
// by the middleware, the backend and the robots route. Query strings are stripped.
func ParseLogLine(line []byte) (RawHit, bool) {
	return parseLogLineAt(line, time.Now())
}

// ParseLogLineFormat parses a line the tailer read, accepting the shapes of f.
func ParseLogLineFormat(line []byte, f LogFormat) (RawHit, bool) {
	return parseLineAt(line, f.kinds(), time.Now())
}

// Log timestamps outside [now-maxLogAge, now+maxLogFuture] are rejected: rows
// land in a table that is never retention-dropped, so a misconfigured
// timestamp_format must not be able to plant years-old or future data.
const (
	maxLogAge    = 7 * 24 * time.Hour
	maxLogFuture = 5 * time.Minute
)

func parseLogLineAt(line []byte, now time.Time) (RawHit, bool) {
	return parseLineAt(line, endpointKinds, now)
}

// lineStage says how far a log line got through parsing.
type lineStage uint8

const (
	lineBlank    lineStage = iota // empty after trimming: not counted
	lineUnparsed                  // not a shape the format accepts (or a required timestamp is missing)
	lineFiltered                  // a valid line the shared rules drop (not /media/, no UA, status, time window)
	lineKept
)

// parseLogLineFormatStage is ParseLogLineFormat that also reports the stage.
func parseLogLineFormatStage(line []byte, f LogFormat) (RawHit, lineStage) {
	return parseLineStage(line, f.kinds(), time.Now())
}

func parseLineAt(line []byte, kinds lineKinds, now time.Time) (RawHit, bool) {
	h, st := parseLineStage(line, kinds, now)
	return h, st == lineKept
}

func parseLineStage(line []byte, kinds lineKinds, now time.Time) (RawHit, lineStage) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return RawHit{}, lineBlank
	}
	var hit RawHit
	needTime := false // combined and proxy JSON: a missing ts must not bypass the window
	if line[0] != '{' {
		if kinds&kindCombined == 0 {
			return RawHit{}, lineUnparsed
		}
		h, ok := parseCombined(line)
		if !ok {
			return RawHit{}, lineUnparsed
		}
		hit, needTime = h, true
	} else {
		var ok bool
		if hit, needTime, ok = parseJSONKinds(line, kinds); !ok {
			return RawHit{}, lineUnparsed
		}
	}
	if needTime && hit.At.IsZero() {
		return RawHit{}, lineUnparsed
	}
	h, ok := finishHit(hit, now)
	if !ok {
		return RawHit{}, lineFiltered
	}
	return h, lineKept
}

// parseJSONKinds probes a JSON line and parses it as the first allowed shape.
func parseJSONKinds(line []byte, kinds lineKinds) (hit RawHit, needTime, ok bool) {
	var probe map[string]jsontext.Value
	if jsonx.UnmarshalPinned(line, &probe) != nil {
		return RawHit{}, false, false
	}
	switch {
	case probe["ClientRequestURI"] != nil && kinds&kindLogpush != 0:
		var l logpushLine
		if jsonx.UnmarshalPinned(line, &l) != nil {
			return RawHit{}, false, false
		}
		hit = RawHit{
			At: parseLogpushTime(l.StartedAt), UA: l.UserAgent, IP: l.ClientIP,
			Method: l.Method, Path: l.URI, Status: l.Status, Bytes: int(l.Bytes),
		}
	case probe["request"] != nil && kinds&kindCaddy != 0:
		var l caddyLine
		if jsonx.UnmarshalPinned(line, &l) != nil {
			return RawHit{}, false, false
		}
		ip := l.Request.ClientIP
		if ip == "" {
			ip = l.Request.RemoteIP
		}
		ua := ""
		if v := l.Request.Headers["User-Agent"]; len(v) > 0 {
			ua = v[0]
		}
		hit = RawHit{
			UA: ua, IP: caddyClientIP(ip, l.Request.Headers), Method: l.Request.Method, Path: l.Request.URI,
			Status: l.Status, Bytes: int(l.Size), DurationMS: int(l.Duration * 1000),
		}
		hit.At = parseCaddyTime(l.TS)
	case probe["remote_addr"] != nil && kinds&kindProxyJSON != 0:
		var l proxyJSONLine
		if jsonx.UnmarshalPinned(line, &l) != nil {
			return RawHit{}, false, false
		}
		status, ok1 := jsonInt(l.Status)
		size, ok2 := jsonInt(l.Bytes)
		if !ok1 || !ok2 {
			return RawHit{}, false, false
		}
		var hdr map[string][]string
		if c := strings.TrimSpace(l.CFConnectingIP); c != "" {
			hdr = map[string][]string{"Cf-Connecting-Ip": {c}}
		}
		hit = RawHit{
			At: parseProxyTime(l.TS), UA: l.UserAgent, IP: caddyClientIP(l.RemoteAddr, hdr),
			Method: l.Method, Path: l.URI, Status: status, Bytes: size,
		}
		needTime = true
	default:
		return RawHit{}, false, false
	}
	return hit, needTime, true
}

// finishHit applies the rules every format shares: query stripped, a user
// agent, /media/ only, a sane status and the timestamp window.
func finishHit(hit RawHit, now time.Time) (RawHit, bool) {
	if i := strings.IndexAny(hit.Path, "?#"); i >= 0 {
		hit.Path = hit.Path[:i]
	}
	if hit.UA == "" || hit.Path == "" || hit.Status < 100 || hit.Status > 599 {
		return RawHit{}, false
	}
	if !strings.HasPrefix(hit.Path, "/media/") {
		return RawHit{}, false
	}
	if !hit.At.IsZero() && (hit.At.Before(now.Add(-maxLogAge)) || hit.At.After(now.Add(maxLogFuture))) {
		return RawHit{}, false
	}
	hit.Source = SourceLog
	return hit, true
}

// jsonInt reads a JSON number or numeric string; "-" and "" count as 0.
func jsonInt(raw jsontext.Value) (int, bool) {
	s := strings.Trim(string(raw), `"`)
	if s == "" || s == "-" {
		return 0, true
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// parseProxyTime accepts RFC 3339, ISO 8601 with a colon-less offset (Apache
// %z) and the combined-log layout. Zero means unparseable.
func parseProxyTime(raw jsontext.Value) time.Time {
	s := strings.Trim(string(raw), `"`)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05Z0700", combinedTimeLayout} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// parseCaddyTime accepts Caddy's default float seconds, or a string ts
// (RFC3339 or a numeric string, from a custom time_format). Zero means unknown.
func parseCaddyTime(raw jsontext.Value) time.Time {
	s := strings.Trim(string(raw), `"`)
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC()
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 {
		return time.Time{}
	}
	if f >= 1e11 { // ms/us/ns epoch, not seconds
		return parseLogpushTime(jsontext.Value(strconv.FormatInt(int64(f), 10)))
	}
	return time.Unix(0, int64(f*float64(time.Second))).UTC()
}

// parseLogpushTime accepts RFC3339 strings or integer Unix timestamps (s, ms,
// us or ns, told apart by magnitude). Zero time means "now" to the writer.
func parseLogpushTime(raw jsontext.Value) time.Time {
	s := strings.Trim(string(raw), `"`)
	if s == "" || s == "null" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC()
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	switch {
	case n >= 1e17:
		return time.Unix(0, n).UTC()
	case n >= 1e14:
		return time.UnixMicro(n).UTC()
	case n >= 1e11:
		return time.UnixMilli(n).UTC()
	}
	return time.Unix(n, 0).UTC()
}

// stripPort removes a :port suffix from "ip:port" / "[v6]:port"; bare IPs
// (including bare IPv6) pass through.
func stripPort(s string) string {
	if strings.HasPrefix(s, "[") {
		if i := strings.Index(s, "]"); i > 0 {
			return s[1:i]
		}
	}
	if strings.Count(s, ":") == 1 {
		return s[:strings.Index(s, ":")]
	}
	return s
}
