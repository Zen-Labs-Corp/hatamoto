package admin

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/seo"
)

// builderSaveMaxBody bounds a save request: the largest doc plus its envelope.
const builderSaveMaxBody = 2 << 20

// Save operations of the builder.
const (
	opAutosave = "autosave"
	opSave     = "save"
	opPublish  = "publish"
)

type builderSaveRequest struct {
	Version int            `json:"version"`
	Doc     jsontext.Value `json:"doc"`
	Op      string         `json:"op"`
	Name    *string        `json:"name"`
	// SEO is the SEO drawer's values; nil leaves the stored ones alone.
	SEO *builderSEO `json:"seo"`
}

// builderSEO is the SEO drawer's panel, saved with the page.
type builderSEO struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Canonical   string `json:"canonical"`
	OGImage     string `json:"og_image"`
	// OGTitle and OGDescription are the hand-written social title and description.
	OGTitle       string `json:"og_title"`
	OGDescription string `json:"og_description"`
	NoIndex       bool   `json:"no_index"`
	// TitleExact keeps the title free of the site-name suffix. Absent: the stored
	// flag is kept (a client that predates the field must not clear it).
	TitleExact *bool `json:"title_exact"`
}

// Admin text of the builder save path.
var (
	msgBuilderSEOTitleLong     = i18n.AM("admin.builder.seo_title_long", "Use at most 255 characters for the SEO title.")
	msgBuilderSEODescLong      = i18n.AM("admin.builder.seo_desc_long", "Use at most 500 characters for the meta description.")
	msgBuilderSEOOGTitleLong   = i18n.AM("admin.builder.seo_og_title_long", "Use at most 255 characters for the social title.")
	msgBuilderSEOOGDescLong    = i18n.AM("admin.builder.seo_og_desc_long", "Use at most 500 characters for the social description.")
	msgBuilderSEOURLLong       = i18n.AM("admin.builder.seo_url_long", "Use at most 2048 characters for an address.")
	msgBuilderSEOCanonical     = i18n.AM("admin.builder.seo_canonical", "The canonical address must be a full http(s) address or start with /.")
	msgBuilderUnknownOp        = i18n.AM("admin.builder.unknown_op", "Unknown save operation.")
	msgBuilderAutosaveNotDraft = i18n.AM("admin.builder.autosave_not_draft", "Only drafts autosave. Use Update.")
	msgBuilderPublishNotDraft  = i18n.AM("admin.builder.publish_not_draft", "Only drafts can be published. Use Update.")
	msgBuilderNotSavableBlock  = i18n.AM("admin.builder.not_savable_block", "A block is saved explicitly with Save block; it is never published.")
	msgBuilderNotSavablePart   = i18n.AM("admin.builder.not_savable_part", "A part is saved explicitly with Save part; it is never published.")
	msgBuilderUntitled         = i18n.AM("admin.builder.untitled", "Give the page a title before publishing it.")
	msgBuilderPageGone         = i18n.AM("admin.builder.page_gone", "This page does not exist.")
	msgBuilderNoteSlugTaken    = i18n.AM("admin.builder.note_slug_taken", "The address /{taken} is in use; the page keeps /{slug}. Change it under Details.")
	msgBuilderNoteGenerated    = i18n.AM("admin.builder.note_generated", "Saved, but not published. The page still has its generated address. Change it under Details to publish.")
	msgBuilderNotePublishFail  = i18n.AM("admin.builder.note_publish_fail", "Saved, but the page could not be published: {reason}")
	msgBuilderNoteLightbox     = i18n.AP("admin.builder.note_lightbox",
		"Saved, but {n} images that open in a lightbox have no alt text or caption, so screen readers cannot name their links. Add one to each.",
		"one", "Saved, but an image that opens in a lightbox has no alt text or caption, so screen readers cannot name its link. Add one.")
	msgBuilderTooLargeSave = i18n.AM("admin.builder.too_large_save", "This page is too large to save.")
	msgBuilderSaveFail     = i18n.AM("admin.builder.save_fail", "The page could not be saved.")
	msgBuilderSavedAsDraft = i18n.AM("admin.builder.saved_as_draft", "Saved as a draft.")
)

// Caps of the SEO values, as the term SEO fields have them.
const (
	builderSEOTitleMax = 255
	builderSEODescMax  = 500
	builderSEOURLMax   = 2048
)

// check refuses values the public head could not use. A canonical equal to
// stored (the page's current value) is not re-checked.
func (s builderSEO) check(l i18n.Localizer, stored string) *entity.DocProblem {
	bad := func(msg string) *entity.DocProblem {
		return &entity.DocProblem{Status: http.StatusUnprocessableEntity, Code: "invalid", Msg: msg}
	}
	t := func(v string) string { return strings.TrimSpace(v) }
	switch {
	case utf8.RuneCountInString(t(s.Title)) > builderSEOTitleMax:
		return bad(l.T(msgBuilderSEOTitleLong))
	case utf8.RuneCountInString(t(s.Description)) > builderSEODescMax:
		return bad(l.T(msgBuilderSEODescLong))
	case utf8.RuneCountInString(t(s.OGTitle)) > builderSEOTitleMax:
		return bad(l.T(msgBuilderSEOOGTitleLong))
	case utf8.RuneCountInString(t(s.OGDescription)) > builderSEODescMax:
		return bad(l.T(msgBuilderSEOOGDescLong))
	case utf8.RuneCountInString(t(s.OGImage)) > builderSEOURLMax, utf8.RuneCountInString(t(s.Canonical)) > builderSEOURLMax:
		return bad(l.T(msgBuilderSEOURLLong))
	}
	if !seo.CanonicalOK(s.Canonical, stored) {
		return &entity.DocProblem{Status: http.StatusUnprocessableEntity, Code: "invalid_canonical", Msg: l.T(msgBuilderSEOCanonical)}
	}
	return nil
}

// patchSEOAttrs writes the drawer's values into the attributes of the update
// with the entity form's rules (empty deletes, no_index drops a noindex
// robots directive). Only the SEO keys are touched: every other attribute
// keeps its stored bytes.
func patchSEOAttrs(in *entity.UpdateEntityInput, s builderSEO) error {
	if in.Attributes == nil {
		return nil
	}
	attrs := map[string]jsontext.Value{}
	if err := jsonx.Unmarshal(*in.Attributes, &attrs, jsonx.StoredLoose); err != nil {
		return err
	}
	if attrs == nil {
		attrs = map[string]jsontext.Value{}
	}
	touched := append([]string{"seo"}, seoKeys...)
	work := map[string]any{}
	for _, k := range touched {
		if raw, ok := attrs[k]; ok {
			var v any
			if err := jsonx.Unmarshal(raw, &v, jsonx.Stored); err != nil {
				return err
			}
			work[k] = v
		}
	}
	exact := work["meta_title_exact"] == true
	if s.TitleExact != nil {
		exact = *s.TitleExact
	}
	seoForm{Title: s.Title, Description: s.Description, Canonical: s.Canonical, OGImage: s.OGImage,
		OGTitle: s.OGTitle, OGDescription: s.OGDescription, NoIndex: s.NoIndex, TitleExact: exact}.merge(work)
	for _, k := range touched {
		v, ok := work[k]
		if !ok {
			delete(attrs, k)
			continue
		}
		raw, err := jsonx.Marshal(v)
		if err != nil {
			return err
		}
		attrs[k] = raw
	}
	out, err := jsonx.Marshal(attrs)
	if err != nil {
		return err
	}
	raw := jsontext.Value(out)
	in.Attributes = &raw
	return nil
}

type builderSaveReply struct {
	OK       bool           `json:"ok"`
	Version  int            `json:"version,omitzero"`
	SavedAt  string         `json:"savedAt,omitempty"`
	Status   string         `json:"status,omitempty"`
	Conflict bool           `json:"conflict,omitzero"`
	Code     string         `json:"code,omitempty"`
	Error    string         `json:"error,omitempty"`
	Note     string         `json:"note,omitempty"`
	Doc      jsontext.Value `json:"doc,omitzero"`
}

// saveProblem is a save the builder refuses, with the HTTP status it maps to.
type saveProblem struct {
	Status int
	Code   string
	Msg    string
	// Current is the stored version of a "conflict".
	Current int
}

// saveProblemOf phrases a refusal of the shared save as the builder shows it:
// the messages of the document rules are sentences. phrased is a problem the
// admin worded itself from its pack (the SEO checks): it is shown as written.
func saveProblemOf(p, phrased *entity.DocProblem) *saveProblem {
	msg := p.Msg
	switch {
	case p == phrased:
	case p.Code == "invalid_page_doc", p.Code == "invalid", p.Code == "invalid_canonical", p.Code == "ref_cycle":
		msg = sentence(msg)
	}
	return &saveProblem{p.Status, p.Code, msg, 0}
}

func (p *saveProblem) Error() string { return p.Msg }

// savedPage is the outcome of a successful save.
type savedPage struct {
	// Entity is the page as stored after the save (and publish).
	Entity *entity.Entity
	// Note is something the person should know although the save worked: the
	// address was taken, or the page was saved but not published.
	Note string
	// NoteSaved is true when Note opens with its own "Saved, but" sentence: the
	// outline then shows it without a "Saved." of its own.
	NoteSaved bool
	// TookOwnership is true when the save took the page from its plugin.
	TookOwnership bool
	// PublishRefused is the authorizer's refusal when the draft was saved but the user may not publish it.
	PublishRefused error
	// Sent is true when review held the change: nothing live changed (a publish saved the draft first).
	Sent bool
}

// saveBuilderDoc stores doc as e's page_doc for op (autosave, save or publish)
// and, for publish, flips the page live. The caller has checked the version.
// It never writes page_sections: the entity service leaves the
// frozen mirror alone. A refusal is a *saveProblem.
func (a *Admin) saveBuilderDoc(ctx context.Context, actor *uuid.UUID, e *entity.Entity, doc jsontext.Value, op string, name *string) (*savedPage, error) {
	return a.saveBuilderDocAs(ctx, actor, e, doc, op, name, "")
}

// saveBuilderDocAs is saveBuilderDoc with the version's change summary named
// by the caller ("" keeps "Updated in the builder"; autosaves keep theirs).
func (a *Admin) saveBuilderDocAs(ctx context.Context, actor *uuid.UUID, e *entity.Entity, doc jsontext.Value, op string, name *string, changeSummary string) (*savedPage, error) {
	return a.saveBuilderDocSEO(ctx, actor, e, doc, op, name, changeSummary, nil)
}

// saveBuilderDocSEO is saveBuilderDocAs that also stores the SEO drawer's
// values (page role only) in the same single update; nil leaves them alone.
func (a *Admin) saveBuilderDocSEO(ctx context.Context, actor *uuid.UUID, e *entity.Entity, doc jsontext.Value, op string, name *string, changeSummary string, seo *builderSEO) (*savedPage, error) {
	c := a.deps.Content
	l := a.ctxLocalizer(ctx)
	if op != opAutosave && op != opSave && op != opPublish {
		return nil, &saveProblem{http.StatusBadRequest, "invalid_op", l.T(msgBuilderUnknownOp), 0}
	}
	if op == opAutosave && e.Status != entity.StatusDraft {
		return nil, &saveProblem{http.StatusConflict, "not_draft", l.T(msgBuilderAutosaveNotDraft), 0}
	}
	if op == opPublish && e.Status != entity.StatusDraft {
		return nil, &saveProblem{http.StatusConflict, "not_draft", l.T(msgBuilderPublishNotDraft), 0}
	}
	title := e.Name
	if name != nil {
		if t := strings.TrimSpace(*name); t != "" {
			title = t
		}
	}
	isPage := false
	var seoProb *entity.DocProblem
	// The rules and the write are the shared builder save; the admin adds its
	// own gates around them, in the order the builder has always reported them.
	res, prob, err := entity.SaveBuilderDoc(ctx, c.Entities, actor, e, doc, entity.SaveOpts{
		ChangeSummary:   changeSummary,
		Autosave:        op == opAutosave,
		Publish:         op == opPublish,
		ExpectedVersion: &e.Version,
		AfterParse: func(role string) *entity.DocProblem {
			isPage = role == rolePage
			if role != rolePage && op != opSave {
				return &entity.DocProblem{Status: http.StatusConflict, Code: "not_savable_op", Msg: notSavableText(l, role)}
			}
			return nil
		},
		BeforeWrite: func() *entity.DocProblem {
			if seo != nil && isPage {
				if p := seo.check(l, seoFrom(attrsMap(e.Attributes)).Canonical); p != nil {
					seoProb = p
					return p
				}
			}
			if len([]rune(title)) > 255 {
				return &entity.DocProblem{Status: http.StatusUnprocessableEntity, Code: "invalid_name", Msg: l.T(msgEntitiesRecoveryTitleLong)}
			}
			if op == opPublish && untitledForPublish(title, e) {
				return &entity.DocProblem{Status: http.StatusUnprocessableEntity, Code: "untitled", Msg: l.T(msgBuilderUntitled)}
			}
			return nil
		},
		Tune: func(in *entity.UpdateEntityInput) error {
			setPageName(in, e, title)
			if seo != nil && isPage {
				return patchSEOAttrs(in, *seo)
			}
			return nil
		},
		PublishGate: func(saved *entity.Entity) string {
			if generatedSlug(saved.Slug) {
				return "generated address"
			}
			return ""
		},
	})
	if prob != nil {
		return nil, saveProblemOf(prob, seoProb)
	}
	if err != nil {
		var vc *entity.VersionConflictError
		switch {
		case errors.Is(err, entity.ErrSentForReview):
			if op != opAutosave {
				a.dropRecovery(ctx, actor, e.ID) // the staged change supersedes the actor's own recovery copy
			}
			return &savedPage{Entity: e, Note: a.ctxLocalizer(ctx).T(msgEntitiesReviewSentFlash), Sent: true}, nil
		case errors.Is(err, entity.ErrReviewPending):
			return nil, &saveProblem{http.StatusConflict, "review_pending", sentence(err.Error()), 0}
		case errors.Is(err, entity.ErrReviewUnsupported):
			return nil, &saveProblem{http.StatusUnprocessableEntity, "review_unsupported", sentence(entityErrorText(a.ctxLocalizer(ctx), err)), 0}
		case errors.Is(err, entity.ErrReviewHold):
			return nil, &saveProblem{http.StatusServiceUnavailable, "review_hold", sentence(err.Error()), 0}
		case errors.Is(err, entity.ErrNotAllowed):
			return nil, &saveProblem{http.StatusForbidden, "not_allowed", notAllowedSentence(l, err), 0}
		case errors.As(err, &vc):
			return nil, &saveProblem{http.StatusConflict, "conflict", staleMessageT(a.ctxLocalizer(ctx), e.Version, vc.Current), vc.Current}
		case errors.Is(err, entity.ErrEntityNotFound):
			return nil, &saveProblem{http.StatusNotFound, "not_found", l.T(msgBuilderPageGone), 0}
		}
		return nil, err
	}

	if op != opAutosave {
		// A saved page supersedes the actor's own recovery copy; other users' copies stay.
		a.dropRecovery(ctx, actor, e.ID)
	}

	out := &savedPage{Entity: res.Entity, TookOwnership: res.TookOwnership}
	parsed := res.Parsed
	if res.TakenSlug != "" {
		out.Note = l.T(msgBuilderNoteSlugTaken, i18n.A("taken", res.TakenSlug), i18n.A("slug", res.Entity.Slug))
	}
	switch {
	case res.PublishSkipped != "":
		out.Note, out.NoteSaved = strings.TrimSpace(l.T(msgBuilderNoteGenerated)+" "+out.Note), true
	case errors.Is(res.PublishErr, entity.ErrSentForReview):
		out.Sent, out.Note = true, l.T(msgEntitiesReviewSentFlash)
	case errors.Is(res.PublishErr, entity.ErrNotAllowed):
		out.PublishRefused = res.PublishErr
		out.Note, out.NoteSaved = l.T(msgBuilderNotePublishFail, i18n.A("reason", entityErrorText(l, res.PublishErr))), true
	case res.PublishErr != nil:
		out.Note, out.NoteSaved = l.T(msgBuilderNotePublishFail, i18n.A("reason", entityErrorText(l, res.PublishErr))), true
	}
	if op != opAutosave {
		if n := len(parsed.LightboxUnnamed()); n > 0 {
			out.NoteSaved = out.NoteSaved || out.Note == ""
			out.Note = strings.TrimSpace(out.Note + " " + l.Plural(msgBuilderNoteLightbox, n))
		}
	}
	// What the browser holds next is what is stored, not what the service returned.
	if fresh, err := c.Entities.GetEntity(ctx, e.ID); err == nil {
		out.Entity = fresh
	}
	return out, nil
}

// notSavableText refuses an autosave or publish of a block or part (role).
func notSavableText(l i18n.Localizer, role string) string {
	if role == entity.RolePart {
		return l.T(msgBuilderNotSavablePart)
	}
	return l.T(msgBuilderNotSavableBlock)
}

// storedDocDiffers reports whether the page_doc stored on e is not the posted
// doc, so the sanitiser (or the service) changed it on the way in.
func storedDocDiffers(e *entity.Entity, posted jsontext.Value) bool {
	var m map[string]jsontext.Value
	if jsonx.Unmarshal(e.Attributes, &m, jsonx.StoredLoose) != nil {
		return true
	}
	var a, b any
	if jsonx.Unmarshal(m["page_doc"], &a, jsonx.StoredLoose) != nil || jsonx.Unmarshal(posted, &b, jsonx.StoredLoose) != nil {
		return true
	}
	return !reflect.DeepEqual(a, b)
}

// handleBuilderSave is the builder's save endpoint: autosave for drafts, Update
// for published pages, Publish for drafts. The version the browser holds must be
// the stored one; nothing is written otherwise.
func (a *Admin) handleBuilderSave(w http.ResponseWriter, r *http.Request) {
	e, sc, ok := a.builderGate(w, r)
	if !ok {
		return
	}
	reply := func(status int, v builderSaveReply) { a.writeJSON(w, status, v) }
	var req builderSaveRequest
	if status, _ := jsonx.DecodeRequest(w, r, &req, builderSaveMaxBody); status == http.StatusRequestEntityTooLarge {
		reply(status, builderSaveReply{Code: "too_large", Error: a.T(r, msgBuilderTooLargeSave)})
		return
	} else if status != 0 {
		reply(status, builderSaveReply{Code: "bad_request", Error: a.T(r, msgBuilderBadBody)})
		return
	}
	// A missing version is stale: only the version the page was opened at
	// proves nobody saved in between.
	if req.Version != e.Version {
		reply(http.StatusConflict, builderSaveReply{Conflict: true, Version: e.Version, Error: staleMessageT(a.requestLocalizer(r), req.Version, e.Version)})
		return
	}
	// An autosave carries no actor: it leaves no audit row. A save or publish
	// records its own entity writes (update, then publish) in their transactions.
	ctx := r.Context()
	if req.Op != opAutosave {
		ctx = a.entityAuditCtx(r, map[string]any{"schema": sc.Slug, "builder": true})
	}
	saved, err := a.saveBuilderDocSEO(ctx, actorID(r), e, req.Doc, req.Op, req.Name, "", req.SEO)
	if err != nil {
		var p *saveProblem
		if errors.As(err, &p) {
			if p.Code == "conflict" { // another save landed between the version check and the write
				reply(http.StatusConflict, builderSaveReply{Conflict: true, Version: p.Current, Error: p.Msg})
				return
			}
			rep := builderSaveReply{Code: p.Code, Error: p.Msg}
			if p.Status == http.StatusConflict {
				rep.Version = e.Version
			}
			reply(p.Status, rep)
			return
		}
		if _, msg, ok := a.branchAnswer(r, err); ok {
			rep := builderSaveReply{Conflict: errors.Is(err, changeset.ErrBranchStale), Version: e.Version, Error: msg}
			if !rep.Conflict {
				rep.Code = "live_only"
			}
			reply(http.StatusConflict, rep)
			return
		}
		a.logger().Error("admin: builder save failed", "err", err)
		reply(http.StatusInternalServerError, builderSaveReply{Code: "server_error", Error: a.T(r, msgBuilderSaveFail)})
		return
	}
	if saved.TookOwnership {
		a.auditEntity(r, auditEntityTakeOver, e.ID, saved.Entity, nil)
		saved.Note = strings.TrimSpace(saved.Note + " " + a.tookOverNote(r, e.ID))
	}
	if saved.PublishRefused != nil {
		reply(http.StatusForbidden, builderSaveReply{
			Code: "not_allowed", Error: a.T(r, msgBuilderSavedAsDraft) + " " + notAllowedSentence(a.requestLocalizer(r), saved.PublishRefused),
			Version: saved.Entity.Version, SavedAt: saved.Entity.UpdatedAt.UTC().Format(time.RFC3339), Status: string(saved.Entity.Status),
		})
		return
	}
	rep := builderSaveReply{
		OK:      true,
		Version: saved.Entity.Version,
		SavedAt: saved.Entity.UpdatedAt.UTC().Format(time.RFC3339),
		Status:  string(saved.Entity.Status),
		Note:    saved.Note,
	}
	if saved.Sent {
		// Staged for review: the page stays as stored and the editor reloads to show the waiting banner.
		rep.Status = "pending_review"
	}
	if storedDocDiffers(saved.Entity, req.Doc) {
		var m map[string]jsontext.Value
		_ = jsonx.Unmarshal(saved.Entity.Attributes, &m, jsonx.StoredLoose)
		rep.Doc = m["page_doc"]
	}
	reply(http.StatusOK, rep)
}
