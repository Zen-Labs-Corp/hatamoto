package pluginhost

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestRedactFetchErrDropsQuery(t *testing.T) {
	in := &url.Error{Op: "Get", URL: "https://api.example.com/x?app_id=SECRETKEY&d=1", Err: errors.New("connection refused")}
	got := redactFetchErr(in)
	if strings.Contains(got.Error(), "SECRETKEY") || strings.Contains(got.Error(), "api.example.com") {
		t.Fatalf("url leaked: %v", got)
	}
	if !strings.Contains(got.Error(), "connection refused") {
		t.Fatalf("cause lost: %v", got)
	}
	plain := errors.New("x")
	if redactFetchErr(plain) != plain {
		t.Fatal("non-url error changed")
	}
}
