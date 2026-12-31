package historyrestore

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
)

// menuPlanner restores a menu with its items as one changeset item (N4).
type menuPlanner struct{}

const menuKey = "menu"

type menuSnap struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type menuItemSnap struct {
	ID           uuid.UUID          `json:"id"`
	ParentID     *uuid.UUID         `json:"parent_id"`
	Label        string             `json:"label"`
	LinkType     string             `json:"link_type"`
	EntityID     *uuid.UUID         `json:"entity_id"`
	URL          *string            `json:"url"`
	SchemaSlug   *string            `json:"schema_slug"`
	Position     int                `json:"position"`
	OpenInNewTab bool               `json:"open_in_new_tab"`
	CSSClasses   *string            `json:"css_classes"`
	Attrs        menu.MenuItemAttrs `json:"attrs"`
}

func (menuPlanner) plan(ctx context.Context, s *Service, t Target) (*Preview, error) {
	target, live, blocked, err := s.states(ctx, t)
	if err != nil {
		return nil, err
	}
	if blocked != "" {
		return &Preview{Blocked: blocked}, nil
	}
	restored, leftOut, err := s.menuPayload(ctx, t.Object, target.Snapshot, t.At, true)
	if err != nil {
		return nil, err
	}
	now, _, err := s.menuPayload(ctx, t.Object, live.Snapshot, liveInstant(), false)
	if err != nil {
		return nil, err
	}
	p := &Preview{LeftOut: leftOut, scope: conflictScope{kind: history.KindMenu, object: t.Object, withChildren: true, base: target.Snapshot}}
	if bytes.Equal(restored, now) {
		return p, nil
	}
	token, err := s.Engine.LiveToken(ctx, changeset.KindMenu, t.Object)
	if err != nil {
		return nil, fmt.Errorf("failed to read the live menu: %w", err)
	}
	p.Items = []Item{{Key: menuKey, Label: menuKey, Live: now, Restored: restored, Token: token,
		CS: &changeset.BranchItem{Kind: changeset.KindMenu, Op: changeset.OpUpsert, TargetID: t.Object, Payload: restored}}}
	return p, nil
}

func (menuPlanner) apply(ctx context.Context, s *Service, p *Preview, req Request) (Result, error) {
	return s.applyChangeset(ctx, p, req)
}

// menuPayload builds the menu payload from the menu snapshot and its items as of at. With
// filterGone, items whose entry no longer exists are left out (with their sub-items) and listed.
func (s *Service) menuPayload(ctx context.Context, menuID string, snapshot jsontext.Value, at time.Time, filterGone bool) (jsontext.Value, []string, error) {
	var m menuSnap
	if err := unmarshal(snapshot, &m); err != nil {
		return nil, nil, fmt.Errorf("failed to decode the menu: %w", err)
	}
	versions, err := s.History.ChildrenAsOf(ctx, menuID, at)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read the menu items: %w", err)
	}
	snaps := make([]menuItemSnap, 0, len(versions))
	for _, v := range versions {
		var it menuItemSnap
		if err := unmarshal(v.Snapshot, &it); err != nil {
			return nil, nil, fmt.Errorf("failed to decode a menu item: %w", err)
		}
		snaps = append(snaps, it)
	}
	var skip func(menuItemSnap) (bool, error)
	if filterGone {
		skip = func(it menuItemSnap) (bool, error) {
			if it.LinkType != menu.LinkTypeEntity || it.EntityID == nil {
				return false, nil
			}
			ok, err := s.Entities.Exists(ctx, *it.EntityID)
			return !ok, err
		}
	}
	items, leftOut, err := orderMenuItems(snaps, skip)
	if err != nil {
		return nil, nil, err
	}
	raw, err := jsonx.Marshal(changeset.MenuPayload{Slug: m.Slug, Name: m.Name, Items: items})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to encode the menu: %w", err)
	}
	return raw, leftOut, nil
}

// orderMenuItems lists the items parents first, siblings by position (then id), with Parent as the
// index of the parent in the result. An item skip refuses is left out with everything below it; an
// item whose parent is not in the set is a top-level item.
func orderMenuItems(snaps []menuItemSnap, skip func(menuItemSnap) (bool, error)) (items []menu.ReplaceItem, leftOut []string, err error) {
	known := map[uuid.UUID]bool{}
	for _, it := range snaps {
		known[it.ID] = true
	}
	children := map[uuid.UUID][]menuItemSnap{}
	var roots []menuItemSnap
	for _, it := range snaps {
		if it.ParentID != nil && known[*it.ParentID] {
			children[*it.ParentID] = append(children[*it.ParentID], it)
		} else {
			roots = append(roots, it)
		}
	}
	byPosition := func(a, b menuItemSnap) int {
		if a.Position != b.Position {
			return a.Position - b.Position
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	}
	var walk func(level []menuItemSnap, parent int, dropped bool) error
	walk = func(level []menuItemSnap, parent int, dropped bool) error {
		slices.SortFunc(level, byPosition)
		for _, it := range level {
			drop := dropped
			if !drop && skip != nil {
				if drop, err = skip(it); err != nil {
					return fmt.Errorf("failed to check a menu link: %w", err)
				}
				if drop {
					leftOut = append(leftOut, it.Label)
				}
			}
			idx := -1
			if !drop {
				items = append(items, menu.ReplaceItem{Label: it.Label, LinkType: it.LinkType, EntityID: it.EntityID, URL: it.URL,
					SchemaSlug: it.SchemaSlug, OpenInNewTab: it.OpenInNewTab, CSSClasses: it.CSSClasses, Attrs: it.Attrs, Parent: parent})
				idx = len(items) - 1
			}
			if err := walk(children[it.ID], idx, drop); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(roots, -1, false); err != nil {
		return nil, nil, err
	}
	return items, leftOut, nil
}
