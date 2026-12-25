package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/person"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/seo"
)

// pageOutcome carries what the public page handlers used to write straight
// to the response (status, redirect, cache posture) so the same data path can
// feed both the JSON API and the Go renderer.
type pageOutcome struct {
	Status int
	// Redirect is set when a redirect rule matched before any entity lookup.
	Redirect *redirect.Redirect
	// NotFound is set when no entity matched (homepage: no content at all).
	NotFound bool
	// LDJSON is set instead of a page response when the caller asked for
	// Accept: application/ld+json.
	LDJSON map[string]interface{}
}

// pageError is a loader failure that maps to a specific JSON error response.
type pageError struct {
	status int
	msg    string
}

func (e *pageError) Error() string { return e.msg }

// Is lets errors.Is(err, database.ErrPoolBusy) see a pool-busy load failure
// built by loadFailure.
func (e *pageError) Is(target error) bool {
	return target == database.ErrPoolBusy && e.status == http.StatusServiceUnavailable
}

// loadFailure is the pageError for a failed load: a busy pool is a 503 (the
// site is warming up), anything else a 500.
func loadFailure(err error, msg string) *pageError {
	if errors.Is(err, database.ErrPoolBusy) {
		return &pageError{http.StatusServiceUnavailable, msg}
	}
	return &pageError{http.StatusInternalServerError, msg}
}

// loadPublicPage assembles the published entity page for slug. The request is
// consulted for scope (context), query flags, Accept, base URL and lead/bot
// metadata; nothing is written to a response.
func (s *Server) loadPublicPage(r *http.Request, slug string) (*PublicPageResponse, pageOutcome, error) {
	ctx := r.Context()

	// Check for redirect before entity lookup
	// Skip redirect check if skip_redirects=true query param is present
	skipRedirects := r.URL.Query().Get("skip_redirects") == "true"
	scope, scoped := publicScopeFrom(ctx)
	if scoped && scope.SkipRedirects {
		skipRedirects = true
	}
	if !skipRedirects {
		if rd := s.matchRedirect(ctx, "/"+slug); rd != nil {
			return nil, pageOutcome{Status: http.StatusOK, Redirect: rd}, nil
		}
	}

	publicRepo := entity.NewPostgresPublicRepository(s.db)
	var ent *entity.Entity
	var err error
	if staged := stagedByScope(ctx, scope, scoped); staged != nil {
		ent = staged // changeset preview only: a staged entity has no published row
	} else if scoped && scope.EntityID != uuid.Nil {
		if e := scope.Entity; e != nil && e.ID == scope.EntityID && stagedFrom(ctx) == nil {
			cp := *e // the loader rewrites Attributes: never alias the resolver's row
			ent = &cp
		} else {
			ent, err = publicRepo.GetPublishedByID(ctx, scope.EntityID)
		}
	} else if scoped {
		ent, err = publicRepo.GetPublishedBySlugAndSchemas(ctx, slug, scope.SchemaSlugs)
	} else {
		ent, err = publicRepo.GetPublishedBySlug(ctx, slug)
	}
	if err != nil {
		if errors.Is(err, entity.ErrEntityNotFound) {
			if s.redirectService != nil && !isPrefetch(r) && !contentsource.ReadOnly(ctx) {
				s.redirectService.Log404Async("/"+slug, r.Referer(), r.UserAgent())
			}
			return nil, pageOutcome{Status: http.StatusNotFound, NotFound: true}, nil
		}
		s.logLoadFailure("failed to get page", err)
		return nil, pageOutcome{Status: http.StatusInternalServerError},
			loadFailure(err, "failed to get page")
	}

	applyStagedEntity(ctx, ent)
	applyPreviewAttributes(ctx, ent.ID, &ent.Attributes)
	ent.Attributes = entity.DerivedAttributes(ent.Attributes)
	bl := s.bylinesOf(ctx, ent.ID) // once: the JSON-LD and the HTML view share it
	s.applyAuthorNameFrom(ctx, ent, bl)

	// Determine base URL
	baseURL := s.publicBaseURL(r)

	// FAQ blocks written in the blog editor (div.faq-item) become a FAQPage
	// next to the entity's own JSON-LD.
	faqItems := pageFAQItems(ent)

	// Canonical comes from the schema URL pattern.
	pageRepo := entity.NewPostgresPublicRepository(s.db)
	snap := s.urlSnapshot(ctx)
	loc := locateEntity(ctx, snap, pageRepo, ent)
	pagePath := snap.Public(loc.Path)

	outcome := pageOutcome{Status: http.StatusOK}

	// Content negotiation: if Accept: application/ld+json, return pure JSON-LD
	acceptHeader := r.Header.Get("Accept")
	if strings.Contains(acceptHeader, "application/ld+json") {
		jsonLD, _, err := buildPageJSONLD(ctx, ent, baseURL, pagePath, faqItems, bl)
		if err != nil {
			return nil, pageOutcome{Status: http.StatusInternalServerError},
				&pageError{http.StatusInternalServerError, "failed to generate JSON-LD"}
		}
		jsonLD = s.withCommentCount(ctx, ent, jsonLD)
		outcome.LDJSON = jsonLD
		return nil, outcome, nil
	}

	// Generate JSON-LD with FAQ enrichment
	jsonLD, noBreadcrumbLD, _ := buildPageJSONLD(ctx, ent, baseURL, pagePath, faqItems, bl)
	jsonLD = s.withCommentCount(ctx, ent, jsonLD)

	// Parse attributes for meta
	var attrs map[string]interface{}
	if err := jsonx.Unmarshal(ent.Attributes, &attrs, jsonx.StoredLoose); err != nil {
		attrs = make(map[string]interface{})
	}

	meta := entryPageMeta(ent, attrs, baseURL+pagePath)

	// Build breadcrumb.
	//
	// The section crumb (the schema's archive_path) is prepended when the
	// schema has one; the terminal crumb href uses the pattern-derived
	// canonical path so the emitted BreadcrumbList `item` URLs match what
	// the frontend actually routes -- the bug production surfaced was
	// terminal crumbs of shape https://.../<slug> that dropped the section
	// prefix and 404'd in Google's Rich Results Test.
	crumbCfg := seo.Breadcrumbs{}
	if set := s.seoSettings(ctx); set != nil {
		crumbCfg = set.Breadcrumbs
	}
	crumbIn := crumbInput{
		Home:      BreadcrumbItem{Href: snap.Public(snap.WithLocale(ent.Locale, "/"))},
		HomeLabel: localeRootLabel(snap.Locales(), ent.Locale),
		Entry:     BreadcrumbItem{Label: ent.Name, Href: pagePath},
		Cfg:       crumbCfg,
	}
	crumbIn.Title, _ = attrs["breadcrumb_title"].(string)
	if loc.ArchivePath != "" {
		crumbIn.Archive = &BreadcrumbItem{Label: loc.ArchiveName, Href: snap.Public(loc.ArchivePath)}
	}
	if crumbCfg.ShowTerm {
		pick, _ := attrs["primary_term"].(string)
		crumbIn.Term = primaryTerm(pick, s.crumbTerms(ctx, ent.ID))
	}
	breadcrumb := shapeCrumbs(crumbIn)

	response := PublicPageResponse{
		Entity:         ent,
		JSONLD:         jsonLD,
		Meta:           meta,
		Breadcrumb:     breadcrumb,
		NoBreadcrumbLD: noBreadcrumbLD,
		// The entry's own JSON-LD block: extra scripts for the HTML page,
		// never merged into the generated document.
		ExtraJSONLD: entity.CustomJSONLDDocs(ent.Attributes),
		bylines:     bl,
	}

	// Include editorial provenance if present
	if len(ent.Editorial) > 0 && string(ent.Editorial) != "{}" {
		response.Editorial = ent.Editorial
	}

	// ?include=segments support removed in Phase 6 along with the
	// segmentation pipeline. The query-string flag is silently ignored
	// so any stale client that still passes it gets the entity payload
	// without the dropped Segments field.

	response.AICrawlerComment = entity.GenerateAICrawlerComment(
		entity.AICommentSourceFromEntity(ent),
		s.tenantNameForComment(ctx),
		baseURL,
	)

	return &response, outcome, nil
}

// loadHomepage assembles the homepage entity page.
// outcome.NotFound means no homepage content exists yet.
func (s *Server) loadHomepage(r *http.Request) (*PublicPageResponse, pageOutcome, error) {
	ctx := r.Context()
	publicRepo := entity.NewPostgresPublicRepository(s.db)
	ent, err := publicRepo.GetHomepage(ctx)
	if err != nil {
		if errors.Is(err, entity.ErrEntityNotFound) {
			return nil, pageOutcome{Status: http.StatusOK, NotFound: true}, nil
		}
		s.logLoadFailure("failed to get homepage", err)
		return nil, pageOutcome{Status: http.StatusInternalServerError},
			loadFailure(err, "failed to get homepage")
	}

	applyStagedEntity(ctx, ent)
	applyPreviewAttributes(ctx, ent.ID, &ent.Attributes)
	ent.Attributes = entity.DerivedAttributes(ent.Attributes)
	bl := s.bylinesOf(ctx, ent.ID) // once: the JSON-LD and the HTML view share it
	s.applyAuthorNameFrom(ctx, ent, bl)

	baseURL := s.publicBaseURL(r)
	snap := s.urlSnapshot(ctx)
	home := snap.Public(snap.WithLocale(ent.Locale, "/"))
	jsonLD, noBreadcrumbLD, _ := buildPageJSONLD(ctx, ent, baseURL, home, nil, bl)

	// Parse attributes for meta
	var attrs map[string]interface{}
	if err := jsonx.Unmarshal(ent.Attributes, &attrs, jsonx.StoredLoose); err != nil {
		attrs = make(map[string]interface{})
	}

	response := PublicPageResponse{
		Entity:         ent,
		JSONLD:         jsonLD,
		Meta:           entryPageMeta(ent, attrs, baseURL+home),
		NoBreadcrumbLD: noBreadcrumbLD,
		ExtraJSONLD:    entity.CustomJSONLDDocs(ent.Attributes),
		bylines:        bl,
	}

	response.AICrawlerComment = entity.GenerateAICrawlerComment(
		entity.AICommentSourceFromEntity(ent),
		s.tenantNameForComment(ctx),
		baseURL,
	)

	return &response, pageOutcome{Status: http.StatusOK}, nil
}

// entryPageMeta is the head metadata of an entry's page, the same for the
// homepage and every other page so the two cannot drift apart: the title
// (meta_title, else the name), the description and image chain of
// metaDescriptionAndImage, the canonical address and the entry's noindex flag.
func entryPageMeta(ent *entity.Entity, attrs map[string]any, canonical string) PageMeta {
	meta := PageMeta{Title: ent.Name, CanonicalURL: canonical}
	if title, ok := attrs["meta_title"].(string); ok && title != "" {
		meta.Title = title
		meta.MetaTitleExact = strings.TrimSpace(title) != "" && truthy(attrs["meta_title_exact"])
	}
	meta.Description, meta.OGImage = metaDescriptionAndImage(attrs, ent.Schema)
	meta.NoIndex = seo.EntryNoIndex(ent.Metadata, ent.Attributes)
	return meta
}

// personDescriptionRunes bounds a meta description made from a bio.
const personDescriptionRunes = 160

// metaDescriptionAndImage picks the meta description and og:image of an entity
// from its attributes. Each is the first non-empty value (an empty or blank
// string is skipped, so a cleared field does not hide the next one):
// description from meta_description, description, excerpt, short_description;
// image from og_image, featured_image. A person also falls back to
// short_bio, then its bio as plain text, and to its photo.
func metaDescriptionAndImage(attrs map[string]any, sc *entity.EntitySchema) (description, image string) {
	isPerson := sc != nil && sc.Slug == person.SchemaSlug
	descKeys := []string{"meta_description", "description", "excerpt", "short_description"}
	imageKeys := []string{"og_image", "featured_image"}
	if isPerson {
		descKeys = append(descKeys, "short_bio")
		imageKeys = append(imageKeys, "photo")
	}
	description = firstNonBlankAttr(attrs, descKeys...)
	if description == "" && isPerson {
		description = plainText(strAttr(attrs, "bio"), personDescriptionRunes)
	}
	return description, firstNonBlankAttr(attrs, imageKeys...)
}

// firstNonBlankAttr is the first of keys whose attribute is a string with
// something in it.
func firstNonBlankAttr(attrs map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := attrs[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// pageFAQItems extracts the FAQ blocks of an entry's body and its structured
// faq lists (entry and sections), or nil when the
// schema turned FAQ extraction off (settings.faq_from_content=false).
func pageFAQItems(ent *entity.Entity) []entity.FAQItem {
	if st, err := ent.Schema.URLSettings(); err == nil && !st.FAQEnabled() {
		return nil
	}
	// A gated entry offers its teaser only: no question from behind the cut.
	teaser := entity.TeaserOf(ent).Attributes
	var body struct {
		Content string `json:"content"`
	}
	if jsonx.Unmarshal(teaser, &body, jsonx.StoredLoose) != nil {
		return nil
	}
	items := entity.ExtractFAQItems(body.Content)
	var attrs map[string]any
	if jsonx.Unmarshal(teaser, &attrs, jsonx.StoredLoose) == nil {
		items = append(items, entity.FAQItemsFromAttributes(attrs)...)
	}
	return items
}
