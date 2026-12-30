package admin

import (
	"context"
	"net/http"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
)

// Admin text of the Live (now) card.
var (
	_ = i18n.AM("admin.branch.live_now", "Live (now)")
	_ = i18n.AM("admin.branch.live_now_desc", "These fields have a different value on live than the one in this editor.")
	_ = i18n.AM("admin.branch.live_now_page", "Branch page")
	_ = i18n.AM("admin.branch.live_now_col_live", "Live")
	_ = i18n.AM("admin.branch.live_now_col_field", "Field")
)

// branchLivePanel is the Live (now) card of an entry editor on a branch: the live values of the fields the
// branch changes, and the conflict, when there is one. Builder pages do not get it; they keep the Branch page
// comparison.
type branchLivePanel struct {
	Rows []diffRow
	// Conflict is the conflict label, "" when none.
	Conflict string
	// BranchHref is the Branch page.
	BranchHref string
}

// branchLivePanel builds the card for e, or nil off a branch, for an entry new on the branch, or when the branch
// has no item for it or the item matches live.
func (a *Admin) branchLivePanel(r *http.Request, e *entity.Entity) *branchLivePanel {
	br := branchFrom(r.Context())
	if br == nil || a.deps.Branches == nil || e == nil {
		return nil
	}
	it, err := a.deps.Branches.Item(r.Context(), br.B.ID, changeset.KindEntity, e.ID.String())
	if err != nil || it == nil || it.Op == changeset.OpDelete {
		return nil
	}
	d, err := a.branchDiff(r.Context(), *it)
	if err != nil {
		a.logger().Warn("failed to compare a branch item with live", "branch", br.B.ID, "entity", e.ID, "err", err)
		return nil
	}
	p := &branchLivePanel{Rows: d.Rows, BranchHref: a.adminPath + "/branches/" + br.B.ID.String()}
	// The check covers the whole branch, so it gets the same time limit as the list; past it the label is left out.
	ctx, cancel := context.WithTimeout(r.Context(), branchConflictBudget)
	defer cancel()
	if list, err := a.deps.Branches.Conflicts(ctx, br.B.ID); err == nil {
		for _, c := range list {
			if c.ItemID == it.ID {
				p.Conflict = a.buildConflictView(r, br.B, *it, c).Label
			}
		}
	}
	if len(p.Rows) == 0 && p.Conflict == "" {
		return nil
	}
	return p
}
