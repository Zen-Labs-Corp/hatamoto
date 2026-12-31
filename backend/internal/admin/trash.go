package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/trash"
)

// TrashService is the Trash behind Site > Trash and the retention field on the Versions page; nil hides both.
type TrashService interface {
	// List returns what is in Trash, newest first.
	List(ctx context.Context) ([]trash.Item, error)
	// Count returns how many items are in Trash.
	Count(ctx context.Context) (int, error)
	// Restore brings one item back from Trash.
	Restore(ctx context.Context, k trash.Kind, id uuid.UUID) error
	// Purge deletes one item for good; only an owner may.
	Purge(ctx context.Context, k trash.Kind, id uuid.UUID) error
	// Empty deletes everything in Trash for good and returns how many items went; only an owner may.
	Empty(ctx context.Context) (int, error)
	// RetentionDays returns how many days an item stays in Trash.
	RetentionDays(ctx context.Context) (int, error)
	// SetRetentionDays stores how many days an item stays in Trash; only an owner may.
	SetRetentionDays(ctx context.Context, days int) error
}

// trashPath is the Trash page, relative to the admin path.
const trashPath = "/trash"

// trashPage is the template of the Trash list.
const trashPage = "trash/list"

var (
	msgTrashTitle        = i18n.AM("admin.trash.title", "Trash")
	msgTrashUnavailable  = i18n.AM("admin.trash.unavailable", "Trash is not available on this server.")
	msgTrashLoad         = i18n.AM("admin.trash.load", "The Trash could not be loaded.")
	msgTrashActionFailed = i18n.AM("admin.trash.action_failed", "The Trash could not be changed.")
	msgTrashEmpty        = i18n.AM("admin.trash.empty", "Trash is empty")
	msgTrashEmptyBody    = i18n.AM("admin.trash.empty_body", "Deleted items stay here for {days} days.")
	msgTrashColType      = i18n.AM("admin.trash.col_type", "Type")
	msgTrashColTitle     = i18n.AM("admin.trash.col_title", "Title")
	msgTrashColBy        = i18n.AM("admin.trash.col_by", "Deleted by")
	msgTrashColLeft      = i18n.AM("admin.trash.col_left", "Left")
	msgTrashKindMedia    = i18n.AM("admin.trash.kind_media", "Media")
	msgTrashDaysLeft     = i18n.AM("admin.trash.days_left", "{n}d")
	msgTrashUnknownUser  = i18n.AM("admin.trash.unknown_user", "Unknown user")
	msgTrashRestore      = i18n.AM("admin.trash.restore", "Restore")
	msgTrashPurge        = i18n.AM("admin.trash.purge", "Delete forever")
	msgTrashEmptyAction  = i18n.AM("admin.trash.empty_action", "Empty trash")
	msgTrashRowLabel     = i18n.AM("admin.trash.row_label", "{type}: {title}")
	msgTrashRestored     = i18n.AM("admin.trash.restored", "Restored.")
	msgTrashPurged       = i18n.AM("admin.trash.purged", "Deleted for good.")
	msgTrashEmptied      = i18n.AM("admin.trash.emptied", "Trash emptied.")
	msgTrashSlugTaken    = i18n.AM("admin.trash.slug_taken", "A live item uses this address. Change its address, then restore.")
	msgTrashParent       = i18n.AM("admin.trash.parent_trashed", "Restore its parent first.")
	msgTrashLocaleTaken  = i18n.AM("admin.trash.locale_taken", "Another copy already uses this language.")
	msgTrashGone         = i18n.AM("admin.trash.gone", "That item is no longer in Trash.")
	msgTrashPurgeTitle   = i18n.AM("admin.trash.purge_title", "Delete “{name}” forever?")
	msgTrashEmptyTitle   = i18n.AM("admin.trash.empty_title", "Empty the Trash?")
	msgTrashEmptyMessage = i18n.AM("admin.trash.empty_message", "Everything in Trash is deleted for good. This cannot be undone.")
	msgTrashPurgeMessage = i18n.AM("admin.trash.purge_message", "This cannot be undone.")
	msgTrashRowConfirm   = i18n.AM("admin.trash.row_confirm", "“{name}” is deleted for good. This cannot be undone.")
)

// Read only by the trash/list template, so no Go carrier: the blank
// declaration keeps the catalog extractor seeing the id.
var _ = i18n.AM("admin.trash.description", "Deleted entries and files wait here until they are restored or deleted for good.")

// mountTrash registers the Trash screens: the list and Restore for every content writer, Delete forever and Empty
// trash for the owner.
func (a *Admin) mountTrash(content *httpx.Group) {
	content.HandleFunc("GET "+trashPath, a.handleTrash)
	content.HandleFunc("POST "+trashPath+"/{kind}/{id}/restore", a.handleTrashRestore)
	owner := content.Group("", a.RequireCan(authz.ActionSettingsManage))
	owner.HandleFunc("GET "+trashPath+"/empty", a.handleTrashEmptyConfirm)
	owner.HandleFunc("POST "+trashPath+"/empty", a.handleTrashEmpty)
	owner.HandleFunc("GET "+trashPath+"/{kind}/{id}/purge", a.handleTrashPurgeConfirm)
	owner.HandleFunc("POST "+trashPath+"/{kind}/{id}/purge", a.handleTrashPurge)
}

// trashDeleteAction is the right a viewer needs to see and restore an item of kind k.
func trashDeleteAction(k trash.Kind) authz.Action {
	if k == trash.KindMedia {
		return authz.ActionMediaDelete
	}
	return authz.ActionEntityDelete
}

// trashVisible lists the Trash items the viewer may delete.
func (a *Admin) trashVisible(ctx context.Context) ([]trash.Item, error) {
	items, err := a.deps.Trash.List(ctx)
	if err != nil {
		return nil, err
	}
	out := items[:0:0]
	for _, it := range items {
		if a.canObj(ctx, trashDeleteAction(it.Kind), it.Object) {
			out = append(out, it)
		}
	}
	return out, nil
}

// trashItem finds one item among those the viewer may delete.
func (a *Admin) trashItem(ctx context.Context, k trash.Kind, id uuid.UUID) (trash.Item, bool, error) {
	items, err := a.trashVisible(ctx)
	if err != nil {
		return trash.Item{}, false, err
	}
	for _, it := range items {
		if it.Kind == k && it.ID == id {
			return it, true, nil
		}
	}
	return trash.Item{}, false, nil
}

// trashRetention is the number of days an item stays in Trash, the default when it cannot be read.
func (a *Admin) trashRetention(ctx context.Context) int {
	if a.deps.Trash != nil {
		if d, err := a.deps.Trash.RetentionDays(ctx); err == nil {
			return d
		}
	}
	return siteconfig.TrashRetentionDaysDefault
}

// trashDays is the {days} argument of the delete copy: how long an item stays in Trash.
func (a *Admin) trashDays(ctx context.Context) i18n.Arg {
	return i18n.A("days", strconv.Itoa(a.trashRetention(ctx)))
}

// trashKindParam reads the {kind} path value; ok is false for anything but entity or media.
func trashKindParam(r *http.Request) (trash.Kind, bool) {
	k := trash.Kind(r.PathValue("kind"))
	return k, k == trash.KindEntity || k == trash.KindMedia
}

// trashTotal counts the Trash items for the sidebar.
func (a *Admin) trashTotal() (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return a.deps.Trash.Count(ctx)
}

func (a *Admin) handleTrash(w http.ResponseWriter, r *http.Request) {
	if a.deps.Trash == nil {
		a.unavailableT(w, r, msgTrashUnavailable)
		return
	}
	ctx := r.Context()
	items, err := a.trashVisible(ctx)
	if err != nil {
		a.logger().Error("list trash failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgTrashLoad)
		return
	}
	v := a.newViewT(w, r, msgTrashTitle)
	l := v.localizer()
	owner := a.can(ctx, authz.ActionSettingsManage)
	base := a.adminPath + trashPath
	t := ui.Table{
		ID: "trash", Caption: l.T(msgTrashTitle), BaseURL: base, CSRF: csrfToken(ctx),
		Columns: []ui.Col{{Key: "type", Label: l.T(msgTrashColType)}, {Key: "title", Label: l.T(msgTrashColTitle)},
			{Key: "by", Label: l.T(msgTrashColBy)}, {Key: "left", Label: l.T(msgTrashColLeft)}},
		Empty: ui.Empty{Icon: "trash", Title: l.T(msgTrashEmpty), Body: l.T(msgTrashEmptyBody, i18n.A("days", strconv.Itoa(a.trashRetention(ctx))))},
	}
	for _, it := range items {
		kind := it.TypeLabel
		if it.Kind == trash.KindMedia {
			kind = l.T(msgTrashKindMedia)
		}
		by := it.TrashedBy
		if by == "" {
			by = l.T(msgTrashUnknownUser)
		}
		row := base + "/" + string(it.Kind) + "/" + it.ID.String()
		actions := []ui.Action{{Label: l.T(msgTrashRestore), Post: row + "/restore", Button: true}}
		if owner {
			actions = append(actions, ui.Action{Label: l.T(msgTrashPurge), Href: row + "/purge", Post: row + "/purge", Danger: true,
				Confirm: l.T(msgTrashRowConfirm, i18n.A("name", it.Title)), ConfirmLabel: l.T(msgTrashPurge)})
		}
		t.Rows = append(t.Rows, ui.Row{
			ID: string(it.Kind) + "-" + it.ID.String(), Label: l.T(msgTrashRowLabel, i18n.A("type", kind), i18n.A("title", it.Title)),
			Cells:   []ui.Cell{{Text: kind}, {Text: it.Title, Clip: true}, {Text: by}, {Text: l.T(msgTrashDaysLeft, i18n.N(it.DaysLeft)), Nowrap: true}},
			Actions: actions,
		})
	}
	var actions []ui.Button
	if owner && len(items) > 0 {
		actions = append(actions, ui.Button{Label: l.T(msgTrashEmptyAction), Icon: "trash", Variant: "danger", Href: base + "/empty"})
	}
	v.Data = struct {
		Table   ui.Table
		Actions []ui.Button
	}{t, actions}
	a.Render(w, r, http.StatusOK, trashPage, v)
}

func (a *Admin) handleTrashRestore(w http.ResponseWriter, r *http.Request) {
	if a.deps.Trash == nil {
		a.unavailableT(w, r, msgTrashUnavailable)
		return
	}
	k, ok := trashKindParam(r)
	id, idOK := uuidParam(r, "id")
	if !ok || !idOK {
		a.errorT(w, r, http.StatusNotFound, msgErrNotFound, msgErrNoAddress)
		return
	}
	ctx := r.Context()
	if k == trash.KindMedia {
		// The media service does not judge the viewer, so the page's own filter does.
		_, found, err := a.trashItem(ctx, k, id)
		if err != nil {
			a.serverErrorT(w, r, msgTrashActionFailed, err)
			return
		}
		if !found {
			a.forbidden(w, r)
			return
		}
	}
	if err := a.deps.Trash.Restore(ctx, k, id); err != nil {
		switch {
		case errors.Is(err, entity.ErrNotAllowed):
			a.forbidden(w, r)
		case errors.Is(err, entity.ErrSlugAlreadyExists):
			a.flashT(w, r, "error", msgTrashSlugTaken)
			Redirect(w, r, a.adminPath+trashPath)
		case errors.Is(err, entity.ErrParentTrashed):
			a.flashT(w, r, "error", msgTrashParent)
			Redirect(w, r, a.adminPath+trashPath)
		case errors.Is(err, entity.ErrLocaleTaken):
			a.flashT(w, r, "error", msgTrashLocaleTaken)
			Redirect(w, r, a.adminPath+trashPath)
		case errors.Is(err, entity.ErrEntityNotFound), errors.Is(err, media.ErrMediaNotFound):
			a.flashT(w, r, "error", msgTrashGone)
			Redirect(w, r, a.adminPath+trashPath)
		default:
			a.serverErrorT(w, r, msgTrashActionFailed, err)
		}
		return
	}
	a.flashT(w, r, "success", msgTrashRestored)
	Redirect(w, r, a.adminPath+trashPath)
}

func (a *Admin) handleTrashPurgeConfirm(w http.ResponseWriter, r *http.Request) {
	if a.deps.Trash == nil {
		a.unavailableT(w, r, msgTrashUnavailable)
		return
	}
	k, ok := trashKindParam(r)
	id, idOK := uuidParam(r, "id")
	if !ok || !idOK {
		a.errorT(w, r, http.StatusNotFound, msgErrNotFound, msgErrNoAddress)
		return
	}
	it, found, err := a.trashItem(r.Context(), k, id)
	if err != nil {
		a.serverErrorT(w, r, msgTrashLoad, err)
		return
	}
	if !found {
		a.flashT(w, r, "error", msgTrashGone)
		Redirect(w, r, a.adminPath+trashPath)
		return
	}
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{
		Title: l.T(msgTrashPurgeTitle, i18n.A("name", it.Title)), Message: l.T(msgTrashPurgeMessage),
		Post: a.adminPath + trashPath + "/" + string(k) + "/" + id.String() + "/purge", Label: l.T(msgTrashPurge),
		Back: a.adminPath + trashPath, Danger: true,
	})
}

func (a *Admin) handleTrashPurge(w http.ResponseWriter, r *http.Request) {
	if a.deps.Trash == nil {
		a.unavailableT(w, r, msgTrashUnavailable)
		return
	}
	k, ok := trashKindParam(r)
	id, idOK := uuidParam(r, "id")
	if !ok || !idOK {
		a.errorT(w, r, http.StatusNotFound, msgErrNotFound, msgErrNoAddress)
		return
	}
	if err := a.deps.Trash.Purge(r.Context(), k, id); err != nil {
		switch {
		case errors.Is(err, trash.ErrOwnerOnly), errors.Is(err, entity.ErrNotAllowed):
			a.forbidden(w, r)
		case errors.Is(err, entity.ErrEntityNotFound), errors.Is(err, media.ErrMediaNotFound):
			a.flashT(w, r, "error", msgTrashGone)
			Redirect(w, r, a.adminPath+trashPath)
		default:
			a.serverErrorT(w, r, msgTrashActionFailed, err)
		}
		return
	}
	a.flashT(w, r, "success", msgTrashPurged)
	Redirect(w, r, a.adminPath+trashPath)
}

func (a *Admin) handleTrashEmptyConfirm(w http.ResponseWriter, r *http.Request) {
	if a.deps.Trash == nil {
		a.unavailableT(w, r, msgTrashUnavailable)
		return
	}
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{
		Title: l.T(msgTrashEmptyTitle), Message: l.T(msgTrashEmptyMessage),
		Post: a.adminPath + trashPath + "/empty", Label: l.T(msgTrashEmptyAction), Back: a.adminPath + trashPath, Danger: true,
	})
}

func (a *Admin) handleTrashEmpty(w http.ResponseWriter, r *http.Request) {
	if a.deps.Trash == nil {
		a.unavailableT(w, r, msgTrashUnavailable)
		return
	}
	n, err := a.deps.Trash.Empty(r.Context())
	if err != nil {
		if errors.Is(err, trash.ErrOwnerOnly) {
			a.forbidden(w, r)
			return
		}
		a.serverErrorT(w, r, msgTrashActionFailed, err)
		return
	}
	a.audit(r, "trash.emptied", "trash", map[string]any{"count": n})
	a.flashT(w, r, "success", msgTrashEmptied)
	Redirect(w, r, a.adminPath+trashPath)
}
