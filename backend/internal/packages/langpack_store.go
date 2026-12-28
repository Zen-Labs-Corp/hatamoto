package packages

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// InstalledLanguagePack is an installed language pack this instance's trust
// policy still loads: its row and its parsed catalogs.
type InstalledLanguagePack struct {
	Row  Row
	Pack *LanguagePack
}

// LanguagePacks loads every installed language pack whose row is usable and
// whose signature still verifies (loadUsable), sorted by tag. A pack that does
// not load is logged and skipped: its locale falls back to English.
func (m *Manager) LanguagePacks(ctx context.Context) ([]InstalledLanguagePack, error) {
	rows, err := m.store.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []InstalledLanguagePack
	for _, r := range rows {
		if r.Kind != KindLanguagePack || r.State != StateInstalled {
			continue
		}
		p, row, err := m.loadUsable(ctx, KindLanguagePack, r.Name)
		if err == nil {
			var lp *LanguagePack
			if lp, err = p.LanguagePack(); err == nil {
				out = append(out, InstalledLanguagePack{Row: row, Pack: lp})
				continue
			}
		}
		m.Logger.Warn("packages: language pack not loaded", "name", r.Name, "error", err)
	}
	slices.SortFunc(out, func(a, b InstalledLanguagePack) int { return strings.Compare(a.Pack.Tag, b.Pack.Tag) })
	return out, nil
}

// reconcileLanguagePacks reports whether the language-pack rows changed since
// the last reconcile: name, archive, state, disabled and blocked reasons. Only
// rows are compared; parsing the packs stays with the consumer. It is called
// with m.mu held, after markBlocked.
func (m *Manager) reconcileLanguagePacks(rows []Row) bool {
	var b strings.Builder
	for _, r := range rows { // store.List orders by kind, name: deterministic
		if r.Kind != KindLanguagePack {
			continue
		}
		fmt.Fprintf(&b, "%s|%s|%s|%s|%s\n", r.Name, r.SHA256, r.State, r.DisabledReason, m.blocked[string(r.Kind)+"/"+r.Name])
	}
	fp := b.String()
	if fp == m.langPackPrint {
		return false
	}
	m.langPackPrint = fp
	return true
}
