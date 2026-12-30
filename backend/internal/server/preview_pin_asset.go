package server

import (
	"bytes"
	_ "embed"
	"net/http"
	"time"
)

//go:embed preview_pin.js
var previewPinJS []byte

// previewPinPrefix is the proxied path prefix of the preview pin routes. Static same-host
// installs proxy /-/ only, so the pin layer is not served under /theme/assets/.
const previewPinPrefix = "/-/preview/"

// handlePreviewPinJS serves the pin layer that preview sites with comments load.
func (s *Server) handlePreviewPinJS(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=300")
	h.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "pin.js", time.Time{}, bytes.NewReader(previewPinJS))
}
