package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func statusHandler(code int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) })
}

func TestRequestLoggerLevelByStatus(t *testing.T) {
	cases := []struct {
		status int
		level  string
	}{
		{http.StatusTooManyRequests, "level=DEBUG"},
		{http.StatusOK, "level=INFO"},
		{http.StatusNotFound, "level=INFO"},
	}
	for _, c := range cases {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
		RequestLogger(logger, nil)(statusHandler(c.status)).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
		out := buf.String()
		if !strings.Contains(out, c.level) || !strings.Contains(out, "status="+strconv.Itoa(c.status)) {
			t.Errorf("status %d: want %s in\n%s", c.status, c.level, out)
		}
	}
}

func TestRequestLoggerDropsTooManyRequestsAtInfo(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	RequestLogger(logger, nil)(statusHandler(http.StatusTooManyRequests)).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	if buf.Len() != 0 {
		t.Fatalf("429 logged at Info:\n%s", buf.String())
	}
}

func TestLoggedPathIsValidUTF8(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	RequestLogger(logger, nil)(statusHandler(http.StatusOK)).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/a%ffb", nil))
	out := buf.String()
	if !utf8.ValidString(out) || !strings.Contains(out, "path=\"/a\uFFFDb\"") {
		t.Fatalf("request log path:\n%q", out)
	}

	buf.Reset()
	panicking := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })
	RecoveryLogger(logger, nil)(panicking).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/a%ffb", nil))
	out = buf.String()
	if out == "" || !utf8.ValidString(out) {
		t.Fatalf("panic log path:\n%q", out)
	}
}
