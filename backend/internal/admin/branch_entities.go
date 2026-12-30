package admin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"encoding/json/jsontext"
	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// newKeyPrefix is the source key of an object that is new on a branch; the rest is its admin id.
const newKeyPrefix = "branch:"

// branchEntities is an EntityStore that, on a branch, stages writes in the branch changeset and shows the item on reads
// with the branch's item. Off a branch every method delegates.
type branchEntities struct {
	EntityStore
	br BranchService
	// can asks whether the signed-in user may perform act on obj.
	can func(ctx context.Context, act authz.Action, obj authz.Object) bool
}

// attributeValidator is the optional check of an entity document against its type.
type attributeValidator interface {
	ValidateEntityAttributes(ctx context.Context, schemaID uuid.UUID, attributes jsontext.Value) *entity.ValidationResult
}

// entityState is what a branch save needs to know about one entry: what the editor sees, what is live, and the
// branch's item.
type entityState struct {
	cur  *entity.Entity
	live *entity.Entity
	item *changeset.BranchItem
}

// baseVersion is the version the item's revision is counted from: the live version, or 1 for an entry new on the branch.
func (st entityState) baseVersion() int {
	if st.live != nil {
		return st.live.Version
	}
	return 1
}

// load reads the entry as the branch sees it. It returns entity.ErrEntityNotFound for an unknown entry and for one the
// branch deletes.
func (s branchEntities) load(ctx context.Context, b *branchReq, id uuid.UUID) (entityState, error) {
	var st entityState
	live, err := s.EntityStore.GetEntity(ctx, id)
	switch {
	case err == nil:
		st.live = live
	case !errors.Is(err, entity.ErrEntityNotFound):
		return st, err
	}
	key := id.String()
	if st.live == nil {
		key = newKeyPrefix + key
	}
	if st.item, err = s.br.Item(ctx, b.B.ID, changeset.KindEntity, key); err != nil {
		return st, fmt.Errorf("failed to read the branch item: %w", err)
	}
	switch {
	case st.item == nil && st.live == nil:
		return st, entity.ErrEntityNotFound
	case st.item == nil:
		st.cur = live
	case st.item.Op == changeset.OpDelete:
		b.noteToken(changeset.KindEntity, id.String(), st.item.Token())
		return st, entity.ErrEntityNotFound
	default:
		if st.cur, err = s.withItem(ctx, id, st.live, *st.item); err != nil {
			return st, err
		}
	}
	b.noteToken(changeset.KindEntity, id.String(), itemToken(st.item))
	return st, nil
}

// isBranchNew reports whether the entry id exists only on the branch of the request: it has a branch item under a
// new-entry key. It is false off a branch and when the lookup fails.
func (a *Admin) isBranchNew(ctx context.Context, id uuid.UUID) bool {
	b := branchFrom(ctx)
	if b == nil || a.deps.Branches == nil {
		return false
	}
	it, err := a.deps.Branches.Item(ctx, b.B.ID, changeset.KindEntity, newKeyPrefix+id.String())
	return err == nil && it != nil
}

// itemToken is the item token of it, "" when there is no item.
func itemToken(it *changeset.BranchItem) string {
	if it == nil {
		return ""
	}
	return it.Token()
}

// GetEntity returns the entry with the branch's changes applied.
func (s branchEntities) GetEntity(ctx context.Context, id uuid.UUID) (*entity.Entity, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.EntityStore.GetEntity(ctx, id)
	}
	st, err := s.load(ctx, b, id)
	if err != nil {
		return nil, err
	}
	return st.cur, nil
}

// schemaSlug is the slug of the entry type id.
func (s branchEntities) schemaSlug(ctx context.Context, id uuid.UUID) (string, error) {
	sc, err := s.EntityStore.GetSchema(ctx, id)
	if err != nil {
		return "", err
	}
	return sc.Slug, nil
}

// schemaID is the id of the entry type with slug.
func (s branchEntities) schemaID(ctx context.Context, slug string) (uuid.UUID, error) {
	all, err := s.EntityStore.ListSchemas(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	for _, sc := range all {
		if sc.Slug == slug {
			return sc.ID, nil
		}
	}
	return uuid.Nil, fmt.Errorf("%w: unknown type %q", entity.ErrValidationFailed, slug)
}

// withItem builds the entry the editor sees from the live entry (nil for an entry new on the branch) and the item.
func (s branchEntities) withItem(ctx context.Context, id uuid.UUID, live *entity.Entity, it changeset.BranchItem) (*entity.Entity, error) {
	var p changeset.EntityPayload
	if err := jsonx.Unmarshal(it.Payload, &p, jsonx.StoredLoose); err != nil {
		return nil, fmt.Errorf("failed to read the branch item: %w", err)
	}
	var e entity.Entity
	if live != nil {
		e = *live
	} else {
		sid, err := s.schemaID(ctx, p.Schema)
		if err != nil {
			return nil, err
		}
		e = entity.Entity{ID: id, SchemaID: sid, Locale: p.Locale, CreatedAt: it.SavedAt, CreatedBy: it.SavedBy}
		if sc, err := s.EntityStore.GetSchema(ctx, sid); err == nil {
			e.Schema = sc
		}
	}
	e.Name, e.Slug = p.Name, p.Slug
	if p.Locale != "" {
		e.Locale = p.Locale
	}
	e.Attributes = p.Attributes
	e.Status = entity.StatusDraft
	if p.Status != "" {
		e.Status = entity.EntityStatus(p.Status)
	}
	e.ParentID = p.ParentID
	if p.ParentKey != "" {
		if pid, err := uuid.Parse(strings.TrimPrefix(p.ParentKey, newKeyPrefix)); err == nil {
			e.ParentID = &pid
		}
	}
	e.Version = baseVersionOf(live) + it.Rev
	e.UpdatedAt = it.SavedAt
	e.UpdatedBy = it.SavedBy
	return &e, nil
}

// baseVersionOf is the live version, or 1 for an entry new on the branch.
func baseVersionOf(live *entity.Entity) int {
	if live != nil {
		return live.Version
	}
	return 1
}

// payloadOf is the item payload that holds e as a whole.
func (s branchEntities) payloadOf(ctx context.Context, b *branchReq, e *entity.Entity) (changeset.EntityPayload, error) {
	slug, err := s.schemaSlug(ctx, e.SchemaID)
	if err != nil {
		return changeset.EntityPayload{}, err
	}
	p := changeset.EntityPayload{Schema: slug, Name: e.Name, Slug: e.Slug, Locale: e.Locale, Attributes: e.Attributes, Status: string(e.Status), ParentID: e.ParentID}
	if e.ParentID != nil {
		// A parent that is new on the branch is named by its source key, resolved at merge.
		if it, err := s.br.Item(ctx, b.B.ID, changeset.KindEntity, newKeyPrefix+e.ParentID.String()); err == nil && it != nil {
			p.ParentID, p.ParentKey = nil, newKeyPrefix+e.ParentID.String()
		}
	}
	return p, nil
}

// check refuses a save the user may not make or whose document is invalid.
func (s branchEntities) check(ctx context.Context, e *entity.Entity, slug string, del bool) error {
	obj := authz.Object{Kind: "entity", ID: e.ID.String(), Schema: slug, Locale: e.Locale, Status: string(e.Status)}
	if !s.can(ctx, authz.ActionEntityPublish, obj) {
		return &entity.NotAllowedError{Action: authz.ActionEntityPublish}
	}
	if del {
		if !s.can(ctx, authz.ActionEntityDelete, obj) {
			return &entity.NotAllowedError{Action: authz.ActionEntityDelete}
		}
		return nil
	}
	if v, ok := s.EntityStore.(attributeValidator); ok {
		if res := v.ValidateEntityAttributes(ctx, e.SchemaID, e.Attributes); res != nil && !res.Valid {
			var msgs []string
			for _, ve := range res.Errors {
				msgs = append(msgs, strings.TrimSpace(ve.Path+" "+ve.Message))
			}
			return fmt.Errorf("%w: %s", entity.ErrValidationFailed, strings.Join(msgs, "; "))
		}
	}
	return nil
}

// save stages e as the branch item of the entry id, with the item token tok.
func (s branchEntities) save(ctx context.Context, b *branchReq, st entityState, e *entity.Entity, op, tok string, userID *uuid.UUID) (*entity.Entity, error) {
	p, err := s.payloadOf(ctx, b, e)
	if err != nil {
		return nil, err
	}
	if err := s.check(ctx, e, p.Schema, op == changeset.OpDelete); err != nil {
		return nil, err
	}
	payload, err := jsonx.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("failed to build the branch item: %w", err)
	}
	it := changeset.Item{Kind: changeset.KindEntity, Op: op, Payload: payload}
	if st.live != nil {
		it.TargetID = e.ID.String()
	} else {
		it.SourceKey = newKeyPrefix + e.ID.String()
	}
	var by uuid.UUID
	if userID != nil {
		by = *userID
	}
	saved, err := s.br.Save(ctx, b.B.ID, changeset.BranchSave{Item: it, Token: tok, By: by})
	if err != nil {
		return nil, err
	}
	out := *e
	out.Version = st.baseVersion() + saved.Rev
	return &out, nil
}

// CreateEntity stages a new entry on the branch. Its admin id is the uuid of its source key.
func (s branchEntities) CreateEntity(ctx context.Context, userID *uuid.UUID, in *entity.CreateEntityInput) (*entity.Entity, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.EntityStore.CreateEntity(ctx, userID, in)
	}
	if len(in.Metadata) > 0 && !metadataEmpty(in.Metadata) || in.AuthorID != nil || in.BylinePersonID != nil || in.BylineOrg {
		return nil, ErrBranchUnsupported
	}
	e := &entity.Entity{ID: uuid.New(), SchemaID: in.SchemaID, Name: in.Name, Slug: in.Slug, Locale: in.Locale,
		Attributes: in.Attributes, Status: entity.StatusDraft, ParentID: in.ParentID, CreatedBy: userID, UpdatedBy: userID,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if in.Status != nil {
		e.Status = *in.Status
	}
	if sc, err := s.EntityStore.GetSchema(ctx, in.SchemaID); err == nil {
		e.Schema = sc
	}
	return s.save(ctx, b, entityState{}, e, changeset.OpUpsert, "", userID)
}

// metadataEmpty reports whether m is no metadata: empty, null or an empty object.
func metadataEmpty(m jsontext.Value) bool {
	t := bytes.TrimSpace(m)
	return len(t) == 0 || string(t) == "null" || string(t) == "{}"
}

// sameMetadata reports whether a and b are the same metadata.
func sameMetadata(a, b jsontext.Value) bool {
	if metadataEmpty(a) && metadataEmpty(b) {
		return true
	}
	return bytes.Equal(bytes.TrimSpace(a), bytes.TrimSpace(b))
}

// unsupportedChange reports whether in changes a field the branch cannot carry.
func unsupportedChange(cur *entity.Entity, in *entity.UpdateEntityInput) bool {
	switch {
	case in.Metadata != nil && !sameMetadata(*in.Metadata, cur.Metadata):
		return true
	case in.AuthorID != nil && (cur.AuthorID == nil || *in.AuthorID != *cur.AuthorID):
		return true
	case in.ClearAuthor && cur.AuthorID != nil:
		return true
	case in.BylinePersonID != nil && (cur.BylinePersonID == nil || *in.BylinePersonID != *cur.BylinePersonID):
		return true
	case in.ClearBylinePerson && cur.BylinePersonID != nil:
		return true
	case in.BylineOrg != nil && *in.BylineOrg != cur.BylineOrg:
		return true
	}
	return false
}

// UpdateEntity stages the change as the branch item of the entry. The expected version, or else the token the form
// posted, or else the token this request read, says which revision of the item the editor saw.
func (s branchEntities) UpdateEntity(ctx context.Context, id uuid.UUID, userID *uuid.UUID, in *entity.UpdateEntityInput) (*entity.Entity, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.EntityStore.UpdateEntity(ctx, id, userID, in)
	}
	st, err := s.load(ctx, b, id)
	if err != nil {
		return nil, err
	}
	if unsupportedChange(st.cur, in) {
		return nil, ErrBranchUnsupported
	}
	next := *st.cur
	if in.Name != nil {
		next.Name = *in.Name
	}
	if in.Slug != nil {
		next.Slug = *in.Slug
	}
	if in.Locale != nil {
		next.Locale = *in.Locale
	}
	if in.Attributes != nil {
		next.Attributes = *in.Attributes
		if in.MergeAttributes {
			if next.Attributes, err = entity.MergePatch(st.cur.Attributes, *in.Attributes); err != nil {
				return nil, fmt.Errorf("%w: %v", entity.ErrValidationFailed, err)
			}
		}
	}
	switch {
	case in.ClearParent:
		next.ParentID = nil
	case in.ParentID != nil:
		next.ParentID = in.ParentID
	}
	if in.Status != nil {
		next.Status = *in.Status
	}
	tok := b.Token(changeset.KindEntity, id.String())
	switch {
	case in.ExpectedVersion != nil:
		tok = revToken(*in.ExpectedVersion - st.baseVersion())
	case b.Posted() != "":
		tok = b.Posted()
	}
	return s.save(ctx, b, st, &next, changeset.OpUpsert, tok, userID)
}

// revToken is the item token of revision rev; a negative revision never matches.
func revToken(rev int) string {
	if rev == 0 {
		return ""
	}
	return strconv.Itoa(rev)
}

// UpdateEntityStatus stages the status on the branch; it never publishes, the status takes effect at merge.
func (s branchEntities) UpdateEntityStatus(ctx context.Context, id uuid.UUID, userID *uuid.UUID, status entity.EntityStatus) (*entity.Entity, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.EntityStore.UpdateEntityStatus(ctx, id, userID, status)
	}
	st, err := s.load(ctx, b, id)
	if err != nil {
		return nil, err
	}
	next := *st.cur
	next.Status = status
	return s.save(ctx, b, st, &next, changeset.OpUpsert, itemToken(st.item), userID)
}

// DeleteEntity stages the delete on the branch; an entry new on the branch is dropped from it.
func (s branchEntities) DeleteEntity(ctx context.Context, id uuid.UUID) error {
	b := branchFrom(ctx)
	if b == nil {
		return s.EntityStore.DeleteEntity(ctx, id)
	}
	st, err := s.load(ctx, b, id)
	if err != nil {
		return err
	}
	var by *uuid.UUID
	if u := userFrom(ctx); u != nil {
		if id, perr := uuid.Parse(u.ID); perr == nil {
			by = &id
		}
	}
	_, err = s.save(ctx, b, st, st.cur, changeset.OpDelete, itemToken(st.item), by)
	return err
}

// ScheduleEntity is not available on a branch: the schedule is stored live.
func (s branchEntities) ScheduleEntity(ctx context.Context, id uuid.UUID, userID *uuid.UUID, at time.Time) (*entity.Entity, error) {
	if branchFrom(ctx) != nil {
		return nil, ErrBranchUnsupported
	}
	return s.EntityStore.ScheduleEntity(ctx, id, userID, at)
}

// MoveEntity is not available on a branch: the order is stored live.
func (s branchEntities) MoveEntity(ctx context.Context, id uuid.UUID, userID *uuid.UUID, in entity.MoveInput) (*entity.MoveResult, error) {
	if branchFrom(ctx) != nil {
		return nil, ErrBranchUnsupported
	}
	return s.EntityStore.MoveEntity(ctx, id, userID, in)
}

// RestoreVersion is not available on a branch: a branch item has no version history.
func (s branchEntities) RestoreVersion(ctx context.Context, id uuid.UUID, userID *uuid.UUID, version int) (*entity.Entity, error) {
	if branchFrom(ctx) != nil {
		return nil, ErrBranchUnsupported
	}
	return s.EntityStore.RestoreVersion(ctx, id, userID, version)
}
