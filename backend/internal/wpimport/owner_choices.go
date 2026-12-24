package wpimport

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/redirect"
)

// What an owner changes around an imported item without touching the item
// itself: the categories and tags of a post, and the target of an imported
// redirect. The id map keeps what the import wrote, so the next run can tell the
// owner's change from its own work. With KeepEdited the change stays; without it
// the run overwrites it and lists it. A row of an import before this existed
// holds nothing to compare with: that run writes as before and records it.

// KindEntityTerms maps a source item to its entity, with the terms the import
// gave it as the hash.
const KindEntityTerms = "entity_terms"

// shortTerm names a term in the hash of a KindEntityTerms row. A whole id is
// too long: an item can have 64 terms and the hash is indexed.
func shortTerm(id uuid.UUID) string { return id.String()[:8] }

// termsHash records a set of terms; "-" for none, as an empty hash means that
// nothing was recorded.
func termsHash(ids []uuid.UUID) string {
	if len(ids) == 0 {
		return "-"
	}
	short := make([]string, 0, len(ids))
	for _, id := range ids {
		short = append(short, shortTerm(id))
	}
	slices.Sort(short)
	return strings.Join(slices.Compact(short), ",")
}

// termsChosen reports whether now differs from the recorded set for another
// reason than a term that was deleted since.
func termsChosen(stored string, now []string, exists map[string]bool) bool {
	if stored == "" {
		return false
	}
	var was []string
	for _, t := range strings.Split(stored, ",") {
		if exists[t] {
			was = append(was, t)
		}
	}
	slices.Sort(now)
	return !slices.Equal(was, now)
}

// ChosenTerms returns the source ids of imported entities whose terms were
// changed in Hatamoto after the last import, with the terms they have now.
func (s *Store) ChosenTerms(ctx context.Context) (map[string][]uuid.UUID, error) {
	exists := map[string]bool{}
	rows, err := s.pool.Query(ctx, `SELECT id FROM hatamoto_terms`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		exists[shortTerm(id)] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = s.pool.Query(ctx, `
		SELECT m.source_id, m.hash, ARRAY(SELECT et.term_id FROM hatamoto_entity_terms et WHERE et.entity_id = m.target_id)
		FROM hatamoto_import_map m WHERE m.source = $1 AND m.kind = $2`, s.ref, KindEntityTerms)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]uuid.UUID{}
	for rows.Next() {
		var key, hash string
		var now []uuid.UUID
		if err := rows.Scan(&key, &hash, &now); err != nil {
			return nil, err
		}
		short := make([]string, 0, len(now))
		for _, id := range now {
			short = append(short, shortTerm(id))
		}
		if termsChosen(hash, short, exists) {
			out[key] = now
		}
	}
	return out, rows.Err()
}

// ChangedRedirects returns the old paths of imported redirects whose path,
// target, status code or switch was changed in Hatamoto after the last import.
func (s *Store) ChangedRedirects(ctx context.Context) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT m.source_id, m.hash, r.source_path, r.target_url, r.status_code, r.is_active
		FROM hatamoto_import_map m JOIN hatamoto_redirects r ON r.id = m.target_id
		WHERE m.source = $1 AND m.kind = $2 AND m.hash <> ''`, s.ref, KindRedirect)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var from, hash, source, target string
		var code int
		var active bool
		if err := rows.Scan(&from, &hash, &source, &target, &code, &active); err != nil {
			return nil, err
		}
		if source != from || ruleHash(target, code, active) != hash {
			out[from] = true
		}
	}
	return out, rows.Err()
}

// loadOwnerChoices reads the owner's changes before the content step: that step
// can move an item, and its redirects with it.
func (r *Runner) loadOwnerChoices(ctx context.Context) error {
	var err error
	if r.chosenTerms, err = r.st.ChosenTerms(ctx); err != nil {
		return err
	}
	r.changedRedirects, err = r.st.ChangedRedirects(ctx)
	return err
}

// keepTerms reports whether the terms the owner chose for an item stay, and
// lists them when they are kept or about to be replaced by ids.
func (r *Runner) keepTerms(it *Item, ids []uuid.UUID) bool {
	now, chosen := r.chosenTerms[it.ID]
	if !chosen || termsHash(now) == termsHash(ids) {
		return false
	}
	label := fmt.Sprintf("categories and tags of %s %q (%s)", it.Type, it.Title, it.ID)
	if r.opts.KeepEdited {
		r.res.KeptEdits = append(r.res.KeptEdits, label)
		return true
	}
	if !r.edited[it.ID] { // else the item itself is on the list
		r.res.OverwrittenEdits = append(r.res.OverwrittenEdits, label)
	}
	return false
}

// keepRedirect reports whether an imported redirect the owner changed stays as
// it is, and lists it when it is kept or its target is about to be replaced.
// One that was switched off stays off either way.
func (r *Runner) keepRedirect(ctx context.Context, id uuid.UUID, from, to string) (bool, error) {
	if !r.changedRedirects[from] {
		return false, nil
	}
	rd, err := r.d.Redirects.GetRedirect(ctx, id)
	if errors.Is(err, redirect.ErrRedirectNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if r.opts.KeepEdited {
		r.res.KeptEdits = append(r.res.KeptEdits, "redirect "+from)
		return true, nil
	}
	if rd.TargetURL != to || rd.StatusCode != 301 {
		r.res.OverwrittenEdits = append(r.res.OverwrittenEdits, fmt.Sprintf("redirect %s, which went to %s", from, rd.TargetURL))
	}
	return false, nil
}

// wantChangedRedirects marks the redirects the owner changed as wanted when
// they are to be kept, so that they are not removed as stale. One in front of a
// published page or of a redirect rule is removed like any other.
func (r *Runner) wantChangedRedirects(want map[string]bool, live map[string]uuid.UUID) {
	if !r.opts.KeepEdited {
		return
	}
	for from := range r.changedRedirects {
		if _, taken := live[from]; !taken && r.heldPaths[from] == "" {
			want[from] = true
		}
	}
}

// listReplacedRedirects lists the redirects the owner changed that this run
// removed, and sums up the replaced ones for the warnings.
func (r *Runner) listReplacedRedirects(ctx context.Context) error {
	n := 0
	for _, l := range r.res.OverwrittenEdits {
		if strings.HasPrefix(l, "redirect ") {
			n++
		}
	}
	for _, from := range slices.Sorted(maps.Keys(r.changedRedirects)) {
		_, ok, err := r.st.Lookup(ctx, KindRedirect, from)
		if err != nil {
			return err
		}
		if !ok {
			r.res.OverwrittenEdits = append(r.res.OverwrittenEdits, "redirect "+from+", which was removed")
			n++
		}
	}
	if n > 0 {
		was := "were"
		if n == 1 {
			was = "was"
		}
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%s changed in Hatamoto since the last import %s replaced or removed: see the edits this report lists", plural(n, "redirect", "redirects"), was))
	}
	return nil
}
