package server

import "context"

// HistoryYears is the cap on published history in years; nil keeps it forever.
func (a versionRetentionAdmin) HistoryYears(ctx context.Context) (*int, error) {
	return a.site.HistoryRetentionYears(ctx)
}

// SetHistoryYears saves the cap; nil keeps history forever.
func (a versionRetentionAdmin) SetHistoryYears(ctx context.Context, years *int) error {
	return a.site.SetHistoryRetentionYears(ctx, years)
}
