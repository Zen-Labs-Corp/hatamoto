package mcpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	hmauth "hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/taxonomy"
)

const (
	readScope  = hmauth.ScopeReadEntities
	writeScope = hmauth.ScopeWriteEntities
	maxListLen = 100
)

type entitySummary struct {
	ID          uuid.UUID  `json:"id"`
	Schema      string     `json:"schema"`
	Name        string     `json:"name"`
	Slug        string     `json:"slug"`
	Locale      string     `json:"locale"`
	Status      string     `json:"status"`
	URL         string     `json:"url,omitempty"`
	UpdatedAt   time.Time  `json:"updated_at"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	// BylinePersonID / BylineOrg are who the entity credits (see entities_update).
	BylinePersonID *uuid.UUID `json:"byline_person_id,omitempty"`
	BylineOrg      bool       `json:"byline_org,omitzero"`
}

// pendingReview is the tool result of a change the review gate staged instead
// of writing: not an error, the change goes live when a reviewer approves it.
func pendingReview(id uuid.UUID, err error) (object, bool) {
	var sent *entity.SentForReviewError
	if !errors.As(err, &sent) {
		return nil, false
	}
	return object{"id": id, "status": "pending_review", "changeset_id": sent.ChangesetID,
		"message": "Sent for review. It goes live when a reviewer approves it."}, true
}

func (s *Server) summary(ctx context.Context, e *entity.Entity, withURL bool) entitySummary {
	sum := entitySummary{ID: e.ID, Name: e.Name, Slug: e.Slug, Locale: e.Locale, Status: string(e.Status), UpdatedAt: e.UpdatedAt, PublishedAt: e.PublishedAt,
		BylinePersonID: e.BylinePersonID, BylineOrg: e.BylineOrg}
	if e.Schema != nil {
		sum.Schema = e.Schema.Slug
	}
	if withURL && e.Status == entity.StatusPublished {
		sum.URL = s.d.PageURL(ctx, e)
	}
	return sum
}

func (s *Server) schemaIDBySlug(ctx context.Context, slug string) (uuid.UUID, error) {
	sc, err := s.d.Entities.GetSchemaBySlug(ctx, slug)
	if err != nil {
		return uuid.Nil, err
	}
	return sc.ID, nil
}

// object is a JSON object argument. A map (not RawMessage) so the generated
// input schema says "object".
type object = map[string]any

func rawObject(o object) jsontext.Value {
	b, _ := jsonx.Marshal(o)
	return b
}

func clampLimit(n, def int) int {
	if n < 1 {
		return def
	}
	return min(n, maxListLen)
}

func (s *Server) registerContent() {
	type listIn struct {
		Schema string `json:"schema,omitempty" jsonschema:"schema slug to filter by"`
		Status string `json:"status,omitempty" jsonschema:"draft, scheduled, published or archived"`
		Search string `json:"search,omitempty" jsonschema:"substring of the name"`
		Page   int    `json:"page,omitempty" jsonschema:"1-based page (default 1)"`
		Limit  int    `json:"limit,omitempty" jsonschema:"page size (default 20, max 100)"`
	}
	register(s, toolSpec{name: "entities_list", description: "List entities (pages, posts, ...), newest first, drafts included.", scope: readScope, action: authz.ActionEntityRead, idempotent: true},
		func(ctx context.Context, _ *hmauth.APIKey, in listIn) (any, error) {
			f := &entity.ListEntitiesFilter{Search: in.Search}
			if in.Schema != "" {
				id, err := s.schemaIDBySlug(ctx, in.Schema)
				if err != nil {
					return nil, err
				}
				f.SchemaID = &id
			}
			if in.Status != "" {
				st, err := entity.ParseStatus(in.Status)
				if err != nil {
					return nil, err
				}
				f.Status = &st
			}
			res, err := s.d.Entities.ListEntitiesWithOffset(ctx, f, &entity.OffsetPage{Page: max(in.Page, 1), Limit: clampLimit(in.Limit, 20)})
			if err != nil {
				return nil, err
			}
			items := make([]entitySummary, len(res.Items))
			for i, e := range res.Items {
				items[i] = s.summary(ctx, e, false)
			}
			return object{"items": items, "total": res.Total, "page": res.Page, "total_pages": res.TotalPages}, nil
		})

	type idIn struct {
		ID string `json:"id" jsonschema:"entity id (UUID)"`
	}
	register(s, toolSpec{name: "entities_get", description: "Get one entity with its attributes.", scope: readScope, action: authz.ActionEntityRead, idempotent: true},
		func(ctx context.Context, _ *hmauth.APIKey, in idIn) (any, error) {
			id, err := parseID("id", in.ID)
			if err != nil {
				return nil, err
			}
			e, err := s.d.Entities.GetEntity(ctx, id)
			if err != nil {
				return nil, err
			}
			out := object{"entity": e}
			if e.Status == entity.StatusPublished {
				out["url"] = s.d.PageURL(ctx, e)
			}
			return out, nil
		})

	type searchIn struct {
		Query string `json:"query" jsonschema:"websearch-style query over published content"`
		Page  int    `json:"page,omitempty"`
		Limit int    `json:"limit,omitempty" jsonschema:"page size (default 10, max 100)"`
	}
	register(s, toolSpec{name: "search", description: "Full-text search over published content, best match first (what the site's /search shows).", scope: readScope, action: authz.ActionEntityRead, idempotent: true},
		func(ctx context.Context, _ *hmauth.APIKey, in searchIn) (any, error) {
			q := strings.TrimSpace(in.Query)
			if q == "" {
				return nil, userErr("query is required")
			}
			items, total, err := s.d.PublicEntities.ListPublishedFiltered(ctx, entity.ListFilter{Search: q}, max(in.Page, 1), clampLimit(in.Limit, 10))
			if err != nil {
				return nil, err
			}
			out := make([]entitySummary, len(items))
			for i, e := range items {
				out[i] = s.summary(ctx, e, true)
			}
			return object{"items": out, "total": total}, nil
		})

	type createIn struct {
		Schema     string `json:"schema" jsonschema:"schema slug (see schemas_list)"`
		Name       string `json:"name"`
		Slug       string `json:"slug,omitempty" jsonschema:"derived from the name when empty"`
		Locale     string `json:"locale,omitempty" jsonschema:"BCP 47 language tag such as en or fr; the site language when empty, or all languages (und) for a type shared across languages on a multi-language site"`
		Attributes object `json:"attributes,omitempty" jsonschema:"content fields as the schema defines them (see schemas_get)"`
	}
	register(s, toolSpec{name: "entities_create", description: "Create a DRAFT entity (optionally with a locale, which is the site language when empty, or all languages (und) for a type shared across languages on a multi-language site; a slug is unique per schema and locale). Nothing is public until entities_publish. HTML in rich-text fields is sanitised.", scope: writeScope, action: authz.ActionEntityCreate, write: true},
		func(ctx context.Context, key *hmauth.APIKey, in createIn) (any, error) {
			if strings.TrimSpace(in.Name) == "" {
				return nil, userErr("name is required")
			}
			sc, err := s.d.Entities.GetSchemaBySlug(ctx, in.Schema)
			if err != nil {
				return nil, err
			}
			if err := s.checkPageDocRules(ctx, nil, entity.ReuseRole(sc), in.Attributes); err != nil {
				return nil, err
			}
			e, err := s.d.Entities.CreateEntity(ctx, key.CreatedBy, &entity.CreateEntityInput{
				SchemaID: sc.ID, Name: in.Name, Slug: in.Slug, Locale: in.Locale, Attributes: rawObject(in.Attributes)})
			if err != nil {
				return nil, err
			}
			return s.summary(ctx, e, false), nil
		})

	register(s, toolSpec{name: "entities_duplicate", description: "Copy a page or post into a new DRAFT in the same language and under the same parent, named \"Copy of <name>\" with the slug \"<slug>-copy\" (\"-copy-2\" when taken). Content, SEO fields (not the canonical address), image, byline, metadata and terms are copied; never the status, dates or translation group. People and reusable blocks cannot be duplicated. Nothing is public until entities_publish.", scope: writeScope, action: authz.ActionEntityDuplicate, write: true},
		func(ctx context.Context, key *hmauth.APIKey, in idIn) (any, error) {
			if s.d.Duplicator == nil {
				return nil, userErr("duplicating entities is not available on this site")
			}
			id, err := parseID("id", in.ID)
			if err != nil {
				return nil, err
			}
			var actor uuid.UUID
			if key.CreatedBy != nil {
				actor = *key.CreatedBy
			}
			e, err := s.d.Duplicator.Duplicate(ctx, actor, id)
			if err != nil {
				return nil, err
			}
			return s.summary(ctx, e, false), nil
		})

	type reorderIn struct {
		ID          string  `json:"id" jsonschema:"entity id (UUID)"`
		Position    int     `json:"position" jsonschema:"1-based place among the siblings (same type, parent and language); 0 or less means last"`
		ParentID    *string `json:"parent_id,omitempty" jsonschema:"move under this parent first (nesting types only); the entity lands last, then at position"`
		ClearParent bool    `json:"clear_parent,omitempty" jsonschema:"make the entity a top-level one"`
	}
	register(s, toolSpec{name: "entities_reorder", description: "Set where a page or post sits among its siblings (same type, parent and language), optionally under another parent. A pure reorder is not an edit: no version is stored, updated_at stays and a plugin's entity stays the plugin's. Moving to another parent changes the address (the old one redirects) and counts as an edit. Loops show this order with order \"manual\".", scope: writeScope, action: authz.ActionEntityReorder, write: true},
		func(ctx context.Context, key *hmauth.APIKey, in reorderIn) (any, error) {
			id, err := parseID("id", in.ID)
			if err != nil {
				return nil, err
			}
			mv := entity.MoveInput{ClearParent: in.ClearParent, Position: in.Position}
			if in.ParentID != nil {
				pid, err := parseID("parent_id", *in.ParentID)
				if err != nil {
					return nil, err
				}
				mv.ParentID = &pid
			}
			res, err := s.d.Entities.MoveEntity(ctx, id, key.CreatedBy, mv)
			if err != nil {
				return nil, err
			}
			if res.Entity.TookOwnership {
				s.d.Audit.Record(ctx, AuditEntry{KeyID: key.ID, KeyName: key.Name, Tool: "entities_take_over", Args: auditArgs(map[string]string{"id": in.ID})})
			}
			return s.summary(ctx, res.Entity, false), nil
		})

	type updateIn struct {
		ID            string `json:"id"`
		Name          string `json:"name,omitempty"`
		Slug          string `json:"slug,omitempty"`
		Locale        string `json:"locale,omitempty" jsonschema:"BCP 47 language tag; omit to keep the stored locale"`
		Attributes    object `json:"attributes,omitempty" jsonschema:"replaces all attributes (send the whole object), unless merge is true"`
		Merge         bool   `json:"merge,omitempty" jsonschema:"true: merge attributes into the stored ones (JSON merge patch, RFC 7396): only the keys sent change, null removes a key, nested objects merge, arrays replace whole"`
		ChangeSummary string `json:"change_summary,omitempty"`
		Version       *int   `json:"version,omitempty" jsonschema:"the entity's version from entities_get; when set, a stale version is refused and nothing is stored"`
		// The byline: a person entity (schema "person") or the site organisation.
		BylinePersonID *string `json:"byline_person_id,omitempty" jsonschema:"id of a person entity to credit as the author"`
		BylineOrg      *bool   `json:"byline_org,omitempty" jsonschema:"true credits the site organisation instead of a person; false clears it"`
		ClearByline    bool    `json:"clear_byline,omitempty" jsonschema:"remove the person and organisation byline"`
		DryRun         bool    `json:"dry_run,omitempty" jsonschema:"true: run every check and return {dry_run, version, changes, errors} without storing anything; send version back to apply exactly that diff"`
	}
	register(s, toolSpec{name: "entities_update", description: "Update an entity's name, slug, locale, attributes and/or byline (a new version is stored). Attributes replace the stored ones (send the whole object); with merge: true only the keys sent change and null removes a key. Send version to avoid losing a concurrent edit. The byline is byline_person_id (a person entity id), byline_org (true: the site organisation) or clear_byline; omit all three to leave it alone. On a credited entity attributes.author and author_name are overwritten with the credited name; change the author only with these fields. dry_run: true runs the same checks (merge included) and returns the attribute changes (path, before, after), the version and any errors, storing nothing. A slug or locale that clashes with another entity is only caught by the real write, so a dry run can answer with no errors and the real call then conflict.", scope: writeScope, action: authz.ActionEntityUpdate, write: true, destructive: true},
		func(ctx context.Context, key *hmauth.APIKey, in updateIn) (any, error) {
			id, err := parseID("id", in.ID)
			if err != nil {
				return nil, err
			}
			up := &entity.UpdateEntityInput{}
			if in.Name != "" {
				up.Name = &in.Name
			}
			if in.Slug != "" {
				up.Slug = &in.Slug
			}
			if in.Locale != "" {
				up.Locale = &in.Locale
			}
			if in.Attributes != nil {
				raw := jsontext.Value(rawObject(in.Attributes))
				up.Attributes = &raw
				up.MergeAttributes = in.Merge
				stored, err := s.store().GetEntity(ctx, id)
				if err != nil {
					return nil, err
				}
				attrs := in.Attributes
				if in.Merge {
					// The rules judge the attributes that will be stored, not the fragment.
					merged, err := entity.MergePatch(stored.Attributes, raw)
					if err != nil {
						return nil, err
					}
					attrs = object{}
					if err := jsonx.Unmarshal(merged, &attrs); err != nil {
						return nil, err
					}
				}
				if err := s.checkPageDocRules(ctx, stored, entity.EntityRole(ctx, s.store(), stored), attrs); err != nil {
					return nil, err
				}
			}
			switch {
			case in.ClearByline:
				up.ClearAuthor = true // clears the person, the organisation and the rollback mirror
			default:
				if in.BylinePersonID != nil {
					pid, err := parseID("byline_person_id", *in.BylinePersonID)
					if err != nil {
						return nil, err
					}
					up.BylinePersonID = &pid
				}
				up.BylineOrg = in.BylineOrg
			}
			summary := "[mcp:" + key.Name + "]"
			if in.ChangeSummary != "" {
				summary += " " + in.ChangeSummary
			}
			up.ChangeSummary = &summary
			up.ExpectedVersion = in.Version
			if in.DryRun {
				p, err := s.d.Entities.DryRunUpdate(ctx, id, key.CreatedBy, up)
				var vc *entity.VersionConflictError
				if errors.As(err, &vc) && in.Version != nil {
					return nil, codedErr(codeConflict, "stale version %d; current version is %d (re-read with entities_get)", *in.Version, vc.Current)
				}
				if err != nil {
					return nil, err
				}
				return p, nil
			}
			e, err := s.d.Entities.UpdateEntity(ctx, id, key.CreatedBy, up)
			if res, ok := pendingReview(id, err); ok {
				return res, nil
			}
			var vc *entity.VersionConflictError
			if errors.As(err, &vc) && in.Version != nil {
				return nil, codedErr(codeConflict, "stale version %d; current version is %d (re-read with entities_get)", *in.Version, vc.Current)
			}
			if err != nil {
				return nil, err
			}
			if e.TookOwnership {
				// The call's own audit row carries the arguments; this one says
				// the plugin lost the entity.
				s.d.Audit.Record(ctx, AuditEntry{KeyID: key.ID, KeyName: key.Name, Tool: "entities_take_over", Args: auditArgs(map[string]string{"id": in.ID})})
			}
			return s.summary(ctx, e, true), nil
		})

	type statusIn struct {
		ID      string `json:"id"`
		Version *int   `json:"version,omitempty" jsonschema:"the entity's version from entities_get; when set, a stale version is refused"`
	}
	setStatus := func(name, desc string, to entity.EntityStatus) {
		action := authz.ActionEntityUnpublish
		if to == entity.StatusPublished {
			action = authz.ActionEntityPublish
		}
		register(s, toolSpec{name: name, description: desc, scope: writeScope, action: action, write: true, idempotent: true, destructive: to != entity.StatusPublished},
			func(ctx context.Context, key *hmauth.APIKey, in statusIn) (any, error) {
				id, err := parseID("id", in.ID)
				if err != nil {
					return nil, err
				}
				e, err := s.d.Entities.UpdateEntityStatusIf(ctx, id, key.CreatedBy, to, in.Version)
				if res, ok := pendingReview(id, err); ok {
					return res, nil
				}
				var vc *entity.VersionConflictError
				if errors.As(err, &vc) && in.Version != nil {
					return nil, codedErr(codeConflict, "stale version %d; current version is %d (re-read with entities_get)", *in.Version, vc.Current)
				}
				if err != nil {
					return nil, err
				}
				if e.Schema == nil {
					if full, gerr := s.d.Entities.GetEntity(ctx, id); gerr == nil {
						e = full
					}
				}
				return s.summary(ctx, e, true), nil
			})
	}
	setStatus("entities_publish", "Publish an entity: it becomes public at its URL, in the sitemap and in llms.txt. Optional version (from entities_get): a stale one is refused with 'conflict: ... current version is N'; re-read and retry.", entity.StatusPublished)
	setStatus("entities_unpublish", "Take an entity off the site (back to draft). Optional version (from entities_get): a stale one is refused with 'conflict: ... current version is N'; re-read and retry.", entity.StatusDraft)

	// Schemas.
	register(s, toolSpec{name: "schemas_list", description: "List the content types (schemas).", scope: readScope, action: authz.ActionSchemaRead, idempotent: true},
		func(ctx context.Context, _ *hmauth.APIKey, _ struct{}) (any, error) {
			list, err := s.d.Entities.ListSchemas(ctx)
			if err != nil {
				return nil, err
			}
			type row struct {
				ID          uuid.UUID `json:"id"`
				Slug        string    `json:"slug"`
				Name        string    `json:"name"`
				Description *string   `json:"description,omitempty"`
				Builtin     bool      `json:"is_builtin"`
			}
			out := make([]row, len(list))
			for i, sc := range list {
				out[i] = row{sc.ID, sc.Slug, sc.Name, sc.Description, sc.IsBuiltin}
			}
			return object{"schemas": out}, nil
		})
	type schemaIn struct {
		Slug string `json:"slug" jsonschema:"schema slug"`
	}
	register(s, toolSpec{name: "schemas_get", description: "Get a schema: its JSON Schema (the attributes an entity takes) and URL settings.", scope: readScope, action: authz.ActionSchemaRead, idempotent: true},
		func(ctx context.Context, _ *hmauth.APIKey, in schemaIn) (any, error) {
			return s.d.Entities.GetSchemaBySlug(ctx, in.Slug)
		})

	s.registerMedia()
	s.registerTerms()
	s.registerMenus()
	s.registerRedirects()
	s.registerVersions()
}

func (s *Server) registerMedia() {
	type uploadIn struct {
		Filename   string `json:"filename" jsonschema:"original file name; the extension must match the content (jpg, png, gif, webp, svg, pdf, mp4, webm; an svg is cleaned of script and remote references)"`
		DataBase64 string `json:"data_base64" jsonschema:"file content, standard base64"`
		AltText    string `json:"alt_text,omitempty"`
		Caption    string `json:"caption,omitempty"`
		Folder     string `json:"folder,omitempty" jsonschema:"one-level folder name (letters, digits, spaces, - and _; up to 60 characters); omit for none"`
	}
	register(s, toolSpec{name: "media_upload", description: "Upload a file to the media library. The type is sniffed from the bytes (not the name) and must be allowed; over MCP the size is capped at the general media limit for every type (larger audio or video: use the admin or the REST API).", scope: hmauth.ScopeWriteMedia, action: authz.ActionMediaUpload, write: true},
		func(ctx context.Context, key *hmauth.APIKey, in uploadIn) (any, error) {
			limitMB := s.d.Media.Limits(ctx).MaxSizeMB // the effective limit, not the host ceiling
			maxBytes := int64(limitMB) * 1024 * 1024
			// Check the encoded length first so an oversized payload is never decoded.
			if int64(len(in.DataBase64)) > maxBytes/3*4+8 {
				return nil, userErr("file too large (limit %d MB over MCP; upload larger audio or video in the admin or through the REST API)", limitMB)
			}
			data, err := base64.StdEncoding.DecodeString(in.DataBase64)
			if err != nil {
				return nil, userErr("data_base64 is not valid standard base64")
			}
			if int64(len(data)) > maxBytes {
				return nil, userErr("file too large (limit %d MB over MCP; upload larger audio or video in the admin or through the REST API)", limitMB)
			}
			name := filepath.Base(strings.ReplaceAll(in.Filename, `\`, "/"))
			if name == "." || name == "/" || name == "" {
				return nil, userErr("filename is required")
			}
			if _, err := media.NormalizeFolder(in.Folder); err != nil {
				return nil, err // before the upload, so a bad name leaves no file behind
			}
			// Straight into the folder, so a private folder's file is never
			// written to public storage first.
			folder := in.Folder
			if folder == "" {
				folder = media.RootFolder
			}
			m, err := s.d.Media.UploadInFolder(ctx, key.CreatedBy, bytes.NewReader(data), name, folder, int64(len(data)))
			if err != nil {
				return nil, err
			}
			if in.AltText != "" || in.Caption != "" {
				up := &mediaUpdate{}
				if in.AltText != "" {
					up.AltText = &in.AltText
				}
				if in.Caption != "" {
					up.Caption = &in.Caption
				}
				if m2, uerr := s.d.Media.Update(ctx, m.ID, up); uerr == nil {
					m = m2
				}
			}
			return m, nil
		})
}

func (s *Server) registerTerms() {
	type listIn struct {
		Kind    string `json:"kind,omitempty" jsonschema:"tag or category"`
		Search  string `json:"search,omitempty"`
		Page    int    `json:"page,omitempty"`
		PerPage int    `json:"per_page,omitempty"`
	}
	register(s, toolSpec{name: "terms_list", description: "List tags and categories with how many entities use each.", scope: readScope, action: authz.ActionTermRead, idempotent: true},
		func(ctx context.Context, _ *hmauth.APIKey, in listIn) (any, error) {
			return s.d.Taxonomy.ListTerms(ctx, in.Kind, in.Search, max(in.Page, 1), clampLimit(in.PerPage, 50))
		})
	type createIn struct {
		Kind string `json:"kind" jsonschema:"tag or category"`
		Name string `json:"name"`
		Slug string `json:"slug,omitempty"`
	}
	register(s, toolSpec{name: "terms_create", description: "Create a tag or category.", scope: hmauth.ScopeWriteTerms, action: authz.ActionTermManage, write: true},
		func(ctx context.Context, _ *hmauth.APIKey, in createIn) (any, error) {
			t, err := s.d.Taxonomy.CreateTerm(ctx, taxonomy.CreateTermInput{Kind: in.Kind, Name: in.Name, Slug: in.Slug})
			if err != nil {
				return nil, termError(err)
			}
			s.d.Changed(ctx)
			return t, nil
		})

	type termReorderIn struct {
		ID          string  `json:"id" jsonschema:"term id (UUID)"`
		Position    int     `json:"position" jsonschema:"1-based place among the terms of the same kind and parent; 0 or less means last"`
		ParentID    *string `json:"parent_id,omitempty" jsonschema:"move under this parent term (same kind)"`
		ClearParent bool    `json:"clear_parent,omitempty" jsonschema:"make the term a top-level one"`
	}
	register(s, toolSpec{name: "terms_reorder", description: "Set where a tag or category sits among the terms of its kind and parent, optionally under another parent term. Lists that ask for the manual order show it.", scope: hmauth.ScopeWriteTerms, action: authz.ActionTermManage, write: true},
		func(ctx context.Context, _ *hmauth.APIKey, in termReorderIn) (any, error) {
			id, err := parseID("id", in.ID)
			if err != nil {
				return nil, err
			}
			mv := taxonomy.MoveInput{ClearParent: in.ClearParent, Position: in.Position}
			if in.ParentID != nil {
				pid, err := parseID("parent_id", *in.ParentID)
				if err != nil {
					return nil, err
				}
				mv.ParentID = &pid
			}
			res, err := s.d.Taxonomy.MoveTerm(ctx, id, mv)
			if err != nil {
				return nil, termError(err)
			}
			s.d.Changed(ctx)
			return res.Term, nil
		})
}

// termError maps the taxonomy service's validation codes to readable text.
func termError(err error) error {
	switch err.Error() {
	case "invalid_kind":
		return userErr("kind must be tag or category")
	case "invalid_name":
		return userErr("name is required (at most %d characters)", taxonomy.MaxNameLen)
	case "invalid_slug":
		return userErr("slug may only hold lowercase letters, digits and hyphens")
	}
	return err
}

type menuItemIn struct {
	Key          string `json:"key,omitempty" jsonschema:"optional id for the item, needed only when another item names it in parent_key"`
	ParentKey    string `json:"parent_key,omitempty" jsonschema:"key of a parent listed EARLIER in items"`
	Label        string `json:"label"`
	LinkType     string `json:"link_type" jsonschema:"entity, external, archive, custom or none (plain text, no link)"`
	EntityID     string `json:"entity_id,omitempty" jsonschema:"for link_type entity; an item without a target renders as plain text"`
	URL          string `json:"url,omitempty" jsonschema:"for external and custom links"`
	SchemaSlug   string `json:"schema_slug,omitempty" jsonschema:"for archive links"`
	OpenInNewTab bool   `json:"open_in_new_tab,omitzero"`
	CSSClasses   string `json:"css_classes,omitempty" jsonschema:"space separated CSS classes for the item, at most 10"`
	// Attrs holds preset ids the theme declares (style, color, badge, icon),
	// show_on (all, desktop or mobile) and the HTML id, title, aria_label and rel.
	Attrs *menu.MenuItemAttrs `json:"attrs,omitempty"`
}

// menuUpdateOut is the menus_update result: the menu fields stay at the top
// level (embedding keeps the JSON flat) plus warnings, always present.
type menuUpdateOut struct {
	*menu.Menu
	Warnings []string `json:"warnings"`
}

func (s *Server) registerMenus() {
	register(s, toolSpec{name: "menus_list", description: "List the menus (header, footer, ...).", scope: readScope, action: authz.ActionMenuRead, idempotent: true},
		func(ctx context.Context, _ *hmauth.APIKey, _ struct{}) (any, error) {
			ms, err := s.d.Menus.ListMenus(ctx)
			return object{"menus": ms}, err
		})
	type getIn struct {
		ID       string `json:"id,omitempty"`
		Slug     string `json:"slug,omitempty"`
		Location string `json:"location,omitempty" jsonschema:"header, footer or sidebar"`
	}
	register(s, toolSpec{name: "menus_get", description: "Get a menu with its nested items; give one of id, slug or location.", scope: readScope, action: authz.ActionMenuRead, idempotent: true},
		func(ctx context.Context, _ *hmauth.APIKey, in getIn) (any, error) {
			m, err := s.findMenu(ctx, in.ID, in.Slug, in.Location)
			if err != nil {
				return nil, err
			}
			return s.d.Menus.GetMenuWithItems(ctx, m.ID)
		})
	type updateIn struct {
		ID       string       `json:"id"`
		Name     string       `json:"name,omitempty"`
		Location string       `json:"location,omitempty"`
		Items    []menuItemIn `json:"items,omitempty" jsonschema:"when present REPLACES every item; array order is the display order"`
	}
	register(s, toolSpec{name: "menus_update", description: "Rename a menu, move it to a location and/or replace its items. Items are checked before anything is changed.", scope: hmauth.ScopeWriteMenus, action: authz.ActionMenuManage, write: true, destructive: true, idempotent: true},
		func(ctx context.Context, _ *hmauth.APIKey, in updateIn) (any, error) {
			id, err := parseID("id", in.ID)
			if err != nil {
				return nil, err
			}
			plan, warnings, err := planMenuItems(in.Items)
			if err != nil {
				return nil, err
			}
			up := &menu.UpdateMenuInput{}
			if in.Name != "" {
				up.Name = &in.Name
			}
			if in.Location != "" {
				up.Location = &in.Location
			}
			m, err := s.d.Menus.ReplaceMenu(ctx, id, up, plan)
			if err != nil {
				return nil, err
			}
			s.d.Changed(ctx)
			return menuUpdateOut{Menu: m, Warnings: warnings}, nil
		})
}

func (s *Server) findMenu(ctx context.Context, id, slug, location string) (*menu.Menu, error) {
	switch {
	case id != "":
		u, err := parseID("id", id)
		if err != nil {
			return nil, err
		}
		return s.d.Menus.GetMenu(ctx, u)
	case slug != "":
		return s.d.Menus.GetMenuBySlug(ctx, slug)
	case location != "":
		return s.d.Menus.GetMenuByLocation(ctx, location)
	}
	return nil, userErr("give one of id, slug or location")
}

// planMenuItems validates the whole list before the menu is touched. A nil
// list stays nil (items are left alone). The warnings name items that are
// accepted but render as plain text because they have no target; the slice is
// never nil.
func planMenuItems(items []menuItemIn) ([]menu.ReplaceItem, []string, error) {
	warnings := []string{}
	if items == nil {
		return nil, warnings, nil
	}
	index := map[string]int{}
	out := make([]menu.ReplaceItem, 0, len(items))
	for i, it := range items {
		p := menu.ReplaceItem{Label: it.Label, LinkType: it.LinkType, OpenInNewTab: it.OpenInNewTab, Parent: -1}
		if strings.TrimSpace(it.Label) == "" {
			return nil, nil, userErr("items[%d]: label is required", i)
		}
		if !menu.ValidLinkType(it.LinkType) {
			return nil, nil, userErr("items[%d]: link_type must be entity, external, archive, custom or none", i)
		}
		if it.EntityID != "" {
			id, err := parseID("items["+itoa(i)+"].entity_id", it.EntityID)
			if err != nil {
				return nil, nil, err
			}
			p.EntityID = &id
		}
		if it.LinkType == menu.LinkTypeExternal && it.URL == "" {
			return nil, nil, userErr("items[%d]: external links need url", i)
		}
		if menuItemMissingTarget(it) {
			warnings = append(warnings, fmt.Sprintf("items[%d] %q: no target, it renders as plain text", i, it.Label))
		}
		if it.Attrs != nil {
			if err := it.Attrs.Validate(); err != nil {
				return nil, nil, userErr("items[%d]: %v", i, err)
			}
			p.Attrs = it.Attrs.Normalize()
		}
		if it.CSSClasses != "" {
			classes, err := menu.ValidateCSSClasses(it.CSSClasses)
			if err != nil {
				return nil, nil, userErr("items[%d]: %v", i, err)
			}
			p.CSSClasses = &classes
		}
		if it.URL != "" {
			p.URL = &it.URL
		}
		if it.SchemaSlug != "" {
			p.SchemaSlug = &it.SchemaSlug
		}
		if it.ParentKey != "" {
			parent, ok := index[it.ParentKey]
			if !ok {
				return nil, nil, userErr("items[%d]: parent_key %q must be the key of an earlier item", i, it.ParentKey)
			}
			p.Parent = parent
		}
		if it.Key != "" {
			index[it.Key] = i
		}
		out = append(out, p)
	}
	return out, warnings, nil
}

// menuItemMissingTarget reports a link type that needs a target the item lacks.
// External links without a url are rejected earlier; "none" is never flagged.
func menuItemMissingTarget(it menuItemIn) bool {
	switch it.LinkType {
	case menu.LinkTypeEntity:
		return it.EntityID == ""
	case menu.LinkTypeArchive:
		return it.SchemaSlug == "" && it.URL == ""
	case menu.LinkTypeCustom:
		return it.URL == ""
	}
	return false
}

func (s *Server) registerRedirects() {
	type listIn struct {
		Search  string `json:"search,omitempty"`
		Page    int    `json:"page,omitempty"`
		PerPage int    `json:"per_page,omitempty"`
	}
	register(s, toolSpec{name: "redirects_list", description: "List redirect rules.", scope: readScope, action: authz.ActionRedirectRead, idempotent: true},
		func(ctx context.Context, _ *hmauth.APIKey, in listIn) (any, error) {
			items, total, err := s.d.Redirects.ListRedirects(ctx, redirect.RedirectListParams{Search: in.Search, Page: max(in.Page, 1), PerPage: clampLimit(in.PerPage, 50)})
			return object{"items": items, "total": total}, err
		})
	type createIn struct {
		SourcePath string `json:"source_path" jsonschema:"path on this site, e.g. /old-page; whole-segment * and a trailing ** are wildcards"`
		TargetURL  string `json:"target_url"`
		StatusCode int    `json:"status_code,omitempty" jsonschema:"301 (default), 302, 307 or 308"`
	}
	register(s, toolSpec{name: "redirects_create", description: "Create a redirect.", scope: hmauth.ScopeWriteRedirects, action: authz.ActionRedirectManage, write: true},
		func(ctx context.Context, _ *hmauth.APIKey, in createIn) (any, error) {
			if in.SourcePath == "" || in.TargetURL == "" {
				return nil, userErr("source_path and target_url are required")
			}
			if in.StatusCode == 0 {
				in.StatusCode = 301
			}
			rd, err := s.d.Redirects.CreateRedirect(ctx, &redirect.CreateRedirectInput{SourcePath: in.SourcePath, TargetURL: in.TargetURL, StatusCode: in.StatusCode})
			if err != nil {
				return nil, err
			}
			s.d.Changed(ctx)
			return rd, nil
		})
	type deleteIn struct {
		ID string `json:"id"`
	}
	register(s, toolSpec{name: "redirects_delete", description: "Delete a redirect.", scope: hmauth.ScopeWriteRedirects, action: authz.ActionRedirectManage, write: true, destructive: true, idempotent: true},
		func(ctx context.Context, _ *hmauth.APIKey, in deleteIn) (any, error) {
			id, err := parseID("id", in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.d.Redirects.DeleteRedirect(ctx, id); err != nil {
				return nil, err
			}
			s.d.Changed(ctx)
			return object{"deleted": id}, nil
		})
}

type mediaUpdate = media.UpdateMediaInput

func itoa(i int) string { return strconv.Itoa(i) }
