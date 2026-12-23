package admin

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/core/internal/csvx"
	"hatamoto.dev/core/internal/redirect"
)

// handleRedirectsExport streams every redirect rule (filtered by ?q= as the
// list is) as CSV, a page at a time. The columns re-import through the
// Redirects screen's import as they are.
func (a *Admin) handleRedirectsExport(w http.ResponseWriter, r *http.Request) {
	rs, ok := a.redirectStore(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	list, total, err := rs.ListRedirects(r.Context(), redirect.RedirectListParams{Search: q, Page: 1, PerPage: exportPageSize})
	if err != nil {
		a.logger().Error("export redirects failed", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The redirects could not be exported.")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="redirects-`+time.Now().UTC().Format("20060102")+`.csv"`)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	cw := csv.NewWriter(w)
	_, _ = w.Write([]byte(csvx.BOM)) // BOM: spreadsheets read UTF-8 correctly
	_ = cw.Write([]string{"source", "target", "code", "enabled"})
	rc := http.NewResponseController(w)
	for page, written := 1, 0; ; {
		for _, rd := range list {
			if written >= exportMaxRows {
				_ = cw.Write([]string{"# export truncated at " + strconv.Itoa(exportMaxRows) + " redirects; search to export the rest"})
				cw.Flush()
				return
			}
			written++
			_ = cw.Write([]string{csvx.Safe(rd.SourcePath), csvx.Safe(rd.TargetURL), strconv.Itoa(rd.StatusCode), strconv.FormatBool(rd.IsActive)})
		}
		cw.Flush()
		_ = rc.Flush()
		if len(list) == 0 || written >= total || r.Context().Err() != nil {
			return
		}
		page++
		if list, total, err = rs.ListRedirects(r.Context(), redirect.RedirectListParams{Search: q, Page: page, PerPage: exportPageSize}); err != nil {
			// The status line is gone; end the file visibly rather than silently short.
			a.logger().Error("export redirects failed", "err", err)
			_ = cw.Write([]string{"# export stopped: the database could not be read"})
			cw.Flush()
			return
		}
	}
}
