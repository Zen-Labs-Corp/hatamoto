package server

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/render"
)

var _ render.FactResolver = (*renderData)(nil)

// maxFactTargets caps how many entries one FactEntries call resolves.
const maxFactTargets = 50

// factTargets resolves entry ids to the published entities to read facts from:
// the target's translation in locale, else in the default locale, else the
// target itself when it is visible. It reads through the content source on ctx.
// A target that is missing or unpublished is absent from the result, not an
// error. A one-locale site (or an empty locale) reads the ids as they are.
func (s *Server) factTargets(ctx context.Context, ids []uuid.UUID, locale string) (map[uuid.UUID]*entity.Entity, error) {
	read := make(map[uuid.UUID]uuid.UUID, len(ids)) // asked id -> id to read
	for _, id := range ids {
		read[id] = id
	}
	if set := s.urlSnapshot(ctx).Locales(); set.Multi() {
		def := set.Default()
		if locale == "" {
			locale = def
		}
		tr, err := entity.NewGroupStore(s.db.Pool()).LiveTranslations(ctx, ids, []string{locale, def})
		if err != nil {
			return nil, err
		}
		for id, sibs := range tr {
			for _, tag := range []string{locale, def} {
				found := false
				for _, sb := range sibs {
					if sb.Locale == tag {
						read[id], found = sb.ID, true
						break
					}
				}
				if found {
					break
				}
			}
		}
		ctx = entity.WithVisibleLocaleSet(ctx, locale, def)
	}
	readIDs := make([]uuid.UUID, 0, len(read))
	seen := make(map[uuid.UUID]bool, len(read))
	for _, rid := range read {
		if !seen[rid] {
			seen[rid] = true
			readIDs = append(readIDs, rid)
		}
	}
	got, err := entity.NewPostgresPublicRepository(s.db).GetPublishedByIDs(ctx, readIDs)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]*entity.Entity, len(got))
	for _, e := range got {
		byID[e.ID] = e
	}
	out := make(map[uuid.UUID]*entity.Entity, len(ids))
	for id, rid := range read {
		if e, ok := byID[rid]; ok {
			out[id] = e
		}
	}
	return out, nil
}

// FactEntries implements render.FactResolver: the attributes of the published
// entries the ids name, each in the page locale, else the default locale. It
// reads through the render's content source (as-of dates) and, unlike the other
// data funcs, is not limited to the default locale. Invalid ids are skipped and
// at most maxFactTargets are read. A missing target is not an error; a failed
// lookup keeps the page out of the cache.
func (d *renderData) FactEntries(ids []string, locale string) (map[string]map[string]any, bool) {
	if len(ids) > maxFactTargets {
		d.s.logger.Warn("render: too many fact targets, extra ones ignored", "count", len(ids))
		ids = ids[:maxFactTargets]
	}
	asked := make(map[uuid.UUID]string, len(ids))
	uids := make([]uuid.UUID, 0, len(ids))
	for _, s := range ids {
		if u, err := uuid.Parse(s); err == nil {
			if _, dup := asked[u]; !dup {
				asked[u] = s
				uids = append(uids, u)
			}
		}
	}
	out := map[string]map[string]any{}
	if len(uids) == 0 {
		return out, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), dataFuncTimeout)
	defer cancel()
	if d.src != nil {
		ctx = contentsource.With(ctx, d.src)
	}
	targets, err := d.s.factTargets(ctx, uids, locale)
	if err != nil {
		d.fail()
		d.s.logger.Warn("render: facts", "error", err)
		return nil, false
	}
	for u, e := range targets {
		if attrs, ok := factAttrs(e); ok {
			out[asked[u]] = attrs
		}
	}
	return out, true
}

// factAttrs is the part of e's attributes a fact may show: only the scalar
// leaves the picker offers (schemaform.ScalarLeaves), so a rich-text body or
// any other path a hand-written span names reads as missing. ok is false for
// an access-gated (members or paid) entry, which a public page must not quote.
func factAttrs(e *entity.Entity) (map[string]any, bool) {
	if entity.AccessOf(e.Attributes).Gated() || e.Schema == nil {
		return nil, false
	}
	var attrs map[string]any
	if err := jsonx.Unmarshal(e.Attributes, &attrs, jsonx.StoredLoose); err != nil {
		return nil, false
	}
	out := map[string]any{}
	for _, l := range schemaform.ScalarLeaves(e.Schema.Schema) {
		segs := strings.Split(l.Path, ".")
		var src any = attrs
		for _, seg := range segs {
			m, isMap := src.(map[string]any)
			if !isMap {
				src = nil
				break
			}
			src = m[seg]
		}
		if src == nil {
			continue
		}
		dst := out
		for _, seg := range segs[:len(segs)-1] {
			next, isMap := dst[seg].(map[string]any)
			if !isMap {
				next = map[string]any{}
				dst[seg] = next
			}
			dst = next
		}
		dst[segs[len(segs)-1]] = src
	}
	return out, true
}
