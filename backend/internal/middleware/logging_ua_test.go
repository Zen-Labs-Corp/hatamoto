package middleware

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRequestLoggerShortUserAgent(t *testing.T) {
	hidden := func(p string) bool { return strings.HasPrefix(p, "/s/") }
	logged := func(opts []LogOption, path, ua string) string {
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, nil))
		h := RequestLogger(logger, nil, opts...)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("User-Agent", ua)
		h.ServeHTTP(httptest.NewRecorder(), req)
		var rec struct {
			UA string `json:"user_agent"`
		}
		if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
			t.Fatalf("log line: %v\n%s", err, buf.String())
		}
		return rec.UA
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
	got = logged(opt, "/s/abc", strings.Repeat("é", 30))
	if !utf8.ValidString(got) || !strings.HasSuffix(got, "...") {
		t.Errorf("multi-byte: user_agent %q", got)
	}
}
