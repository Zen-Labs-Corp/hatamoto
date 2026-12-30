package admin

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// Admin text of the list marks and the branch heading suffix.
var (
	msgBranchMarkChanged = i18n.AM("admin.branch.on_changed", "Changed on branch")
	msgBranchMarkNew     = i18n.AM("admin.branch.on_new", "New on branch")
	msgBranchMarkDeleted = i18n.AM("admin.branch.on_deleted", "Deleted on branch")
	msgBranchColMark     = i18n.AM("admin.branch.col_mark", "Branch")
	msgBranchHeading     = i18n.AM("admin.branch.heading_suffix", "(on branch {name})")
)

// branchMarks is the per-page lookup of what the branch changed for kind: key -> "changed", "new" or "deleted". It is
// nil off a branch and when the lookup fails, and it costs one query.
func (a *Admin) branchMarks(ctx context.Context, kind changeset.Kind) map[string]string {
	b := branchFrom(ctx)
	if b == nil || a.deps.Branches == nil {
		return nil
	}
	marks, err := a.deps.Branches.Marks(ctx, b.B.ID, kind)
	if err != nil {
		a.logger().Warn("failed to read the branch marks", "kind", string(kind), "err", err)
		return nil
	}
	return marks
}

// hasNewMark reports whether marks has an entry new on the branch.
func hasNewMark(marks map[string]string) bool {
	for _, m := range marks {
		if m == "new" {
			return true
		}
	}
	return false
}

// branchBadge is the badge of a mark, nil for no mark.
func (a *Admin) branchBadge(r *http.Request, mark string) *ui.Badge {
	switch mark {
	case "changed":
		return &ui.Badge{Label: a.T(r, msgBranchMarkChanged), Kind: "info"}
	case "new":
		return &ui.Badge{Label: a.T(r, msgBranchMarkNew), Kind: "info"}
	case "deleted":
		return &ui.Badge{Label: a.T(r, msgBranchMarkDeleted), Kind: "warning"}
	}
	return nil
}

// markTable adds the Branch column to t, one cell per row (marks is the page's branchMarks), when the request works on a branch. A row's ID is the id of
// its object, or the id of its source key for an entry new on the branch. Off a branch the table is unchanged.
func (a *Admin) markTable(r *http.Request, t *ui.Table, marks map[string]string) {
	if branchFrom(r.Context()) == nil {
		return
	}
	t.Columns = append(t.Columns, ui.Col{Key: "branch", Label: a.T(r, msgBranchColMark)})
	for i := range t.Rows {
		id := t.Rows[i].ID
		mark, ok := marks[id]
		if !ok {
			mark = marks[newKeyPrefix+id]
		}
		t.Rows[i].Cells = append(t.Rows[i].Cells, ui.Cell{Badge: a.branchBadge(r, mark)})
	}
}

// branchHeading adds the branch name to a list heading on a branch.
func (a *Admin) branchHeading(r *http.Request, title string) string {
	b := branchFrom(r.Context())
	if b == nil {
		return title
	}
	return title + " " + a.T(r, msgBranchHeading, i18n.Arg{Name: "name", Value: b.B.Name})
}

// branchNewRows are the list rows of the branch's new entries of the type with slug schema, for the first page of
// that type's list. status is the list's status filter; withChildren and withAuthor say which optional columns the
// table has, so the rows line up.
func (a *Admin) branchNewRows(r *http.Request, status, schema string, withChildren, withAuthor bool) []ui.Row {
	var rows []ui.Row
	l := a.requestLocalizer(r)
	for _, n := range a.branchNewEntities(r.Context(), schema) {
		if status != "" && status != string(n.Status) {
			continue
		}
		id := n.ID.String()
		href := a.adminPath + "/entities/" + id
		cells := []ui.Cell{{Text: n.Name, Link: href}}
		if withChildren {
			cells = append(cells, ui.Cell{Text: "-"})
		}
		cells = append(cells, ui.Cell{Badge: statusBadge(l, n.Status)})
		if withAuthor {
			cells = append(cells, ui.Cell{Text: "-"})
		}
		cells = append(cells, ui.Cell{Text: "-"})
		rows = append(rows, ui.Row{ID: id, Label: n.Name, Cells: cells, Actions: []ui.Action{{Label: "Edit", Href: href}}})
	}
	return rows
}

// branchNewEntity is an entry that exists only on the branch, as a list row shows it.
type branchNewEntity struct {
	ID     uuid.UUID
	Name   string
	Status entity.EntityStatus
}

// branchNewEntities returns the branch's new entries of the type with slug schema. It reads the branch's items, so a
// caller asks only when the page's marks say there is a new entry.
func (a *Admin) branchNewEntities(ctx context.Context, schema string) []branchNewEntity {
	b := branchFrom(ctx)
	if b == nil || a.deps.Branches == nil {
		return nil
	}
	items, err := a.deps.Branches.Items(ctx, b.B.ID)
	if err != nil {
		a.logger().Warn("failed to list the branch's new entries", "err", err)
		return nil
	}
	var out []branchNewEntity
	for _, it := range items {
		if it.Kind != changeset.KindEntity || it.Op == changeset.OpDelete || !strings.HasPrefix(it.SourceKey, newKeyPrefix) {
			continue
		}
		var p changeset.EntityPayload
		if jsonx.Unmarshal(it.Payload, &p, jsonx.StoredLoose) != nil || p.Schema != schema {
			continue
		}
		id, err := uuid.Parse(strings.TrimPrefix(it.SourceKey, newKeyPrefix))
		if err != nil {
			continue
		}
		out = append(out, branchNewEntity{ID: id, Name: p.Name, Status: entity.EntityStatus(p.Status)})
	}
	return out
}
