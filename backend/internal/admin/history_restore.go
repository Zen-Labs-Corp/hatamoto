package admin

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/historyrestore"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

const (
	historyRestorePage = "history/restore"
	historyRestoreRel  = "/history/restore"
	// AuditHistoryRestore is the audit action of a restore from History.
	AuditHistoryRestore = "history.restore"
)

// kindAction is the permission a restore of a kind also needs, next to reading the History.
func kindAction(k history.Kind) (authz.Action, bool) {
	switch k {
	case history.KindMenu, history.KindMenuItem:
		return authz.ActionMenuManage, true
	case history.KindTerm:
		return authz.ActionTermManage, true
	case history.KindRedirect:
		return authz.ActionRedirectManage, true
	case history.KindSiteConfig:
		return authz.ActionSettingsManage, true
	case history.KindThemeSettings:
		return authz.ActionThemeManage, true
	case history.KindEntitySchema:
		return authz.ActionSchemaManage, true
	case history.KindMediaMeta:
		return authz.ActionMediaUpdate, true
	}
	return "", false
}

// historyGroup is the kind filter value that lists a kind.
func historyGroup(k history.Kind) string {
	for _, g := range historyKinds {
		for _, gk := range g.Kinds {
			if gk == k {
				return g.Value
			}
		}
	}
	return ""
}

// restoreHref is the confirm page of the state of object at at.
func (a *Admin) restoreHref(k history.Kind, object string, at time.Time) string {
	q := url.Values{"kind": {string(k)}, "object": {object}, "asof": {strconv.FormatInt(at.UnixMicro(), 10)}}
	return a.adminPath + historyRestoreRel + "?" + q.Encode()
}

// restoreItemView is one part of a restore on the confirm page.
type restoreItemView struct {
	Key, Label string
	Rows       []diffRow
	// LiveTree and RestoredTree are a menu as one line per item.
	LiveTree, RestoredTree []string
	Same                   bool
	Conflict               string // "Edited since by ..." line; empty when nobody else edited it
}

// HasDiff reports whether the item has a comparison to show.
func (i restoreItemView) HasDiff() bool {
	return len(i.Rows) > 0 || len(i.LiveTree) > 0 || len(i.RestoredTree) > 0
}

type restorePageData struct {
	Kind, Object, At, Basis string
	When, Noun              string
	Items                   []restoreItemView
	Removed, Changed        []string
	LeftOut, NotRestored    []string
	Invalid                 []string
	Blocked                 string // the reason line; empty when the restore can run
	Nothing                 bool
	Problem                 string // the danger callout after a refused POST
	CanApply                bool
	Back                    string
}

func (a *Admin) restoreTarget(r *http.Request) (historyrestore.Target, bool) {
	q := r.FormValue
	micro, err := strconv.ParseInt(q("asof"), 10, 64)
	t := historyrestore.Target{Kind: history.Kind(q("kind")), Object: q("object")}
	if err != nil || t.Object == "" || !historyrestore.Restorable(t.Kind) {
		return t, false
	}
	t.At = time.UnixMicro(micro).UTC()
	return t, true
}

func (a *Admin) restoreUser(ctx context.Context) (uuid.UUID, bool) {
	u := userFrom(ctx)
	if u == nil {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(u.ID)
	return id, err == nil
}

// restoreGate parses the target and checks the kind's own permission; it has answered when ok is false.
func (a *Admin) restoreGate(w http.ResponseWriter, r *http.Request) (t historyrestore.Target, user uuid.UUID, ok bool) {
	t, valid := a.restoreTarget(r)
	if !valid {
		a.errorT(w, r, http.StatusBadRequest, msgErrSomething, msgRestoreBadTarget)
		return t, user, false
	}
	if act, _ := kindAction(t.Kind); !a.can(r.Context(), act) {
		a.forbidden(w, r)
		return t, user, false
	}
	user, ok = a.restoreUser(r.Context())
	if !ok {
		a.forbidden(w, r)
	}
	return t, user, ok
}

func (a *Admin) handleHistoryRestore(w http.ResponseWriter, r *http.Request) {
	t, user, ok := a.restoreGate(w, r)
	if !ok {
		return
	}
	a.renderRestore(w, r, t, user, http.StatusOK, "")
}

func (a *Admin) handleHistoryRestoreApply(w http.ResponseWriter, r *http.Request) {
	t, user, ok := a.restoreGate(w, r)
	if !ok {
		return
	}
	req := historyrestore.Request{Target: t, Basis: r.FormValue("basis"), Confirmed: r.Form["confirm"], User: user}
	res, err := a.deps.HistoryRestore.Apply(r.Context(), req)
	switch {
	case err == nil:
		a.audit(r, AuditHistoryRestore, string(t.Kind)+":"+t.Object, map[string]any{
			"kind": string(t.Kind), "object": t.Object, "as_of": t.At.Format(time.RFC3339Nano),
			"items": res.Items, "forced": res.Forced, "changeset": res.Changeset,
		})
		a.flashT(w, r, "success", msgRestoreDone)
		q := url.Values{"kind": {historyGroup(t.Kind)}, "object": {t.Object}}
		http.Redirect(w, r, a.adminPath+"/history?"+q.Encode(), http.StatusSeeOther)
	case errors.Is(err, historyrestore.ErrStale):
		a.renderRestore(w, r, t, user, http.StatusConflict, msgRestoreStale)
	case errors.Is(err, historyrestore.ErrUnconfirmed):
		a.renderRestore(w, r, t, user, http.StatusConflict, msgRestoreUnconfirmed)
	case errors.Is(err, historyrestore.ErrInvalidValue):
		a.renderRestore(w, r, t, user, http.StatusConflict, msgRestoreInvalidValue)
	case errors.Is(err, historyrestore.ErrNotRestorable), errors.Is(err, historyrestore.ErrNothing):
		a.renderRestore(w, r, t, user, http.StatusConflict, msgRestoreRefused)
	default:
		a.logger().Error("history restore failed", "kind", t.Kind, "object", t.Object, "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgRestoreFailed)
	}
}

// renderRestore previews the restore and renders the confirm page; problem is the catalog id of
// the danger callout after a refused POST.
func (a *Admin) renderRestore(w http.ResponseWriter, r *http.Request, t historyrestore.Target, user uuid.UUID, status int, problem string) {
	ctx := r.Context()
	p, err := a.deps.HistoryRestore.Preview(ctx, t, user)
	nothing := errors.Is(err, historyrestore.ErrNothing)
	if err != nil && !nothing {
		a.logger().Error("history restore preview failed", "kind", t.Kind, "object", t.Object, "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgRestoreFailed)
		return
	}
	v := a.newViewT(w, r, msgRestoreTitle)
	l := v.localizer()
	d := restorePageData{
		Kind: string(t.Kind), Object: t.Object, At: strconv.FormatInt(t.At.UnixMicro(), 10),
		When: fmtDateTime(t.At.In(a.siteLocation(ctx))), Nothing: nothing,
		Back: a.adminPath + "/history?" + url.Values{"kind": {historyGroup(t.Kind)}, "object": {t.Object}}.Encode(),
	}
	if id := historyKindLabels[t.Kind]; id != "" {
		d.Noun = l.T(id)
	}
	if problem != "" {
		d.Problem = l.T(problem)
	}
	if p != nil {
		d.Basis = p.Basis
		d.LeftOut, d.NotRestored, d.Invalid = p.LeftOut, p.NotRestored, p.Invalid
		for _, c := range p.Removed {
			d.Removed = append(d.Removed, changeLine(l, c))
		}
		for _, c := range p.Changed {
			d.Changed = append(d.Changed, changeLine(l, c))
		}
		if p.Blocked != "" {
			d.Blocked = l.T(blockedMsg[p.Blocked])
		}
		names := map[uuid.UUID]string{}
		for _, it := range p.Items {
			d.Items = append(d.Items, a.restoreItem(ctx, l, t.Kind, it, names))
		}
	}
	d.CanApply = !nothing && d.Blocked == "" && len(d.Items) > 0
	v.Data = d
	a.Render(w, r, status, historyRestorePage, v)
}

var blockedMsg = map[historyrestore.Blocked]string{
	historyrestore.BlockedGone:          msgRestoreBlockedGone,
	historyrestore.BlockedTooOld:        msgRestoreBlockedTooOld,
	historyrestore.BlockedThemeInactive: msgRestoreBlockedTheme,
	historyrestore.BlockedBuiltin:       msgRestoreBlockedBuiltin,
	historyrestore.BlockedInvalid:       msgRestoreBlockedInvalid,
}

// restoreItem builds the comparison of one item: changeset items through the branch diff, media
// details from their stored values. A content type's fields show as the lists of changes instead.
func (a *Admin) restoreItem(ctx context.Context, l i18n.Localizer, kind history.Kind, it historyrestore.Item, names map[uuid.UUID]string) restoreItemView {
	out := restoreItemView{Key: it.Key, Label: it.Label}
	if c := it.Conflict; c != nil {
		out.Conflict = l.T(msgRestoreEditedSince, i18n.A("name", a.restoreActor(ctx, l, c.Actor, names)), i18n.A("when", fmtDateTime(c.At.In(a.siteLocation(ctx)))))
	}
	switch {
	case it.CS != nil:
		item := *it.CS
		if d, err := a.branchDiff(ctx, item); err == nil {
			out.Rows, out.LiveTree, out.RestoredTree = d.Rows, d.LiveTree, d.BranchTree
			out.Same = len(d.Rows) == 0 && len(d.LiveTree) == 0 && len(d.BranchTree) == 0
		} else {
			a.logger().Error("history restore diff failed", "item", it.Key, "err", err)
		}
	case kind == history.KindMediaMeta:
		out.Rows = []diffRow{{Path: it.Label, Kind: "changed", Left: plainJSON(it.Live), Right: plainJSON(it.Restored)}}
	}
	return out
}

func (a *Admin) restoreActor(ctx context.Context, l i18n.Localizer, id *uuid.UUID, names map[uuid.UUID]string) string {
	if id == nil {
		return l.T(msgHistoryNotRecord)
	}
	if n, ok := names[*id]; ok {
		return n
	}
	n := l.T(msgHistoryUnknownUsr)
	if a.deps.Users != nil {
		if u, err := a.deps.Users.GetByID(ctx, *id); err == nil {
			n = displayName(u)
		}
	}
	names[*id] = n
	return n
}

// plainJSON is a stored value as text: strings without their quotes, anything else as is.
func plainJSON(v jsontext.Value) string {
	var s string
	if jsonx.Unmarshal(v, &s) == nil {
		return s
	}
	return string(v)
}
