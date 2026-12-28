package packages

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrLanguagePackRead is wrapped by the error of LanguagePacks when an installed
// pack could not be read and may load on a retry.
var ErrLanguagePackRead = errors.New("language pack not read")

// InstalledLanguagePack is an installed language pack this instance's trust
// policy still loads: its row and its parsed catalogs.
type InstalledLanguagePack struct {
	Row  Row
	Pack *LanguagePack
}

// LanguagePacks loads every installed language pack whose row is usable and
// whose signature still verifies (loadUsable), sorted by tag. A pack that is
// refused for good (trust, signature, format) is logged and skipped: its locale
// falls back to English. A pack that could not be read (database error, context
// ended) may load on a retry, so the packs found so far come back with an error
// wrapping ErrLanguagePackRead and the caller must not treat the list as final.
func (m *Manager) LanguagePacks(ctx context.Context) ([]InstalledLanguagePack, error) {
	rows, err := m.store.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []InstalledLanguagePack
	var unread []error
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
		var re *readError
		if errors.As(err, &re) || ctx.Err() != nil {
			unread = append(unread, fmt.Errorf("%s: %w", r.Name, err))
			continue
		}
		m.Logger.Warn("packages: language pack not loaded", "name", r.Name, "error", err)
	}
	slices.SortFunc(out, func(a, b InstalledLanguagePack) int { return strings.Compare(a.Pack.Tag, b.Pack.Tag) })
	if len(unread) > 0 {
		return out, fmt.Errorf("%w: %w", ErrLanguagePackRead, errors.Join(unread...))
	}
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
