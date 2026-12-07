package agents

import (
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// LogFormat selects which access-log line shapes a reader accepts. "" is auto.
type LogFormat string

const (
	LogFormatAuto     LogFormat = "auto"
	LogFormatCaddy    LogFormat = "caddy"    // Caddy JSON and Logpush (the pre-existing reader)
	LogFormatCombined LogFormat = "combined" // nginx/Apache combined
	LogFormatJSON     LogFormat = "json"     // the documented proxy JSON shape
)

type lineKinds uint8

const (
	kindLogpush lineKinds = 1 << iota
	kindCaddy
	kindProxyJSON
	kindCombined
	endpointKinds = kindLogpush | kindCaddy | kindProxyJSON // POST /agent-logs stays JSON-only
)

// kinds maps a format to the line shapes it accepts. "" and unknown values
// behave as auto.
func (f LogFormat) kinds() lineKinds {
	switch f {
	case LogFormatCaddy:
		return kindLogpush | kindCaddy
	case LogFormatCombined:
		return kindCombined
	case LogFormatJSON:
		return kindProxyJSON
	default:
		return kindLogpush | kindCaddy | kindProxyJSON | kindCombined
	}
}

func (f LogFormat) String() string {
	if f == "" {
		return string(LogFormatAuto)
	}
	return string(f)
}

const combinedTimeLayout = "02/Jan/2006:15:04:05 -0700"

// parseCombined reads `host ident user [time] "request" status size "referer" "ua"`
// plus any trailing fields (nginx `main` appends "$http_x_forwarded_for": ignored).
// It returns the raw fields; the common tail in logparse.go applies the /media/,
// status and window rules. Lines without the referer and user agent fields
// (Apache `common`) are rejected.
//
// It also reads Apache vhost_combined (`%v:%p` first, Debian other_vhosts_access.log):
// only when the line does not parse as combined, a leading host:port token is
// dropped and the rest is parsed again. The vhost is ignored.
func parseCombined(line []byte) (RawHit, bool) {
	s := string(line) // copy: the tailer reuses its buffer
	if h, ok := parseCombinedFields(s); ok {
		return h, true
	}
	vhost, rest, ok := cutToken(s)
	if !ok || !isVhostPort(vhost) {
		return RawHit{}, false
	}
	return parseCombinedFields(rest)
}

// isVhostPort reports whether tok looks like %v:%p: a non-empty name, a colon and a
// port 1..65535, and not a bare IP address (a plain IPv6 client is not a vhost).
func isVhostPort(tok string) bool {
	if _, err := netip.ParseAddr(tok); err == nil {
		return false
	}
	i := strings.LastIndexByte(tok, ':')
	if i <= 0 || i == len(tok)-1 {
		return false
	}
	p, err := strconv.Atoi(tok[i+1:])
	return err == nil && p >= 1 && p <= 65535
}

func parseCombinedFields(s string) (RawHit, bool) {
	host, s, ok := cutToken(s)
	if !ok {
		return RawHit{}, false
	}
	if _, s, ok = cutToken(s); !ok { // ident
		return RawHit{}, false
	}
	if _, s, ok = cutToken(s); !ok { // user
		return RawHit{}, false
	}
	if !strings.HasPrefix(s, "[") {
		return RawHit{}, false
	}
	end := strings.IndexByte(s, ']')
	if end < 0 {
		return RawHit{}, false
	}
	at, err := time.Parse(combinedTimeLayout, s[1:end])
	if err != nil {
		return RawHit{}, false
	}
	s = strings.TrimLeft(s[end+1:], " ")

	req, s, ok := cutQuoted(s)
	if !ok {
		return RawHit{}, false
	}
	parts := strings.Fields(req)
	if len(parts) != 2 && len(parts) != 3 {
		return RawHit{}, false
	}
	s = strings.TrimLeft(s, " ")

	statusTok, s, ok := cutToken(s)
	if !ok {
		return RawHit{}, false
	}
	status, err := strconv.Atoi(statusTok)
	if err != nil {
		return RawHit{}, false
	}
	sizeTok, s, ok := cutToken(s)
	if !ok {
		return RawHit{}, false
	}
	size := 0
	if sizeTok != "-" {
		if size, err = strconv.Atoi(sizeTok); err != nil {
			return RawHit{}, false
		}
	}
	if _, s, ok = cutQuoted(s); !ok { // referer
		return RawHit{}, false
	}
	s = strings.TrimLeft(s, " ")
	ua, _, ok := cutQuoted(s)
	if !ok {
		return RawHit{}, false
	}
	return RawHit{
		At: at.UTC(), UA: ua, IP: caddyClientIP(host, nil),
		Method: parts[0], Path: parts[1], Status: status, Bytes: size,
	}, true
}

// cutToken splits off the first space-delimited token. It needs a non-empty
// token followed by a space.
func cutToken(s string) (tok, rest string, ok bool) {
	i := strings.IndexByte(s, ' ')
	if i <= 0 {
		return "", "", false
	}
	return s[:i], strings.TrimLeft(s[i+1:], " "), true
}

// cutQuoted expects s to start with '"' and ends at the first unescaped '"'. It
// decodes \" \\ and \xHH (nginx writes " as \x22) and keeps other \c sequences
// as is. The result is made valid UTF-8 (U+FFFD), like the JSON readers do.
func cutQuoted(s string) (val, rest string, ok bool) {
	if !strings.HasPrefix(s, `"`) {
		return "", "", false
	}
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			return strings.ToValidUTF8(b.String(), "\uFFFD"), s[i+1:], true
		case c == '\\' && i+1 < len(s):
			switch n := s[i+1]; {
			case n == '"' || n == '\\':
				b.WriteByte(n)
				i++
			case n == 'x' && i+3 < len(s):
				v, err := strconv.ParseUint(s[i+2:i+4], 16, 8)
				if err != nil {
					b.WriteByte(c)
					continue
				}
				b.WriteByte(byte(v))
				i += 3
			default:
				b.WriteByte(c)
			}
		default:
			b.WriteByte(c)
		}
	}
	return "", "", false
}
