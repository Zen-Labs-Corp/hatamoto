package siteaccess

import "context"

type auditKey struct{}

// WithAudit marks an in-process request of an import's URL audit. The gate
// lets it through, as it does a signed-in owner: behind a coming soon page
// every address answers 200, so the audit would pass whatever is missing. Only
// server code can set it, never a visitor.
func WithAudit(ctx context.Context) context.Context {
	return context.WithValue(ctx, auditKey{}, true)
}

// IsAudit reports a request marked by WithAudit.
func IsAudit(ctx context.Context) bool {
	on, _ := ctx.Value(auditKey{}).(bool)
	return on
}
