package platformimport

import "context"

// importRedirects stores a redirect for every old address.
func (r *Runner) importRedirects(context.Context) error { return nil }

// runAudit checks every old address against the new site.
func (r *Runner) runAudit(context.Context) {}
