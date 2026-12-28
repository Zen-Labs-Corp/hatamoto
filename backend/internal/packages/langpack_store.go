package packages

import (
	"context"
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
