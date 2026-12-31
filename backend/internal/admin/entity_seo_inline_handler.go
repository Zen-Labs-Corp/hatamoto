package admin

import (
	"encoding/json/jsontext"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// Admin text of the inline SEO views of the content and term lists.
var (
	msgSEOListKeyword          = i18n.AM("admin.seo.list_keyword", "Keyword")
	msgSEOListNoindex          = i18n.AM("admin.seo.list_noindex", "Noindex")
	msgSEOListTitleFor         = i18n.AM("admin.seo.list_title_for", "SEO title for {name}")
	msgSEOListDescriptionFor   = i18n.AM("admin.seo.list_description_for", "SEO description for {name}")
	msgSEOListKeywordFor       = i18n.AM("admin.seo.list_keyword_for", "Focus keyword for {name}")
	msgSEOListNoindexFor       = i18n.AM("admin.seo.list_noindex_for", "Noindex for {name}")
	msgSEOListTitleShort       = i18n.AM("admin.seo.list_title_short", "Title is too short.")
	msgSEOListTitleLonger      = i18n.AM("admin.seo.list_title_longer", "Title could be longer.")
	msgSEOListTitleCut         = i18n.AM("admin.seo.list_title_cut", "Title may be cut off in results.")
	msgSEOListDescriptionShort = i18n.AM("admin.seo.list_description_short", "Description is too short.")
	msgSEOListDescriptionLong  = i18n.AM("admin.seo.list_description_longer", "Description could be longer.")
	msgSEOListDescriptionCut   = i18n.AM("admin.seo.list_description_cut", "Description may be cut off in results.")
	msgSEOListTitleMax         = i18n.AM("admin.seo.list_title_max", "Use at most {n} characters for the SEO title.")
	msgSEOListDescriptionMax   = i18n.AM("admin.seo.list_description_max", "Use at most {n} characters for the SEO description.")
	msgSEOListSaved            = i18n.AM("admin.seo.list_saved", "Saved SEO for {name}.")
	msgSEOListConflict         = i18n.AM("admin.seo.list_conflict", "Changed elsewhere: {fields}. Review the current value.")
	msgEntitiesSEOChanged      = i18n.AM("admin.entities.seo_changed", "The entry changed while saving. Try again.")
)

// seoSaveTries is how often the inline save re-reads and re-applies after another
// writer bumped the version between the read and the write.
const seoSaveTries = 3

// seoCount is the character counter shown under a title or description cell.
type seoCount struct {
	Len    int    `json:"len"`
	Status string `json:"status"`
	Msg    string `json:"msg,omitempty"`
}

// seoInlineReply is the JSON answer of an inline SEO save. Status is "saved",
// "conflict" (a field changed elsewhere since the row loaded), "pending_review"
// (the change was sent for review and nothing live changed) or "error".
type seoInlineReply struct {
	Status    string              `json:"status"`
	Message   string              `json:"message,omitempty"`
	Values    seoFields           `json:"values"`
	Conflicts map[string]string   `json:"conflicts,omitempty"`
	Counters  map[string]seoCount `json:"counters"`
}

// seoCounter measures a typed title or description against the limits the SEO
// panel uses. An empty value is not a problem here: the template fills it in.
func seoCounter(l i18n.Localizer, field, text string) seoCount {
	n := utf8.RuneCountInString(strings.TrimSpace(text))
	c := seoCount{Len: n, Status: checkPass}
	lo, mid, hi := 30, 50, 60
	short, longer, cut := msgSEOListTitleShort, msgSEOListTitleLonger, msgSEOListTitleCut
	if field == seoFieldDescription {
		lo, mid, hi = 60, 120, 160
		short, longer, cut = msgSEOListDescriptionShort, msgSEOListDescriptionLong, msgSEOListDescriptionCut
	}
	switch {
	case n == 0:
	case n < lo:
		c.Status, c.Msg = checkFail, l.T(short)
	case n < mid:
		c.Status, c.Msg = checkWarn, l.T(longer)
	case n > hi:
		c.Status, c.Msg = checkWarn, l.T(cut)
	}
	return c
}

func seoCounters(l i18n.Localizer, f seoFields) map[string]seoCount {
	return map[string]seoCount{seoFieldTitle: seoCounter(l, seoFieldTitle, f.Title), seoFieldDescription: seoCounter(l, seoFieldDescription, f.Description)}
}

// seoLengthText is the refusal of a value over the field's limit.
func seoLengthText(l i18n.Localizer, le *seoLengthError) string {
	id := msgSEOListTitleMax
	if le.Field == seoFieldDescription {
		id = msgSEOListDescriptionMax
	}
	return l.T(id, i18n.A("n", strconv.Itoa(le.Max)))
}

// readSEOEdit decodes a posted row: the values and the loaded copies (orig_*).
// A field the row did not carry (no orig_ input) is never written.
func readSEOEdit(r *http.Request) seoEdit {
	_ = r.ParseForm()
	ed := seoEdit{Has: map[string]bool{}}
	for _, f := range []string{seoFieldTitle, seoFieldDescription, seoFieldKeyword, seoFieldNoIndex} {
		_, ed.Has[f] = r.PostForm["orig_"+f]
	}
	val := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	ed.New = seoFields{Title: val("title"), Description: val("description"), Keyword: val("keyword"), NoIndex: r.PostFormValue("noindex") == "true"}
	ed.Orig = seoFields{Title: val("orig_title"), Description: val("orig_description"), Keyword: val("orig_keyword"), NoIndex: r.PostFormValue("orig_noindex") == "true"}
	return ed
}

// wantsJSON is the fetch of the list script; without it the row form posts
// normally and the answer is a redirect with a flash.
func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

// handleEntitySEOInline is POST /admin/entities/{id}/seo: the inline SEO view of
// the content list. It writes only the SEO values the row changed, through the
// same writers as the entity forms, and never touches status, name, slug or the
// rest of the attributes.
func (a *Admin) handleEntitySEOInline(w http.ResponseWriter, r *http.Request) {
	e, sc, ok := a.loadEntity(w, r)
	if !ok {
		return
	}
	c := a.deps.Content
	l := a.requestLocalizer(r)
	ed := readSEOEdit(r)
	back := backTo(r, a.adminPath+"/entities", a.adminPath+"/entities?view=seo")
	reply := func(status int, v seoInlineReply) {
		if wantsJSON(r) {
			a.writeJSON(w, status, v)
			return
		}
		kind := "success"
		if v.Status != "saved" && v.Status != "pending_review" {
			kind = "error"
		}
		a.SetFlash(w, r, kind, v.Message)
		Redirect(w, r, back)
	}
	fail := func(status int, cur seoFields, msg string) {
		reply(status, seoInlineReply{Status: "error", Message: msg, Values: cur, Counters: seoCounters(l, cur)})
	}
	for try := 0; try < seoSaveTries; try++ {
		if try > 0 {
			var err error
			if e, err = c.Entities.GetEntity(r.Context(), e.ID); err != nil {
				fail(http.StatusInternalServerError, seoFields{}, l.T(msgEntitiesEntryLoadFail))
				return
			}
		}
		res, err := applySEOEdit(attrsMap(e.Attributes), ed, postEditorFor(sc))
		var le *seoLengthError
		if errors.As(err, &le) {
			fail(http.StatusUnprocessableEntity, res.Current, seoLengthText(l, le))
			return
		}
		if len(res.Changed) > 0 {
			if a.ownPendingBlocks(r.Context(), e) {
				fail(http.StatusConflict, res.Current, a.T(r, msgEntitiesReviewOwnPending))
				return
			}
			b, _ := jsonx.Marshal(res.Attrs)
			raw := jsontext.Value(b)
			summary := "Updated SEO in the list"
			detail := map[string]any{"schema": sc.Slug, "bulk": false, "inline": true, "fields": res.Changed}
			_, err := c.Entities.UpdateEntity(a.entityAuditCtx(r, detail), e.ID, actorID(r), &entity.UpdateEntityInput{Attributes: &raw, ChangeSummary: &summary, ExpectedVersion: &e.Version})
			if errors.Is(err, entity.ErrVersionConflict) {
				continue
			}
			if errors.Is(err, entity.ErrSentForReview) {
				cur := seoFieldsOf(attrsMap(e.Attributes))
				reply(http.StatusOK, seoInlineReply{Status: "pending_review", Message: a.T(r, msgEntitiesReviewSent), Values: cur, Counters: seoCounters(l, cur)})
				return
			}
			if errors.Is(err, entity.ErrReviewPending) {
				fail(http.StatusConflict, seoFieldsOf(attrsMap(e.Attributes)), entityErrorText(a.requestLocalizer(r), err))
				return
			}
			if a.refuseNotAllowed(w, r, err) {
				return
			}
			if err != nil {
				fail(http.StatusUnprocessableEntity, seoFieldsOf(attrsMap(e.Attributes)), entityErrorText(a.requestLocalizer(r), err))
				return
			}
		}
		out := seoInlineReply{Status: "saved", Values: res.Current, Counters: seoCounters(l, res.Current), Message: l.T(msgSEOListSaved, i18n.A("name", e.Name))}
		status := http.StatusOK
		if len(res.Conflicts) > 0 {
			out.Status, out.Conflicts, status = "conflict", res.Conflicts, http.StatusConflict
			out.Message = l.T(msgSEOListConflict, i18n.A("fields", strings.Join(slices.Sorted(maps.Keys(res.Conflicts)), ", ")))
		}
		reply(status, out)
		return
	}
	fail(http.StatusConflict, seoFieldsOf(attrsMap(e.Attributes)), l.T(msgEntitiesSEOChanged))
}
