package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnonymiseRequestLog(t *testing.T) {
	logged := func(anonymise bool) string {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, nil))
		h := RequestLogger(logger, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if anonymise {
				AnonymiseRequestLog(r.Context())
			}
			w.WriteHeader(http.StatusTeapot)
		}))
		req := httptest.NewRequest("POST", "/forms/x/submit", nil)
		req.RemoteAddr = "203.0.113.9:5000"
		req.Header.Set("User-Agent", "Agent/1.0")
		h.ServeHTTP(httptest.NewRecorder(), req)
		return buf.String()
	}
	if line := logged(false); !strings.Contains(line, "remote_addr=203.0.113.9:5000") || !strings.Contains(line, "user_agent=Agent/1.0") {
		t.Errorf("normal request lost its address or agent:\n%s", line)
	}
	line := logged(true)
	if strings.Contains(line, "remote_addr") || strings.Contains(line, "user_agent") || strings.Contains(line, "203.0.113.9") || strings.Contains(line, "Agent/1.0") {
		t.Errorf("anonymised line holds visitor data:\n%s", line)
	}
	if !strings.Contains(line, "path=/forms/x/submit") || !strings.Contains(line, "status=418") {
		t.Errorf("anonymised line lost method, path or status:\n%s", line)
	}
	AnonymiseRequestLog(httptest.NewRequest("GET", "/", nil).Context()) // outside the logger: no panic
}
