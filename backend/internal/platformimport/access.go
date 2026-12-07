package platformimport

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/taxonomy"
)

// maxTierSlug is the longest tier slug the access contract allows.
const maxTierSlug = 40

// AccessAttr is the one place the entry attribute "access" is built (shape:
// the publisher contract, checked by entity.ValidateAccess). set is false for
// a public post (no attribute). warn is "" unless a tier had to be dropped or
// the value fell back to paid. An invalid value never becomes public.
func AccessAttr(a Access) (value map[string]any, set bool, warn string) {
	var v map[string]any
	switch a.Level {
	case "members":
		v = map[string]any{"level": string(entity.LevelMembers)}
	case "paid":
		v = map[string]any{"level": string(entity.LevelPaid)}
	case "tiers":
		slugs, dropped, capped := tierSlugs(a.Tiers)
		var notes []string
		if len(dropped) > 0 {
			notes = append(notes, fmt.Sprintf("tier(s) %s have no usable slug", quoteList(dropped)))
		}
		if capped {
			notes = append(notes, fmt.Sprintf("more than %d tiers: the first %d were kept", entity.MaxAccessTiers, entity.MaxAccessTiers))
		}
		if len(slugs) == 0 {
			v = map[string]any{"level": string(entity.LevelPaid)}
			notes = append(notes, "imported as paid")
		} else {
			v = map[string]any{"level": string(entity.LevelTiers), "tiers": slugs}
		}
		warn = strings.Join(notes, ": ")
		if len(slugs) == 0 && len(notes) == 1 {
			warn = "no tier named: imported as paid"
		}
	default:
		return nil, false, ""
	}
	raw, err := jsonx.Marshal(v)
	if err == nil {
		err = entity.ValidateAccess(raw)
	}
	if err != nil {
		return map[string]any{"level": string(entity.LevelPaid)}, true, "access could not be built: imported as paid"
	}
	return v, true, warn
}

// tierSlugs maps tier names to valid, unique, sorted slugs (at most
// entity.MaxAccessTiers). dropped lists the names without a usable slug.
func tierSlugs(names []string) (slugs, dropped []string, capped bool) {
	seen := map[string]bool{}
	for _, name := range names {
		s := taxonomy.Slugify(name)
		if len(s) > maxTierSlug {
			s = strings.TrimRight(s[:maxTierSlug], "-")
		}
		raw, _ := jsonx.Marshal(map[string]any{"level": string(entity.LevelTiers), "tiers": []string{s}})
		if s == "" || entity.ValidateAccess(raw) != nil {
			dropped = append(dropped, name)
			continue
		}
		if !seen[s] {
			seen[s] = true
			slugs = append(slugs, s)
		}
	}
	sort.Strings(slugs)
	if len(slugs) > entity.MaxAccessTiers {
		slugs, capped = slices.Clone(slugs[:entity.MaxAccessTiers]), true
	}
	return slugs, dropped, capped
}

func quoteList(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = fmt.Sprintf("%q", n)
	}
	return strings.Join(q, ", ")
}

// zipAudience maps the audience column of an export zip. ok is false for an
// unknown value (the post is then paid and the reader warns: a body made
// public by mistake cannot be taken back).
func zipAudience(v string) (a Access, ok bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "everyone":
		return Access{Level: "public"}, true
	case "only_free":
		return Access{Level: "members"}, true
	case "only_paid", "founding":
		return Access{Level: "paid"}, true
	}
	return Access{Level: "paid"}, false
}
