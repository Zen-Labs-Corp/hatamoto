package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPreviewPinJSServed(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	s.handlePreviewPinJS(rec, httptest.NewRequest(http.MethodGet, previewPinPrefix+"pin.js", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Fatalf("content type = %q", ct)
	}
	if rec.Body.String() != string(previewPinJS) || len(previewPinJS) == 0 {
		t.Fatal("body differs from the embedded asset")
	}
}

func TestPreviewPinJSNeverWritesMarkup(t *testing.T) {
	for _, bad := range []string{"innerHTML", "insertAdjacentHTML", "eval(", "document.write", "outerHTML", "localStorage"} {
		if strings.Contains(string(previewPinJS), bad) {
			t.Errorf("preview_pin.js contains %q", bad)
		}
	}
}
