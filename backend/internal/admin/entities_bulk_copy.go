package admin

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
)

// Admin text of the bulk "Create drafts in" action and its result flashes.
var (
	msgEntitiesCopyLabel          = i18n.AM("admin.entities.copy_label", "Create drafts in")
	msgEntitiesCopySelect         = i18n.AM("admin.entities.copy_select", "Language for the drafts")
	msgEntitiesCopyCreated        = i18n.AP("admin.entities.copy_created", "{n} drafts created in {tag}.", "one", "{n} draft created in {tag}.")
	msgEntitiesCopyCreatedSkipped = i18n.AP("admin.entities.copy_created_skipped", "{n} drafts created in {tag}, {skipped} skipped (already has a copy, or cannot be copied).", "one", "{n} draft created in {tag}, {skipped} skipped (already has a copy, or cannot be copied).")
	msgEntitiesCopyFailed         = i18n.AP("admin.entities.copy_failed", "{n} failed.", "one", "{n} failed.")
	msgEntitiesCopyFailedReason   = i18n.AP("admin.entities.copy_failed_reason", "{n} failed: {reason}", "one", "{n} failed: {reason}")
	msgEntitiesCopyNone           = i18n.AM("admin.entities.copy_none", "Nothing copied: no pages were selected.")
	msgEntitiesCopyNoneMixed      = i18n.AP("admin.entities.copy_none_mixed", "Nothing copied: {n} already have a {tag} copy or cannot be copied.", "one", "Nothing copied: {n} already has a {tag} copy or cannot be copied.")
	msgEntitiesCopyNoneOne        = i18n.AM("admin.entities.copy_none_one", "Nothing copied: the page already has a {tag} copy.")
	msgEntitiesCopyNoneOneEntry   = i18n.AM("admin.entities.copy_none_one_entry", "Nothing copied: the entry already has a {tag} copy.")
	msgEntitiesCopyNoneAll        = i18n.AP("admin.entities.copy_none_all", "Nothing copied: all {n} already have a {tag} copy.", "one", "Nothing copied: all {n} already have a {tag} copy.")
)

// bulkCopyAction posts with bulkCopyLocale; the "copy:<locale>" form is still
// accepted.
const (
	bulkCopyAction = "copy"
	bulkCopyLocale = "locale"
	bulkCopyPrefix = bulkCopyAction + ":"
)

// bulkCopyActions is the "Create drafts in <locale>" bulk action: one button
// with a language select, for people who may edit translations on a
// multi-locale site. The first language other than the default is preselected.
func (a *Admin) bulkCopyActions(r *http.Request) []ui.BulkAction {
	set, ok := a.multiLocale(r.Context())
	if !ok || a.deps.Content.Copier == nil || !canEditTranslations(r) {
		return nil
	}
	l := a.requestLocalizer(r)
	var opts []ui.Option
	picked := false
	for _, tag := range set.Tags() {
		o := ui.Option{Value: tag, Label: tag}
		if !picked && tag != set.Default() {
			o.Selected, picked = true, true
		}
		opts = append(opts, o)
	}
	return []ui.BulkAction{{
		Label: l.T(msgEntitiesCopyLabel), Action: a.adminPath + "/entities/bulk", Value: bulkCopyAction,
		Select: &ui.BulkSelect{Name: bulkCopyLocale, Label: l.T(msgEntitiesCopySelect), Options: opts},
	}}
}

// bulkCopy creates a draft copy of each entity in the chosen locale. Each row
// stands alone: one that cannot be copied is counted, never stops the rest.
func (a *Admin) bulkCopy(w http.ResponseWriter, r *http.Request, action string, ids []string, back string) {
	set, ok := a.multiLocale(r.Context())
	l := a.requestLocalizer(r)
	tag := strings.TrimPrefix(action, bulkCopyPrefix)
	if !ok || a.deps.Content.Copier == nil || !canEditTranslations(r) || !slices.Contains(set.Tags(), tag) {
		a.flashT(w, r, "error", msgEntitiesBulkChoose)
		Redirect(w, r, back)
		return
	}
	uid := uuid.Nil
	if u := actorID(r); u != nil {
		uid = *u
	}
	created, taken, unsupported, failed := 0, 0, 0, 0
	var firstErr string
	for _, raw := range ids {
		id, err := uuid.Parse(raw)
		if err != nil {
			failed++
			continue
		}
		src, err := a.deps.Content.Entities.GetEntity(r.Context(), id)
		if err != nil {
			failed++
			continue
		}
		if src.Locale == tag {
			taken++
			continue
		}
		cp, err := a.deps.Content.Copier.CreateCopy(r.Context(), uid, id, entity.CopyOptions{
			Locale: tag, DefaultLocale: set.Default(), CreateParents: true, AutoSlug: true, From: entity.CopyFromThis,
		})
		switch {
		case errors.Is(err, entity.ErrLocaleTaken):
			taken++
		case errors.Is(err, entity.ErrCopyUnsupported):
			unsupported++
		case err != nil:
			failed++
			if firstErr == "" {
				firstErr = entityErrorText(l, err)
			}
		default:
			created++
			a.auditEntity(r, auditEntityCreateCopy, cp.ID, cp, map[string]any{"source": id.String(), "locale": tag, "bulk": true})
		}
	}
	if created > 0 {
		a.invalidate(r.Context())
	}
	skipped := taken + unsupported
	var msg, kind string
	switch {
	case created == 0 && failed == 0:
		msg, kind = nothingCopied(l, taken, unsupported, tag, msgEntitiesCopyNoneOneEntry), "warning"
	default:
		msg, kind = l.Plural(msgEntitiesCopyCreated, created, i18n.A("tag", tag)), "success"
		if skipped > 0 {
			msg = l.Plural(msgEntitiesCopyCreatedSkipped, created, i18n.A("tag", tag), i18n.A("skipped", strconv.Itoa(skipped)))
		}
		if failed > 0 {
			if firstErr != "" {
				msg += " " + l.Plural(msgEntitiesCopyFailedReason, failed, i18n.A("reason", firstErr))
			} else {
				msg += " " + l.Plural(msgEntitiesCopyFailed, failed)
			}
			kind = "error"
		}
	}
	a.SetFlash(w, r, kind, msg)
	Redirect(w, r, back)
}

// nothingCopied is the flash of a run that made no copy and failed on none:
// taken rows already had a copy in tag, other rows could not be copied. oneID
// is the sentence for a single taken row: the start page says "the page", the
// list says "the entry".
func nothingCopied(l i18n.Localizer, taken, other int, tag, oneID string) string {
	switch n := taken + other; {
	case n == 0:
		return l.T(msgEntitiesCopyNone)
	case other > 0:
		return l.Plural(msgEntitiesCopyNoneMixed, n, i18n.A("tag", tag))
	case taken == 1:
		return l.T(oneID, i18n.A("tag", tag))
	default:
		return l.Plural(msgEntitiesCopyNoneAll, taken, i18n.A("tag", tag))
	}
}
