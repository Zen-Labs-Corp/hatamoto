package admin

import (
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// downloadRefusal is the one answer for every refused download, so the page
// learns nothing about the route's status, type or size.
const downloadRefusal = "This file could not be downloaded."

// downloadTypes maps the served media types to the extension a saved name must carry.
var downloadTypes = map[string]string{"text/csv": "csv", "application/pdf": "pdf", "application/json": "json"}

// bridgeDownload runs a plugin route with GET and serves its answer as a file
// when it is a 200 CSV, PDF or JSON attachment within the output cap.
func (a *Admin) bridgeDownload(w http.ResponseWriter, r *http.Request, pk PackageAdmin, plugin string, cu *CurrentUser, req bridgeRequest) {
	if (req.Method != "" && req.Method != http.MethodGet) || !validBridgePath(req.Path) {
		a.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad route"})
		return
	}
	res := pk.CallRoute(r.Context(), plugin, http.MethodGet, strings.TrimPrefix(req.Path, "/"), bridgeQuery(req.Query), nil, *cu)
	ctype, ext, typeOK := downloadType(res.ContentType)
	disp, dparams, err := mime.ParseMediaType(res.Disposition)
	if res.Status != http.StatusOK || !typeOK || len(res.Body) > sdk.MaxOutputBytes || err != nil || disp != "attachment" {
		a.writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": map[string]string{"code": "permission_denied", "message": downloadRefusal}})
		return
	}
	name := downloadName(dparams["filename"], ext)
	a.audit(r, "plugin.download", "plugin:"+plugin, map[string]any{"route": auditRoute(req.Path), "filename": name, "bytes": len(res.Body)})
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Content-Length", strconv.Itoa(len(res.Body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res.Body)
}

// downloadType normalises a route's Content-Type: the media type, plus its
// charset for the text types; ok is false outside the allowed list.
func downloadType(raw string) (ctype, ext string, ok bool) {
	mt, params, err := mime.ParseMediaType(raw)
	if err != nil {
		return "", "", false
	}
	if ext, ok = downloadTypes[mt]; !ok {
		return "", "", false
	}
	out := map[string]string{}
	if cs := params["charset"]; cs != "" && mt != "application/pdf" {
		out["charset"] = cs
	}
	if ctype = mime.FormatMediaType(mt, out); ctype == "" {
		ctype = mt
	}
	return ctype, ext, true
}

// auditRoute caps the recorded route path at 256 bytes, cut on a rune boundary.
func auditRoute(p string) string {
	if len(p) <= 256 {
		return p
	}
	n := 256
	for n > 0 && !utf8.RuneStart(p[n]) {
		n--
	}
	return p[:n]
}

// downloadName keeps the route's filename when it is plain, else download.<ext>.
func downloadName(name, ext string) string {
	n := utf8.RuneCountInString(name)
	ok := utf8.ValidString(name) && n >= 1 && n <= 120 && !strings.HasPrefix(name, ".") &&
		!strings.ContainsAny(name, `/\"';:*?<>|`) && strings.HasSuffix(strings.ToLower(name), "."+ext)
	for _, c := range name {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			ok = false
		}
	}
	if !ok {
		return "download." + ext
	}
	return name
}
