package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestRequestLoggerShortUserAgent(t *testing.T) {
	hidden := func(p string) bool { return strings.HasPrefix(p, "/s/") }
	logged := func(opts []LogOption, path, ua string) string {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, nil))
		h := RequestLogger(logger, nil, opts...)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("User-Agent", ua)
		h.ServeHTTP(httptest.NewRecorder(), req)
		line := buf.String()
		i := strings.Index(line, "user_agent=")
		if i < 0 {
			t.Fatalf("no user_agent in log line:\n%s", line)
		}
		v := strings.TrimSpace(line[i+len("user_agent="):])
		if u, err := strconv.Unquote(v); err == nil {
			return u
		}
		return v
	}
	opt := []LogOption{ShortUserAgent(hidden)}
	ua := "Agent/1.0 " + strings.Repeat("x", 200)

	got := logged(opt, "/s/abc", ua)
	if !strings.HasPrefix(got, "Agent/1.0 ") || len(got) > ShortUserAgentLen+3 || got == ua {
		t.Errorf("hidden path: user_agent %q", got)
	}
	if got := logged(opt, "/other", ua); got != ua {
		t.Errorf("other path: user_agent %q", got)
	}
	if got := logged(nil, "/s/abc", ua); got != ua {
		t.Errorf("no option: user_agent %q", got)
	}
	// "a" shifts the 2-byte runes so the byte cut lands inside one.
	multi := "a" + strings.Repeat("é", 30)
	if utf8.RuneStart(multi[ShortUserAgentLen]) {
		t.Fatalf("test input does not cut inside a rune at %d", ShortUserAgentLen)
	}
	got = logged(opt, "/s/abc", multi)
	body := strings.TrimSuffix(got, "...")
	if !utf8.ValidString(got) || body == got || !strings.HasPrefix(multi, body) {
		t.Errorf("multi-byte: user_agent %q", got)
	}
}

func TestRequestLoggerUserAgentControlChars(t *testing.T) {
	for _, short := range []bool{false, true} {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, nil))
		var opts []LogOption
		if short {
			opts = append(opts, ShortUserAgent(func(string) bool { return true }))
		}
		h := RequestLogger(logger, nil, opts...)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		req := httptest.NewRequest("GET", "/x", nil)
		req.Header.Set("User-Agent", "Agent\r\nlevel=ERROR msg=forged\x00\x1b[31m\x7f")
		h.ServeHTTP(httptest.NewRecorder(), req)
		line := buf.String()
		i := strings.Index(line, "user_agent=")
		if i < 0 {
			t.Fatalf("short=%v: no user_agent in %q", short, line)
		}
		v := strings.TrimSpace(line[i+len("user_agent="):])
		if u, err := strconv.Unquote(v); err == nil {
			v = u
		}
		if strings.ContainsFunc(v, unicode.IsControl) {
			t.Errorf("short=%v: control characters survive in %q", short, v)
		}
	}
}
