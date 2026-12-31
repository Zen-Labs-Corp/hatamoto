package admin

import (
	"context"
	"net/url"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
)

// historyButton is the header button that opens History on one object (group is a kind filter
// value). It is nil when there is no History or the role may not read it.
func (a *Admin) historyButton(ctx context.Context, group, object string) *ui.Button {
	if a.deps.History == nil || !a.can(ctx, authz.ActionAuditRead) {
		return nil
	}
	q := url.Values{"kind": {group}, "object": {object}}
	return &ui.Button{Label: "History", Icon: "clock", Variant: "ghost", Size: "sm", Href: a.adminPath + historyRel + "?" + q.Encode()}
}
