package server

import (
	"context"
	"net/url"
	"time"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/history"
)

var _ admin.HistoryReader = (*history.Store)(nil)

// HistoryYears is the cap on published history in years; nil keeps it forever.
func (a versionRetentionAdmin) HistoryYears(ctx context.Context) (*int, error) {
	return a.site.HistoryRetentionYears(ctx)
}

// SetHistoryYears saves the cap; nil keeps history forever.
func (a versionRetentionAdmin) SetHistoryYears(ctx context.Context, years *int) error {
	return a.site.SetHistoryRetentionYears(ctx, years)
}

// asOfLink is the public entry that shows the site as it was at at, then opens next. Site-relative:
// the admin and the site share this server and the session cookie.
func (s *Server) asOfLink(at time.Time, next string) string {
	return asOfEntryPath + "?" + asOfParam + "=" + url.QueryEscape(at.UTC().Format(time.RFC3339Nano)) + "&next=" + url.QueryEscape(next)
}
