package entity

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/agentpolicystate"
	"hatamoto.dev/core/internal/jsonx"
)

// EntityLinkSync is the v2 linking surface the entity service calls after a
// successful update. Kept as an interface so:
//   - entity does not need to import internal/linking/v2 (one-way dep)
//   - tests can pass a noop and assert without DB
//
// Both methods must accept a fresh context.Background() — the request
// context the HTTP handler holds is cancelled when the response writes,
// and the v2 sync runs in a goroutine that outlives the request.
type EntityLinkSync interface {
	// Reindex refreshes hatamoto_entity_link_index for sourceEntityID based on
	// whatever <a data-entity-id> tags currently live in its stored content.
	// See internal/linking/v2/indexer.go.
	Reindex(ctx context.Context, sourceEntityID uuid.UUID) error

	// RewriteForEntity rewrites the href of every <a data-entity-id="X">
	// across the codebase to newCanonicalURL when X's own slug changes. See internal/linking/v2/rewriter.go.
	RewriteForEntity(ctx context.Context, targetEntityID uuid.UUID, newCanonicalURL, reason string, actor *uuid.UUID) error

	// ResolveCanonical returns the post-update canonical URL for the entity
	// whose slug changed, so the rewriter has a destination href.
	ResolveCanonical(ent *Entity) (string, error)
}

// noopLinkSync is the default if the server hasn't wired up v2 yet. Lets
// the entity service ship without a hard dependency on v2 during the
// rollout window.
type noopLinkSync struct{}

func (noopLinkSync) Reindex(context.Context, uuid.UUID) error { return nil }
func (noopLinkSync) RewriteForEntity(context.Context, uuid.UUID, string, string, *uuid.UUID) error {
	return nil
}
func (noopLinkSync) ResolveCanonical(*Entity) (string, error) { return "", nil }

// Service provides business logic for entity management.
type Service struct {
	schemaRepo     SchemaRepository
	entityRepo     EntityRepository
	validator      *Validator
	logger         *slog.Logger
	linkSync       EntityLinkSync
	events         EventSink
	pluginAudit    TxAudit // audit hook of the plugin write path; nil = none
	beforeSave     BeforeSaveFunc
	urls           *URLRegistry
	onSchemaChange func()
	bylines        BylineResolver
	pathChanged    PathChangeFunc
	patternChanged SchemaPatternFunc
	live           LiveFunc
	reuse          ReuseStatus
	unpublish      *UnpublishStore
	review         ReviewGate
	archived       LiveFunc
	orderChanged   OrderFunc
	cascade        *cascadeHook
}

// NewService creates a new entity service.
func NewService(schemaRepo SchemaRepository, entityRepo EntityRepository, logger *slog.Logger) *Service {
	return &Service{
		schemaRepo: schemaRepo,
		entityRepo: entityRepo,
		validator:  NewValidator(),
		logger:     logger,
		linkSync:   noopLinkSync{},
		urls:       NewURLRegistry(schemaRepo, logger),
	}
}

// URLRegistry exposes the schema URL registry. It is invalidated by
// CreateSchema, UpdateSchema and DeleteSchema.
func (s *Service) URLRegistry() *URLRegistry { return s.urls }

// siteIsMulti reports whether the site serves several languages, by the same
// locale set the public read side uses. A failed or degraded snapshot counts
// as one language, so a create then stores the site language, which is always
// publicly visible.
func (s *Service) siteIsMulti(ctx context.Context) bool {
	snap, err := s.urls.Snapshot(ctx)
	return err == nil && !snap.Degraded() && snap.Locales().Multi()
}

// SetOnSchemaChange registers a callback run after a schema is created,
// updated or deleted (after the URL registry was invalidated), for example to
// purge caches derived from schema settings.
func (s *Service) SetOnSchemaChange(fn func()) { s.onSchemaChange = fn }

func (s *Service) schemaChanged() {
	s.urls.Invalidate()
	if s.onSchemaChange != nil {
		s.onSchemaChange()
	}
}

// SetLinkSync installs the v2 linking sync hook. Called by the server
// during dependency wiring (server.go) after both the entity service and
// the v2 package are constructed. Safe to call before any request flows
// through UpdateEntity.
func (s *Service) SetLinkSync(sync EntityLinkSync) {
	if sync == nil {
		s.linkSync = noopLinkSync{}
		return
	}
	s.linkSync = sync
}

// --- Schema Operations ---

// CreateSchema creates a new entity schema.
func (s *Service) CreateSchema(ctx context.Context, input *CreateSchemaInput) (*EntitySchema, error) {
	// Validate the JSON schema itself
	if err := s.validator.ValidateSchema(input.Schema); err != nil {
		return nil, err
	}
	if err := ValidateSchemaSettingsForWrite(input.Settings); err != nil {
		return nil, err
	}

	// Auto-generate slug if not provided
	if input.Slug == "" {
		input.Slug = generateSlug(input.Name)
	} else {
		input.Slug = normalizeSlug(input.Slug)
	}
	if err := ValidateEditorSetting(input.Slug, input.Schema, input.Settings); err != nil {
		return nil, err
	}
	if err := s.checkFeedCollision(ctx, input.Slug, nil, input.Settings); err != nil {
		return nil, err
	}

	schema, err := s.schemaRepo.Create(ctx, input)
	if err != nil {
		s.logger.Error("failed to create schema",
			slog.String("name", input.Name),
			slog.String("error", err.Error()),
		)
		return nil, err
	}
	s.schemaChanged()

	s.logger.Info("created entity schema",
		slog.String("schema_id", schema.ID.String()),
		slog.String("name", schema.Name),
		slog.String("slug", schema.Slug),
	)

	return schema, nil
}

// GetSchema retrieves an entity schema by ID.
func (s *Service) GetSchema(ctx context.Context, id uuid.UUID) (*EntitySchema, error) {
	return s.schemaRepo.GetByID(ctx, id)
}

// GetSchemaBySlug retrieves an entity schema by slug.
func (s *Service) GetSchemaBySlug(ctx context.Context, slug string) (*EntitySchema, error) {
	return s.schemaRepo.GetBySlug(ctx, slug)
}

// UpdateSchema modifies an entity schema. The read, the validation and the
// write run in one transaction holding the schema row lock, so they cannot
// interleave with the SEO settings patch (PatchSchemaSEOTx). The URL registry
// and pattern hooks run after the commit.
func (s *Service) UpdateSchema(ctx context.Context, id uuid.UUID, input *UpdateSchemaInput) (*EntitySchema, error) {
	var existing, schema *EntitySchema
	err := s.schemaRepo.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		if existing, err = s.schemaRepo.GetByIDForUpdate(ctx, tx, id); err != nil {
			return err
		}
		schema, err = s.writeSchemaTx(ctx, tx, existing, input, false)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.schemaChanged()
	if s.patternChanged != nil && urlRouting(existing.Settings) != urlRouting(schema.Settings) {
		s.patternChanged(ctx, existing, schema)
	}

	s.logger.Info("updated entity schema",
		slog.String("schema_id", schema.ID.String()),
		slog.String("name", schema.Name),
	)

	return schema, nil
}

// writeSchemaTx validates input against the locked existing schema and writes
// it inside tx. A built-in schema only changes as checkBuiltinUpdate allows,
// unless the caller has done its own built-in check (builtinChecked).
func (s *Service) writeSchemaTx(ctx context.Context, tx pgx.Tx, existing *EntitySchema, input *UpdateSchemaInput, builtinChecked bool) (*EntitySchema, error) {
	if existing.IsBuiltin && !builtinChecked {
		if err := checkBuiltinUpdate(existing, input); err != nil {
			return nil, err
		}
	}

	// Validate new schema if provided
	if input.Schema != nil {
		if err := s.validator.ValidateSchema(*input.Schema); err != nil {
			return nil, err
		}
	}

	if input.Settings != nil {
		if err := ValidateSchemaSettingsForWrite(*input.Settings); err != nil {
			return nil, err
		}
	}

	if input.Schema != nil || input.Settings != nil {
		schemaJSON, settings := existing.Schema, existing.Settings
		if input.Schema != nil {
			schemaJSON = *input.Schema
		}
		if input.Settings != nil {
			settings = *input.Settings
		}
		if err := ValidateEditorSetting(existing.Slug, schemaJSON, settings); err != nil {
			return nil, err
		}
	}

	if input.Settings != nil {
		if err := s.checkFeedCollision(ctx, existing.Slug, existing.Settings, *input.Settings); err != nil {
			return nil, err
		}
	}

	schema, err := s.schemaRepo.UpdateTx(ctx, tx, existing.ID, input)
	if err != nil {
		s.logger.Error("failed to update schema",
			slog.String("schema_id", existing.ID.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}
	return schema, nil
}

// DeleteSchema removes an entity schema.
func (s *Service) DeleteSchema(ctx context.Context, id uuid.UUID) error {
	// Check if schema exists and is not built-in
	existing, err := s.schemaRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}

	if existing.IsBuiltin {
		return ErrCannotDeleteBuiltin
	}

	// Check if schema is in use
	count, err := s.schemaRepo.CountEntities(ctx, id)
	if err != nil {
		return err
	}

	if count > 0 {
		return fmt.Errorf("%w: %d entities are using this schema", ErrSchemaInUse, count)
	}

	if err := s.schemaRepo.Delete(ctx, id); err != nil {
		s.logger.Error("failed to delete schema",
			slog.String("schema_id", id.String()),
			slog.String("error", err.Error()),
		)
		return err
	}
	s.schemaChanged()

	s.logger.Info("deleted entity schema",
		slog.String("schema_id", id.String()),
	)

	return nil
}

// ListSchemas retrieves all entity schemas.
func (s *Service) ListSchemas(ctx context.Context) ([]*EntitySchema, error) {
	return s.schemaRepo.List(ctx)
}

// --- Entity Operations ---

// CreateEntity creates a new entity.
func (s *Service) CreateEntity(ctx context.Context, userID *uuid.UUID, input *CreateEntityInput) (*Entity, error) {
	// An empty locale stays empty here: the schema default (und for a shared
	// type) is applied below, otherwise the database stores the site language.
	// NormalizeLocale rejects a user-supplied und, so the default comes after it.
	if input.Locale != "" {
		locale, err := NormalizeLocale(input.Locale)
		if err != nil {
			return nil, err
		}
		input.Locale = locale
	}
	// Get the schema
	schema, err := s.schemaRepo.GetByID(ctx, input.SchemaID)
	if err != nil {
		return nil, err
	}
	if err := Authorize(ctx, authz.ActionEntityCreate, authz.Object{Kind: "entity", Schema: schema.Slug, Locale: input.Locale}); err != nil {
		return nil, err
	}
	input.Locale = schema.DefaultLocale(input.Locale, func() bool { return s.siteIsMulti(ctx) })

	// Validate attributes against schema
	if err := s.validator.ValidateAttributes(schema.Schema, input.Attributes); err != nil {
		return nil, err
	}

	// Server-side sanitize rich-text HTML at the write boundary (defense in
	// depth vs. the client sanitizer). Runs after schema validation, which only
	// checks structure, not HTML safety.
	if cleaned, err := sanitizeAttributes(input.Attributes); err != nil {
		return nil, err
	} else {
		input.Attributes = cleaned
	}
	if input.Attributes, err = normalizeDocRaw(docWrite, nil, input.Attributes, EligibleForPageDoc(schema)); err != nil {
		return nil, err
	}

	// Auto-generate slug if not provided
	if input.Slug == "" {
		input.Slug = generateSlug(input.Name)
	} else {
		input.Slug = normalizeSlug(input.Slug)
	}

	if s.beforeSave != nil {
		draft := &BeforeSaveInput{Operation: "create", SchemaSlug: schema.Slug, Name: input.Name, Slug: input.Slug, Locale: input.Locale, Attributes: input.Attributes}
		attrs, err := s.runBeforeSave(ctx, draft, schema)
		if err != nil {
			return nil, err
		}
		input.Name, input.Attributes = draft.Name, attrs
		if draft.Slug != "" {
			input.Slug = normalizeSlug(draft.Slug)
		}
	}

	if input.ParentID != nil {
		if err := s.checkParent(ctx, nil, *input.ParentID); err != nil {
			return nil, err
		}
	}
	if err := s.creditCreate(ctx, input); err != nil {
		return nil, err
	}
	input.Status = lockedStatus(schema, input.Attributes)
	if err := authorizeLocked(ctx, StatusDraft, input.Status, authz.Object{Kind: "entity", Schema: schema.Slug, Locale: input.Locale}); err != nil {
		return nil, err
	}

	entity, err := s.entityRepo.Create(ctx, userID, input)
	if err != nil {
		s.logger.Error("failed to create entity",
			slog.String("name", input.Name),
			slog.String("schema_id", input.SchemaID.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	// Attach schema to response
	entity.Schema = schema
	s.personChanged(ctx, entity)

	s.logger.Info("created entity",
		slog.String("entity_id", entity.ID.String()),
		slog.String("name", entity.Name),
		slog.String("schema", schema.Slug),
	)

	s.fireLive(ctx, entity.ID)
	s.emit(ctx, EventCreated, entity, schema.Slug)

	return entity, nil
}

// GetEntity retrieves an entity by ID.
func (s *Service) GetEntity(ctx context.Context, id uuid.UUID) (*Entity, error) {
	return s.entityRepo.GetByID(ctx, id)
}

// GetEntityBySlug retrieves an entity by slug.
func (s *Service) GetEntityBySlug(ctx context.Context, slug string) (*Entity, error) {
	return s.entityRepo.GetBySlug(ctx, slug)
}

// GetEntityByParentSlug retrieves the row with slug directly under parent (a
// root row when parent is nil). Slugs are unique per schema, not among all
// siblings: with schemaSlug the lookup is exact; without it, rows of several
// schemas sharing the slug give ErrAmbiguousSlug rather than a guess.
func (s *Service) GetEntityByParentSlug(ctx context.Context, parent *uuid.UUID, slug, schemaSlug string) (*Entity, error) {
	hs, ok := s.entityRepo.(HierarchyStore)
	if !ok {
		return nil, errors.New("entity repository has no hierarchy support")
	}
	return hs.Child(ctx, parent, slug, schemaSlug)
}

// UpdateEntity modifies an entity.
func (s *Service) UpdateEntity(ctx context.Context, id uuid.UUID, userID *uuid.UUID, input *UpdateEntityInput) (*Entity, error) {
	return s.updateEntity(ctx, id, userID, input, nil)
}

// updateEntity is the body of UpdateEntity. With a non-nil preview it stops
// before anything is staged, stored or emitted and fills the preview instead
// (see DryRunUpdate).
func (s *Service) updateEntity(ctx context.Context, id uuid.UUID, userID *uuid.UUID, input *UpdateEntityInput, preview *UpdatePreview) (*Entity, error) {
	// Get current entity to validate against its schema
	existing, err := s.entityRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	// A person changing live content may have to send it for review instead
	// (see ReviewGate). Machine writes (KeepUpdatedAt) never are.
	var plan ReviewPlan
	if !input.KeepUpdatedAt && live(existing.Status) && !IsReuseSchema(existing.Schema) {
		if plan, err = s.reviewPlan(ctx, existing, ReviewEdit); err != nil {
			return nil, err
		}
	}
	if err := authorizeReview(ctx, plan, authz.ActionEntityUpdate, existing.AuthzObject()); err != nil {
		return nil, noReviewInstead(ctx, existing, plan, err)
	}
	if preview != nil {
		preview.Version, preview.authorized = existing.Version, true
	}
	if !input.KeepUpdatedAt && askedDirectly(existing) {
		if err := askAgentPolicy(ctx, existing, agentpolicystate.ActionEdit); err != nil {
			return nil, err
		}
	}
	unsupported := unsupportedForReview(existing, input) // before the credit and locked-status rewrites below

	// A merge patch becomes the full merged object here, so validation,
	// sanitising, hooks, ownership and review all see what will be stored.
	if input.MergeAttributes && input.Attributes != nil {
		if input.Attributes.Kind() == 'n' {
			return nil, fmt.Errorf("%w: attributes: null in a merge patch would remove every attribute; send null for each attribute to remove", ErrValidationFailed)
		}
		merged, err := MergePatch(existing.Attributes, *input.Attributes)
		if errors.Is(err, ErrStoredAttributes) {
			return nil, err // stored data, not the caller's input: not a validation error
		}
		if err != nil {
			return nil, fmt.Errorf("%w: attributes: %v", ErrValidationFailed, err)
		}
		input.Attributes = &merged
	}
	input.MergeAttributes = false // resolved: a retry with the same input must not merge again

	// The auto-conversion below fills Attributes when the caller sent none; that
	// is a machine rewrite, so only caller-sent attributes can hand ownership
	// over, and they are compared as sent (before sanitising and normalising).
	var callerAttrs jsontext.Value
	if input.Attributes != nil {
		callerAttrs = bytes.Clone(*input.Attributes)
	}

	if input.Locale != nil {
		locale, err := NormalizeLocale(*input.Locale)
		if err != nil {
			return nil, err
		}
		input.Locale = &locale
	}

	// Validate new attributes if provided
	if input.Attributes != nil {
		if err := s.validator.ValidateAttributes(existing.Schema.Schema, *input.Attributes); err != nil {
			return nil, err
		}
		// Sanitize rich-text HTML before persisting (see CreateEntity).
		// Only values that differ from the stored attributes are sanitised, so
		// an unchanged save leaves legacy content byte-identical.
		// The baseline (existing) is read above, outside the write: Update has
		// no transaction/row lock to share, and a concurrent save in between can
		// only make a previously stored value count as unchanged. Accepted risk;
		// tighten with SELECT ... FOR UPDATE in the repo Update if needed.
		cleaned, err := sanitizeAttributesAgainst(*input.Attributes, existing.Attributes)
		if err != nil {
			return nil, err
		}
		input.Attributes = &cleaned
	}
	if input.Attributes != nil {
		attrs, err := normalizeDocRaw(docWrite, existing.Attributes, *input.Attributes, EligibleForPageDoc(existing.Schema))
		if err != nil {
			return nil, err
		}
		input.Attributes = &attrs
	} else if attrs, changed := convertUnconverted(existing); changed {
		// Any write of a page that still has only page_sections converts it once.
		input.Attributes = &attrs
	}

	if s.beforeSave != nil {
		draft := &BeforeSaveInput{Operation: "update", ID: &id, SchemaSlug: existing.Schema.Slug, Name: existing.Name, Slug: existing.Slug, Locale: existing.Locale, Attributes: existing.Attributes}
		if input.Name != nil {
			draft.Name = *input.Name
		}
		if input.Slug != nil {
			draft.Slug = *input.Slug
		}
		if input.Locale != nil {
			draft.Locale = *input.Locale
		}
		if input.Attributes != nil {
			draft.Attributes = *input.Attributes
		}
		origName, origSlug, origAttrs := draft.Name, draft.Slug, draft.Attributes
		attrs, err := s.runBeforeSave(ctx, draft, existing.Schema)
		if err != nil {
			return nil, err
		}
		if draft.Name != origName {
			input.Name = &draft.Name
		}
		if draft.Slug != origSlug {
			slug := normalizeSlug(draft.Slug)
			input.Slug = &slug
		}
		if !bytes.Equal(attrs, origAttrs) {
			input.Attributes = &attrs
		}
	}

	if input.ParentID != nil && !input.ClearParent {
		if err := s.checkParent(ctx, &id, *input.ParentID); err != nil {
			return nil, err
		}
	}
	if err := s.creditUpdate(ctx, existing, input, preview != nil); err != nil {
		return nil, err
	}

	// A person changing the structure of a plugin-imported entity takes it
	// over; the repository writes origin = 'owner' in the same transaction.
	// Machine rewrites (KeepUpdatedAt) never do.
	if !input.KeepUpdatedAt && structuralChange(existing, input, callerAttrs) {
		input.TakeOwnership = true
	}

	attrs := existing.Attributes
	if input.Attributes != nil {
		attrs = *input.Attributes
	}
	if st := lockedStatus(existing.Schema, attrs); st != nil {
		input.Status = st
		if plan, err = s.settleLockedPlan(ctx, existing, st, plan, authz.ActionEntityUpdate, input.KeepUpdatedAt); err != nil {
			return nil, err
		}
	}
	if err := refuseUnheld(ctx, existing, plan); err != nil {
		return nil, err
	}
	input.RefuseLive = draftOnly(ctx, existing, plan)
	if preview != nil { // dry run: stop before anything is staged or stored
		if plan.Held && unsupported {
			return nil, ErrReviewUnsupported
		}
		if input.ExpectedVersion != nil && *input.ExpectedVersion != existing.Version {
			return nil, &VersionConflictError{Current: existing.Version} // as holdUpdate
		}
		return nil, preview.fill(existing.Attributes, attrs, plan.Held)
	}
	if plan.Held {
		if unsupported {
			return nil, ErrReviewUnsupported
		}
		return nil, s.holdUpdate(ctx, existing, input, attrs, plan)
	}

	entity, err := s.entityRepo.Update(ctx, id, userID, input)
	if err != nil {
		s.logger.Error("failed to update entity",
			slog.String("entity_id", id.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	// Attach schema to response
	entity.Schema = existing.Schema
	s.personChanged(ctx, entity)

	s.logger.Info("updated entity",
		slog.String("entity_id", entity.ID.String()),
		slog.String("name", entity.Name),
		slog.Int("version", entity.Version),
	)

	// v2 linking sync (ADR §4.3, Phase 1 §E).
	//
	// Reindex runs after every successful update so hatamoto_entity_link_index
	// always reflects what's in attributes.content. The rewriter fires only
	// when this entity's own slug changed — otherwise the
	// existing index rows pointing at it stay valid.
	//
	// Both calls use context.Background() because the HTTP handler will
	// cancel the request ctx as soon as the response writes, and these
	// goroutines outlive that. They go through the EntityLinkSync interface
	// (raw DB access inside v2) rather than recursing back through
	// s.UpdateEntity, which would re-trigger this hook ad infinitum.
	s.fireLinkSync(existing, entity, userID)
	s.firePathChange(ctx, existing, entity, userID)

	s.emitSaved(ctx, existing, entity)

	return entity, nil
}

// emitSaved announces an update. A save that took the entity live (a person
// made public) is a publish: it retires the automatic redirects at its path
// and emits entity.published, as UpdateEntityStatus does.
func (s *Service) emitSaved(ctx context.Context, before, after *Entity) {
	if before.Status != StatusPublished && after.Status == StatusPublished {
		s.fireLive(ctx, after.ID)
		s.emit(ctx, EventPublished, after, before.Schema.Slug, withPrevStatus(before.Status))
		return
	}
	if after.Status == StatusPublished && before.Locale != after.Locale {
		// A locale change can take a published entity live (into the site
		// language): retire the automatic redirects at its path, as a publish does.
		s.fireLive(ctx, after.ID)
	}
	s.emit(ctx, EventUpdated, after, before.Schema.Slug, withPrevStatus(before.Status))
}

// fireLinkSync dispatches the post-Update v2 hooks in background goroutines.
// Logs all errors at warn level — partial linking-sync failure must never
// fail the user-facing update.
func (s *Service) fireLinkSync(before, after *Entity, actor *uuid.UUID) {
	sync := s.linkSync
	if sync == nil {
		return
	}

	go func() {
		bgCtx := context.Background()
		if err := sync.Reindex(bgCtx, after.ID); err != nil {
			s.logger.Warn("link sync reindex failed",
				slog.String("entity_id", after.ID.String()),
				slog.String("error", err.Error()),
			)
		}
	}()

	s.fireLinkRewrite(before, after, actor)
}

// fireLinkRewrite rewrites the inbound links of an entity whose slug changed,
// unless a path observer does it.
func (s *Service) fireLinkRewrite(before, after *Entity, actor *uuid.UUID) {
	sync := s.linkSync
	if sync == nil || before.Slug == after.Slug {
		return
	}
	// With a path observer installed it rewrites the inbound links of a
	// published entity (and of everything below it) itself, in the same pass
	// that writes the redirects; a second, concurrent rewrite would only
	// double the link versions.
	if s.pathChanged != nil && after.Status == StatusPublished {
		return
	}

	go func() {
		bgCtx := context.Background()
		newURL, err := sync.ResolveCanonical(after)
		if err != nil || newURL == "" {
			s.logger.Warn("link sync skipped: cannot resolve canonical URL",
				slog.String("entity_id", after.ID.String()),
				slog.Any("error", err),
			)
			return
		}
		if err := sync.RewriteForEntity(bgCtx, after.ID, newURL, "slug_change", actor); err != nil {
			s.logger.Warn("link sync rewrite failed",
				slog.String("entity_id", after.ID.String()),
				slog.String("new_url", newURL),
				slog.String("error", err.Error()),
			)
		}
	}()
}

// structuralChange reports whether an update changes what a plugin imported:
// the slug, the parent, or the body and SEO attributes (see structuralKeys).
// Name, locale and every other attribute do not count, and entities have no
// template field, so there is nothing to detect for it. The attributes are
// the caller's, before normalisation and hooks, so a round trip that the
// service itself rewrites is not an edit.
func structuralChange(ex *Entity, in *UpdateEntityInput, callerAttrs jsontext.Value) bool {
	if in.Slug != nil && *in.Slug != ex.Slug {
		return true
	}
	if in.ClearParent && ex.ParentID != nil {
		return true
	}
	if in.ParentID != nil && !in.ClearParent && (ex.ParentID == nil || *in.ParentID != *ex.ParentID) {
		return true
	}
	return callerAttrs != nil && structuralAttrsChanged(ex.Schema, carryStoredDoc(ex, callerAttrs), ex.Attributes)
}

// carryStoredDoc puts the stored page_doc and page_sections into a caller blob
// that left the doc out or sent the stored one, with derived sections: the
// service carries them over, so they are not an edit. Any other blob is
// returned as sent.
func carryStoredDoc(ex *Entity, caller jsontext.Value) jsontext.Value {
	stored, ok := decodeObject(ex.Attributes)
	if !ok {
		return caller
	}
	in, ok := decodeObject(caller)
	if !ok {
		return caller
	}
	storedDoc, hasStored := stored[keyDoc]
	if inDoc, hasIn := in[keyDoc]; !hasStored || (hasIn && !sameJSON(inDoc, storedDoc)) {
		return caller
	}
	carried, err := normalizeDocRaw(docWrite, ex.Attributes, caller, EligibleForPageDoc(ex.Schema))
	if err != nil {
		return caller
	}
	return carried
}

// conditionalStatusUpdater is implemented by repositories that can compare the
// version under the row lock when they change the status.
type conditionalStatusUpdater interface {
	UpdateStatusIf(ctx context.Context, id uuid.UUID, userID *uuid.UUID, status EntityStatus, expected *int) (*Entity, error)
}

// UpdateEntityStatus changes an entity's status.
func (s *Service) UpdateEntityStatus(ctx context.Context, id uuid.UUID, userID *uuid.UUID, status EntityStatus) (*Entity, error) {
	return s.UpdateEntityStatusIf(ctx, id, userID, status, nil)
}

// UpdateEntityStatusIf is UpdateEntityStatus refused with a
// *VersionConflictError when expected is set and the entity's version is no
// longer *expected. The version itself is not changed by a status change.
func (s *Service) UpdateEntityStatusIf(ctx context.Context, id uuid.UUID, userID *uuid.UUID, status EntityStatus, expected *int) (*Entity, error) {
	if !ValidStatus(status) {
		return nil, ErrInvalidStatus
	}

	// Best-effort pre-read so a transition to published can be told apart
	// from a re-save. Copy the status: repositories may mutate in place.
	// The schema slug is read here too: UpdateStatus's RETURNING row carries
	// no joined schema, and subscribers key on the slug.
	var prevStatus EntityStatus
	var schemaSlug string
	var reuse bool
	var plan ReviewPlan
	prev, prevErr := s.entityRepo.GetByID(ctx, id)
	if expected != nil && prevErr != nil {
		return nil, prevErr
	}
	if hasSubject(ctx) {
		if prevErr != nil {
			return nil, prevErr
		}
		if live(status) && gateable(prev) {
			var err error
			if plan, err = s.reviewPlan(ctx, prev, ReviewPublish); err != nil {
				return nil, err
			}
		}
		if err := authorizeReview(ctx, plan, statusAction(prev.Status, status), prev.AuthzObject()); err != nil {
			return nil, err
		}
		if live(prev.Status) && !live(status) {
			if err := askAgentPolicy(ctx, prev, agentpolicystate.ActionUnpublish); err != nil {
				return nil, err
			}
		}
	}
	if prevErr == nil {
		prevStatus = prev.Status
		if prev.Schema != nil {
			schemaSlug = prev.Schema.Slug
			reuse = IsReuseSchema(prev.Schema)
		}
	}
	if schemaSlug == personSchemaSlug {
		return nil, errPersonStatus
	}
	if reuse {
		return nil, errReuseStatus
	}
	if expected != nil && *expected != prev.Version {
		return nil, &VersionConflictError{Current: prev.Version}
	}
	if plan.Held {
		return nil, s.sendForReview(ctx, heldChange(ReviewPublish, prev, status), plan)
	}

	var entity *Entity
	var err error
	if expected == nil {
		entity, err = s.entityRepo.UpdateStatus(ctx, id, userID, status)
	} else if cu, ok := s.entityRepo.(conditionalStatusUpdater); ok {
		entity, err = cu.UpdateStatusIf(ctx, id, userID, status, expected)
	} else {
		err = errors.New("conditional status changes are not supported by this store")
	}
	if err != nil {
		if errors.Is(err, ErrVersionConflict) {
			s.logger.Info("status change lost to a concurrent edit",
				slog.String("entity_id", id.String()),
				slog.String("status", string(status)),
			)
			return nil, err
		}
		s.logger.Error("failed to update entity status",
			slog.String("entity_id", id.String()),
			slog.String("status", string(status)),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	s.logger.Info("updated entity status",
		slog.String("entity_id", entity.ID.String()),
		slog.String("status", string(status)),
	)

	if status == StatusPublished {
		s.fireLive(ctx, entity.ID)
	}
	if status == StatusArchived && s.archived != nil {
		s.archived(ctx, []uuid.UUID{entity.ID})
	}
	if status == StatusPublished && prevStatus != StatusPublished {
		s.emit(ctx, EventPublished, entity, schemaSlug, withPrevStatus(prevStatus))
	} else {
		s.emit(ctx, EventUpdated, entity, schemaSlug, withPrevStatus(prevStatus))
	}

	return entity, nil
}

// ErrScheduleInPast is returned when a scheduled time is not in the future.
var ErrScheduleInPast = errors.New("scheduled time must be in the future")

// scheduler is implemented by repositories that can schedule an entity.
type scheduler interface {
	Schedule(ctx context.Context, id uuid.UUID, userID *uuid.UUID, at time.Time) (*Entity, error)
}

// ScheduleEntity sets the entity to publish automatically at the given time.
func (s *Service) ScheduleEntity(ctx context.Context, id uuid.UUID, userID *uuid.UUID, at time.Time) (*Entity, error) {
	sc, ok := s.entityRepo.(scheduler)
	if !ok {
		return nil, errors.New("scheduling is not supported by this store")
	}
	if !at.After(time.Now()) {
		return nil, ErrScheduleInPast
	}
	var prevStatus EntityStatus
	var plan ReviewPlan
	prev, prevErr := s.entityRepo.GetByID(ctx, id)
	if hasSubject(ctx) {
		if prevErr != nil {
			return nil, prevErr
		}
		if gateable(prev) {
			var err error
			if plan, err = s.reviewPlan(ctx, prev, ReviewSchedule); err != nil {
				return nil, err
			}
		}
		if err := authorizeReview(ctx, plan, authz.ActionEntityPublish, prev.AuthzObject()); err != nil {
			return nil, err
		}
	}
	if prevErr == nil {
		prevStatus = prev.Status
		if prev.Schema != nil {
			if prev.Schema.Slug == personSchemaSlug {
				return nil, errPersonStatus
			}
			if IsReuseSchema(prev.Schema) {
				return nil, errReuseStatus
			}
		}
	}
	if plan.Held {
		c := heldChange(ReviewSchedule, prev, StatusScheduled)
		c.PublishedAt = &at
		return nil, s.sendForReview(ctx, c, plan)
	}
	e, err := sc.Schedule(ctx, id, userID, at)
	if err != nil {
		return nil, err
	}
	var schemaSlug string
	if prev, err := s.entityRepo.GetByID(ctx, id); err == nil && prev.Schema != nil {
		schemaSlug = prev.Schema.Slug
	}
	s.emit(ctx, EventUpdated, e, schemaSlug, withPrevStatus(prevStatus))
	return e, nil
}

// DeleteEntity removes an entity.
func (s *Service) DeleteEntity(ctx context.Context, id uuid.UUID) error {
	// Asked first: a caller who may not delete must not learn whether the entity has children.
	if err := s.authorizeStored(ctx, id, authz.ActionEntityDelete); err != nil {
		return err
	}
	// Deleting a parent would re-root its children: their URLs change without a
	// redirect, and siblings of one slug under other parents could collide.
	if hs, ok := s.entityRepo.(HierarchyStore); ok {
		has, err := hs.HasChildren(ctx, id)
		if err != nil {
			return err
		}
		if has {
			return ErrHasChildren
		}
	}
	// Best-effort pre-read: the row is gone after Delete and subscribers
	// want its name and schema.
	var deleted *Entity
	if s.events != nil {
		if prev, err := s.entityRepo.GetByID(ctx, id); err == nil {
			cp := *prev
			deleted = &cp
		}
	}

	if s.bylines != nil {
		if prev, err := s.entityRepo.GetByID(ctx, id); err == nil && prev.Schema != nil && prev.Schema.Slug == personSchemaSlug {
			if err := s.bylines.PersonDeleting(ctx, id); err != nil {
				return fmt.Errorf("failed to detach the person from their posts: %w", err)
			}
		}
	}

	announce, err := s.collectCascade(ctx, nil, id)
	if err != nil {
		return err
	}

	if err := s.entityRepo.Delete(ctx, id); err != nil {
		s.logger.Error("failed to delete entity",
			slog.String("entity_id", id.String()),
			slog.String("error", err.Error()),
		)
		return err
	}

	s.logger.Info("deleted entity",
		slog.String("entity_id", id.String()),
	)

	if announce != nil {
		announce(ctx)
	}

	if deleted == nil {
		deleted = &Entity{ID: id}
	}
	s.emit(ctx, EventDeleted, deleted, "", func(ev *Event) { ev.Entity = deleted })

	return nil
}

// ListEntities retrieves entities with filtering and keyset pagination.
func (s *Service) ListEntities(ctx context.Context, filter *ListEntitiesFilter, page *KeysetPage) (*PagedResult[*Entity], error) {
	return s.entityRepo.List(ctx, filter, page)
}

// ListEntitiesWithOffset retrieves entities with filtering and offset pagination.
func (s *Service) ListEntitiesWithOffset(ctx context.Context, filter *ListEntitiesFilter, page *OffsetPage) (*OffsetPagedResult[*Entity], error) {
	return s.entityRepo.ListWithOffset(ctx, filter, page)
}

// CountEntitiesBySchemaStatus counts entities per schema and status in one query.
func (s *Service) CountEntitiesBySchemaStatus(ctx context.Context) ([]SchemaStatusCount, error) {
	return s.entityRepo.CountBySchemaStatus(ctx)
}

// CountEntitiesByParent returns the limit parents with the most children, with their counts.
func (s *Service) CountEntitiesByParent(ctx context.Context, limit int) ([]ParentCount, error) {
	return s.entityRepo.CountByParent(ctx, limit)
}

// CountEntityChildren returns the direct child count of each of parentIDs (absent = none).
func (s *Service) CountEntityChildren(ctx context.Context, parentIDs []uuid.UUID) (map[uuid.UUID]int, error) {
	return s.entityRepo.CountChildren(ctx, parentIDs)
}

// --- Version Operations ---

// ListVersions retrieves version history for an entity.
func (s *Service) ListVersions(ctx context.Context, entityID uuid.UUID, limit int) ([]*EntityVersion, error) {
	// Verify entity exists
	if _, err := s.entityRepo.GetByID(ctx, entityID); err != nil {
		return nil, err
	}

	return s.entityRepo.ListVersions(ctx, entityID, limit)
}

// ListVersionsPage returns one page of an entity's stored versions, newest
// first, without their attributes.
func (s *Service) ListVersionsPage(ctx context.Context, entityID uuid.UUID, page OffsetPage) (*OffsetPagedResult[*EntityVersion], error) {
	if _, err := s.entityRepo.GetByID(ctx, entityID); err != nil {
		return nil, err
	}
	p, l := max(page.Page, 1), min(max(page.Limit, 1), 100)
	items, total, err := s.entityRepo.ListVersionsPage(ctx, entityID, (p-1)*l, l)
	if err != nil {
		return nil, err
	}
	return &OffsetPagedResult[*EntityVersion]{Items: items, Total: total, Page: p, Limit: l, TotalPages: (total + l - 1) / l}, nil
}

// GetVersion retrieves a specific version of an entity.
func (s *Service) GetVersion(ctx context.Context, entityID uuid.UUID, version int) (*EntityVersion, error) {
	return s.entityRepo.GetVersion(ctx, entityID, version)
}

// RestoreVersion restores an entity to a previous version.
func (s *Service) RestoreVersion(ctx context.Context, entityID uuid.UUID, userID *uuid.UUID, version int) (*Entity, error) {
	return s.RestoreVersionIf(ctx, entityID, userID, version, nil)
}

// RestoreOption adjusts one restore; callers without options get the default
// change summary.
type RestoreOption func(*restoreOptions)

type restoreOptions struct{ summaryTag string }

// RestoreSummaryTag prefixes the stored change summary, e.g.
// "[mcp:key] Restored from version 3".
func RestoreSummaryTag(tag string) RestoreOption {
	return func(o *restoreOptions) { o.summaryTag = tag }
}

// RestoreVersionIf restores version as a new version. The write is conditional
// on the version read here, so an edit stored in between is never overwritten
// (*VersionConflictError). A non-nil expected is the caller's own precondition
// on the current version and is checked first.
func (s *Service) RestoreVersionIf(ctx context.Context, entityID uuid.UUID, userID *uuid.UUID, version int, expected *int, opts ...RestoreOption) (*Entity, error) {
	var o restoreOptions
	for _, opt := range opts {
		opt(&o)
	}
	// Get the version to restore
	ver, err := s.entityRepo.GetVersion(ctx, entityID, version)
	if err != nil {
		return nil, err
	}

	// Get current entity for validation
	existing, err := s.entityRepo.GetByID(ctx, entityID)
	if err != nil {
		return nil, err
	}
	var plan ReviewPlan
	if live(existing.Status) && !IsReuseSchema(existing.Schema) {
		if plan, err = s.reviewPlan(ctx, existing, ReviewRestore); err != nil {
			return nil, err
		}
	}
	if err := authorizeReview(ctx, plan, authz.ActionEntityVersionRestore, existing.AuthzObject()); err != nil {
		return nil, noReviewInstead(ctx, existing, plan, err)
	}
	if askedDirectly(existing) {
		if err := askAgentPolicy(ctx, existing, agentpolicystate.ActionEdit); err != nil {
			return nil, err
		}
	}

	if expected != nil && *expected != existing.Version {
		return nil, &VersionConflictError{Current: existing.Version}
	}

	// Validate the old attributes still conform to the current schema
	if err := s.validator.ValidateAttributes(existing.Schema.Schema, ver.Attributes); err != nil {
		return nil, fmt.Errorf("cannot restore version %d: %w: %w", version, ErrRestoreInvalid, err)
	}

	restoredAttrs, err := normalizeDocRaw(docRestore, existing.Attributes, ver.Attributes, EligibleForPageDoc(existing.Schema))
	if err != nil {
		return nil, err
	}
	if s.beforeSave != nil {
		draft := &BeforeSaveInput{Operation: "restore", ID: &entityID, SchemaSlug: existing.Schema.Slug, Name: existing.Name, Slug: existing.Slug, Locale: existing.Locale, Attributes: restoredAttrs}
		attrs, err := s.runBeforeSave(ctx, draft, existing.Schema)
		if err != nil {
			return nil, err
		}
		restoredAttrs = attrs
	}

	changeSummary := fmt.Sprintf("Restored from version %d", version)
	if o.summaryTag != "" {
		changeSummary = o.summaryTag + " " + changeSummary
	}

	locked := lockedStatus(existing.Schema, restoredAttrs)
	if plan, err = s.settleLockedPlan(ctx, existing, locked, plan, authz.ActionEntityVersionRestore, false); err != nil {
		return nil, err
	}
	if err := refuseUnheld(ctx, existing, plan); err != nil {
		return nil, err
	}
	if plan.Held {
		c := heldChange(ReviewRestore, existing, existing.Status)
		if locked != nil {
			c.Status = *locked
		}
		c.Attributes = restoredAttrs
		return nil, s.sendForReview(ctx, c, plan)
	}

	// Update with the old attributes, only if nobody stored a version since
	// existing was read.
	readVersion := existing.Version
	entity, err := s.entityRepo.Update(ctx, entityID, userID, &UpdateEntityInput{
		Attributes:      &restoredAttrs,
		ChangeSummary:   &changeSummary,
		Status:          locked,
		TakeOwnership:   structuralAttrsChanged(existing.Schema, ver.Attributes, existing.Attributes),
		ExpectedVersion: &readVersion,
		RefuseLive:      draftOnly(ctx, existing, plan),
	})
	if err != nil {
		if errors.Is(err, ErrVersionConflict) {
			s.logger.Info("restore lost to a concurrent edit",
				slog.String("entity_id", entityID.String()),
				slog.Int("version", version),
			)
			return nil, err
		}
		s.logger.Error("failed to restore entity version",
			slog.String("entity_id", entityID.String()),
			slog.Int("version", version),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	entity.Schema = existing.Schema

	s.logger.Info("restored entity version",
		slog.String("entity_id", entityID.String()),
		slog.Int("restored_from", version),
		slog.Int("new_version", entity.Version),
	)

	s.emitSaved(ctx, existing, entity)

	return entity, nil
}

// ComputeDiff computes the differences between two versions.
func (s *Service) ComputeDiff(ctx context.Context, entityID uuid.UUID, fromVersion, toVersion int) ([]VersionDiff, error) {
	from, err := s.entityRepo.GetVersion(ctx, entityID, fromVersion)
	if err != nil {
		return nil, err
	}

	to, err := s.entityRepo.GetVersion(ctx, entityID, toVersion)
	if err != nil {
		return nil, err
	}

	return computeJSONDiff(from.Attributes, to.Attributes)
}

// computeJSONDiff computes differences between two JSON objects.
func computeJSONDiff(oldJSON, newJSON jsontext.Value) ([]VersionDiff, error) {
	var oldMap, newMap map[string]any

	if err := jsonx.Unmarshal(oldJSON, &oldMap, jsonx.StoredLoose); err != nil {
		return nil, fmt.Errorf("failed to parse old JSON: %w", err)
	}

	if err := jsonx.Unmarshal(newJSON, &newMap, jsonx.StoredLoose); err != nil {
		return nil, fmt.Errorf("failed to parse new JSON: %w", err)
	}

	var diffs []VersionDiff

	// Check for changed/removed fields
	for key, oldVal := range oldMap {
		if newVal, exists := newMap[key]; exists {
			if !jsonEqual(oldVal, newVal) {
				diffs = append(diffs, VersionDiff{
					Field:    key,
					OldValue: oldVal,
					NewValue: newVal,
				})
			}
		} else {
			diffs = append(diffs, VersionDiff{
				Field:    key,
				OldValue: oldVal,
				NewValue: nil,
			})
		}
	}

	// Check for added fields
	for key, newVal := range newMap {
		if _, exists := oldMap[key]; !exists {
			diffs = append(diffs, VersionDiff{
				Field:    key,
				OldValue: nil,
				NewValue: newVal,
			})
		}
	}

	return diffs, nil
}

// jsonEqual checks if two JSON values are equal.
func jsonEqual(a, b any) bool {
	aJSON, err := jsonx.MarshalPinned(a)
	if err != nil {
		return false
	}

	bJSON, err := jsonx.MarshalPinned(b)
	if err != nil {
		return false
	}

	return string(aJSON) == string(bJSON)
}

// ValidateEntityAttributes validates attributes against a schema without creating an entity.
func (s *Service) ValidateEntityAttributes(ctx context.Context, schemaID uuid.UUID, attributes jsontext.Value) *ValidationResult {
	schema, err := s.schemaRepo.GetByID(ctx, schemaID)
	if err != nil {
		return &ValidationResult{
			Valid: false,
			Errors: []ValidationError{{
				Path:    "",
				Message: fmt.Sprintf("schema not found: %v", err),
			}},
		}
	}

	return s.validator.ValidateWithDetails(schema.Schema, attributes)
}

// --- Slug Generation ---

var (
	slugRegex    = regexp.MustCompile(`[^a-z0-9-]+`)
	multiDash    = regexp.MustCompile(`-+`)
	slugTrimDash = regexp.MustCompile(`^-+|-+$`)
)

// generateSlug creates a URL-friendly slug from a name.
func generateSlug(name string) string {
	// Normalize unicode characters
	slug := norm.NFKD.String(name)

	// Convert to lowercase
	slug = strings.ToLower(slug)

	// Remove accents/diacritics
	slug = removeAccents(slug)

	// Replace non-alphanumeric characters with dashes
	slug = slugRegex.ReplaceAllString(slug, "-")

	// Collapse multiple dashes
	slug = multiDash.ReplaceAllString(slug, "-")

	// Trim leading/trailing dashes
	slug = slugTrimDash.ReplaceAllString(slug, "")

	// Truncate to reasonable length
	if len(slug) > 100 {
		slug = slug[:100]
		// Ensure we don't cut in the middle of a word
		if lastDash := strings.LastIndex(slug, "-"); lastDash > 50 {
			slug = slug[:lastDash]
		}
	}

	return slug
}

// normalizeSlug cleans up a user-provided slug.
func normalizeSlug(slug string) string {
	slug = strings.ToLower(strings.TrimSpace(slug))
	slug = slugRegex.ReplaceAllString(slug, "-")
	slug = multiDash.ReplaceAllString(slug, "-")
	slug = slugTrimDash.ReplaceAllString(slug, "")
	return slug
}

// removeAccents removes diacritics from a string.
func removeAccents(s string) string {
	var result strings.Builder
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) {
			continue // Skip combining marks
		}
		result.WriteRune(r)
	}
	return result.String()
}

// personChanged keeps the author mirror of a person entity in step after it
// was created or saved. The save itself succeeded, so a failure is logged.
func (s *Service) personChanged(ctx context.Context, e *Entity) {
	if s.bylines == nil || e.Schema == nil || e.Schema.Slug != personSchemaSlug {
		return
	}
	if err := s.bylines.PersonChanged(ctx, e.ID); err != nil {
		s.logger.Error("failed to sync the author mirror of a person",
			slog.String("entity_id", e.ID.String()), slog.String("error", err.Error()))
	}
}

// SetUnpublishStore installs the store behind SetUnpublish and friends; nil
// disables scheduled unpublish.
func (s *Service) SetUnpublishStore(st *UnpublishStore) { s.unpublish = st }

// UnpublishStore returns the store, or nil when none is installed.
func (s *Service) UnpublishStore() *UnpublishStore { return s.unpublish }

// SetUnpublish schedules the entity to leave the site at at, optionally
// leaving a redirect to target behind.
func (s *Service) SetUnpublish(ctx context.Context, id uuid.UUID, at time.Time, target string) error {
	if s.unpublish == nil {
		return errors.New("scheduled unpublish is not available")
	}
	if err := s.authorizeStored(ctx, id, authz.ActionEntityUnpublish); err != nil {
		return err
	}
	return s.unpublish.Set(ctx, id, at, target)
}

// ClearUnpublish removes a pending scheduled unpublish.
func (s *Service) ClearUnpublish(ctx context.Context, id uuid.UUID) error {
	if s.unpublish == nil {
		return nil
	}
	if err := s.authorizeStored(ctx, id, authz.ActionEntityUnpublish); err != nil {
		return err
	}
	return s.unpublish.Clear(ctx, id)
}

// UnpublishFor returns the pending scheduled unpublish, or nil.
func (s *Service) UnpublishFor(ctx context.Context, id uuid.UUID) (*Unpublish, error) {
	if s.unpublish == nil {
		return nil, nil
	}
	return s.unpublish.Get(ctx, id)
}

// UnpublishMap returns the pending scheduled unpublishes of ids.
func (s *Service) UnpublishMap(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Unpublish, error) {
	if s.unpublish == nil {
		return map[uuid.UUID]Unpublish{}, nil
	}
	return s.unpublish.Map(ctx, ids)
}
