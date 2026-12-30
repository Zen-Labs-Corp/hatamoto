package admin

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/taxonomy"
)

// liveCtx is ctx without the request's branch, so the branch stores read live.
func liveCtx(ctx context.Context) context.Context { return contextWithBranch(ctx, nil) }

// branchDiff is the Live and Branch sides of one branch item.
type branchDiff struct {
	// Rows are the changed fields; Left is live and Right is the branch.
	Rows []diffRow
	// Same counts the fields that are equal on both sides.
	Same int
	// LiveTree and BranchTree are a menu as one indented line per item, both whole.
	LiveTree, BranchTree []string
	// LiveMissing marks an object new on the branch; BranchMissing one the branch deletes.
	LiveMissing, BranchMissing bool
}

// branchDiff compares a branch item with the live object it changes: entities field by field (name, slug,
// status, locale, parent and each attributes leaf), terms, redirects and media alt text likewise, menus as
// the whole tree, settings as one key.
func (a *Admin) branchDiff(ctx context.Context, it changeset.BranchItem) (*branchDiff, error) {
	d := &branchDiff{BranchMissing: it.Op == changeset.OpDelete}
	lc := liveCtx(ctx)
	var live, br any
	var err error
	switch it.Kind {
	case changeset.KindEntity:
		live, br, err = a.entitySides(lc, it, d)
	case changeset.KindTerm:
		live, br, err = a.termSides(lc, it, d)
	case changeset.KindRedirect:
		live, br, err = a.redirectSides(lc, it, d)
	case changeset.KindMedia:
		live, br, err = a.mediaSides(lc, it, d)
	case changeset.KindMenu:
		return d, a.menuSides(lc, it, d)
	case changeset.KindSiteSettings, changeset.KindThemeSettings:
		return d, a.settingSides(ctx, it, d)
	default:
		return nil, fmt.Errorf("%w: cannot compare a %q item", changeset.ErrUnknownKind, it.Kind)
	}
	if err != nil {
		return nil, err
	}
	if d.BranchMissing {
		br = nil
	}
	l, err := sideJSON(live)
	if err != nil {
		return nil, err
	}
	r, err := sideJSON(br)
	if err != nil {
		return nil, err
	}
	rows, same := diffAttributes(l, r)
	for _, row := range rows {
		if row.Left != "" || row.Right != "" {
			d.Rows = append(d.Rows, row)
		}
	}
	d.Same = same
	return d, nil
}

// sideJSON is v as the JSON document diffAttributes compares; a missing side (nil) is an empty object.
func sideJSON(v any) (jsontext.Value, error) {
	if v == nil {
		return jsontext.Value("{}"), nil
	}
	raw, err := jsonx.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("failed to build the comparison: %w", err)
	}
	return raw, nil
}

// entityFields is the entity fields a branch comparison shows.
type entityFields struct {
	Name       string         `json:"name"`
	Slug       string         `json:"slug"`
	Status     string         `json:"status"`
	Locale     string         `json:"locale"`
	ParentID   string         `json:"parent_id"`
	Attributes jsontext.Value `json:"attributes"`
}

// entitySides returns the live entry and the item's entry as comparable fields; a nil side is missing.
func (a *Admin) entitySides(lc context.Context, it changeset.BranchItem, d *branchDiff) (live, br any, err error) {
	if id, perr := uuid.Parse(it.TargetID); perr == nil && a.deps.Content.Entities != nil {
		e, gerr := a.deps.Content.Entities.GetEntity(lc, id)
		switch {
		case gerr == nil:
			f := entityFields{Name: e.Name, Slug: e.Slug, Status: string(e.Status), Locale: e.Locale, Attributes: e.Attributes}
			if e.ParentID != nil {
				f.ParentID = e.ParentID.String()
			}
			live = f
		case !errors.Is(gerr, entity.ErrEntityNotFound):
			return nil, nil, fmt.Errorf("failed to read the live entry: %w", gerr)
		}
	}
	d.LiveMissing = live == nil
	if d.BranchMissing {
		return live, nil, nil
	}
	var p changeset.EntityPayload
	if err := payloadOf(&it, &p); err != nil {
		return nil, nil, err
	}
	f := entityFields{Name: p.Name, Slug: p.Slug, Status: p.Status, Locale: p.Locale, Attributes: p.Attributes}
	switch {
	case p.ParentID != nil:
		f.ParentID = p.ParentID.String()
	case p.ParentKey != "":
		f.ParentID = strings.TrimPrefix(p.ParentKey, newKeyPrefix)
	}
	if f.Status == "" {
		f.Status = string(entity.StatusDraft)
	}
	return live, f, nil
}

// termSides returns the live term and the item's term as payloads; a nil side is missing.
func (a *Admin) termSides(lc context.Context, it changeset.BranchItem, d *branchDiff) (live, br any, err error) {
	if id, perr := uuid.Parse(it.TargetID); perr == nil && a.deps.Content.Terms != nil {
		t, gerr := a.deps.Content.Terms.GetTerm(lc, id)
		switch {
		case gerr == nil:
			p, perr := termPayload(t)
			if perr != nil {
				return nil, nil, perr
			}
			live = p
		case !errors.Is(gerr, taxonomy.ErrTermNotFound):
			return nil, nil, fmt.Errorf("failed to read the live term: %w", gerr)
		}
	}
	d.LiveMissing = live == nil
	if d.BranchMissing {
		return live, nil, nil
	}
	var p changeset.TermPayload
	if err := payloadOf(&it, &p); err != nil {
		return nil, nil, err
	}
	p.Locale = ""
	return live, p, nil
}

// redirectSides returns the live redirect and the item's redirect as payloads; a nil side is missing.
func (a *Admin) redirectSides(lc context.Context, it changeset.BranchItem, d *branchDiff) (live, br any, err error) {
	if id, perr := uuid.Parse(it.TargetID); perr == nil && a.deps.Growth.Redirects != nil {
		rd, gerr := a.deps.Growth.Redirects.GetRedirect(lc, id)
		switch {
		case gerr == nil:
			live = changeset.RedirectPayload{SourcePath: rd.SourcePath, Target: rd.TargetURL, Status: rd.StatusCode}
		case !errors.Is(gerr, redirect.ErrRedirectNotFound):
			return nil, nil, fmt.Errorf("failed to read the live redirect: %w", gerr)
		}
	}
	d.LiveMissing = live == nil
	if d.BranchMissing {
		return live, nil, nil
	}
	var p changeset.RedirectPayload
	if err := payloadOf(&it, &p); err != nil {
		return nil, nil, err
	}
	return live, p, nil
}

// altFields is the one media field a branch can change.
type altFields struct {
	AltText string `json:"alt_text"`
}

// mediaSides returns the live file's alt text and the item's; a nil side is missing.
func (a *Admin) mediaSides(lc context.Context, it changeset.BranchItem, d *branchDiff) (live, br any, err error) {
	if id, perr := uuid.Parse(it.TargetID); perr == nil && a.deps.Content.Media != nil {
		m, gerr := a.deps.Content.Media.Get(lc, id)
		switch {
		case gerr == nil:
			live = altFields{AltText: textOrEmpty(m.AltText)}
		case !errors.Is(gerr, media.ErrMediaNotFound):
			return nil, nil, fmt.Errorf("failed to read the live file: %w", gerr)
		}
	}
	d.LiveMissing = live == nil
	if d.BranchMissing {
		return live, nil, nil
	}
	var p changeset.MediaPayload
	if err := payloadOf(&it, &p); err != nil {
		return nil, nil, err
	}
	return live, altFields{AltText: textOrEmpty(p.AltText)}, nil
}

// textOrEmpty is *s, or "" for nil.
func textOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// menuSides fills the live and branch trees of a menu item.
func (a *Admin) menuSides(lc context.Context, it changeset.BranchItem, d *branchDiff) error {
	if id, perr := uuid.Parse(it.TargetID); perr == nil && a.deps.Growth.Menus != nil {
		m, err := a.deps.Growth.Menus.GetMenuWithItems(lc, id)
		switch {
		case err == nil:
			var flat []menu.ReplaceItem
			replaceItemsOf(m.Items, -1, &flat)
			d.LiveTree = menuLines(flat)
		case !errors.Is(err, menu.ErrMenuNotFound):
			return fmt.Errorf("failed to read the live menu: %w", err)
		}
	}
	d.LiveMissing = d.LiveTree == nil
	if d.BranchMissing {
		return nil
	}
	var p changeset.MenuPayload
	if err := payloadOf(&it, &p); err != nil {
		return err
	}
	d.BranchTree = menuLines(p.Items)
	return nil
}

// menuLines is a flat menu as one line per item, indented two spaces per level.
func menuLines(items []menu.ReplaceItem) []string {
	depth := make([]int, len(items))
	out := make([]string, len(items))
	for i, ri := range items {
		if ri.Parent >= 0 && ri.Parent < i {
			depth[i] = depth[ri.Parent] + 1
		}
		to := ri.LinkType
		if ri.URL != nil && *ri.URL != "" {
			to = *ri.URL
		}
		out[i] = strings.Repeat("  ", depth[i]) + ri.Label + " (" + to + ")"
	}
	return out
}

// settingSides fills the one row of a settings item: the key, its live value and the branch value.
func (a *Admin) settingSides(ctx context.Context, it changeset.BranchItem, d *branchDiff) error {
	_, path, err := changeset.ParseSettingTarget(it.TargetID)
	if err != nil {
		return fmt.Errorf("failed to read the branch item: %w", err)
	}
	if a.deps.Branches == nil {
		return fmt.Errorf("failed to read the live setting: %w", ErrBranchUnsupported)
	}
	liveVal, err := a.deps.Branches.LiveSetting(ctx, it.Kind, it.TargetID)
	if err != nil {
		return fmt.Errorf("failed to read the live setting: %w", err)
	}
	row := diffRow{Path: path, Kind: "changed", Left: clipValue(settingText(liveVal))}
	if !d.BranchMissing {
		var p changeset.SettingPayload
		if err := payloadOf(&it, &p); err != nil {
			return err
		}
		row.Right = clipValue(settingText(p.Value))
	}
	if row.Left == row.Right {
		d.Same = 1
		return nil
	}
	d.Rows = []diffRow{row}
	return nil
}
