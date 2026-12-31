package admin

import (
	"net/http"
	"strconv"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/taxonomy"
)

func (a *Admin) handleTermMove(w http.ResponseWriter, r *http.Request) {
	id, ok := uuidParam(r, "id")
	if !ok || a.deps.Content.Terms == nil {
		a.termNotFound(w, r)
		return
	}
	t, err := a.deps.Content.Terms.GetTerm(r.Context(), id)
	if err != nil {
		a.termNotFound(w, r)
		return
	}
	back := backTo(r, a.adminPath+"/settings/taxonomies", a.adminPath+"/settings/taxonomies?kind="+t.Kind)
	nodes, err := a.termNodesOf(r.Context(), t.Kind)
	if err != nil {
		a.serverErrorT(w, r, msgTaxTermsLoadFail, err)
		return
	}
	on := make([]orderNode, 0, len(nodes))
	for _, n := range nodes {
		p := n.ParentID
		if n.Depth == 0 {
			p = nil
		}
		on = append(on, orderNode{ID: n.ID, Parent: p})
	}
	plan, can := planMove(r.PostFormValue("op"), on, id)
	if !can {
		a.flashT(w, r, "error", msgOrderCannotMove, i18n.A("name", t.Name))
		Redirect(w, r, back)
		return
	}
	res, err := a.deps.Content.Terms.MoveTerm(r.Context(), id, taxonomy.MoveInput{ParentID: plan.Parent, ClearParent: plan.Clear, Position: plan.Position})
	if err != nil {
		a.flashT(w, r, "error", msgOrderNotMoved, i18n.A("name", t.Name), i18n.A("reason", sentence(err.Error())))
		Redirect(w, r, back)
		return
	}
	a.audit(r, "term.reorder", id.String(), map[string]any{"name": t.Name, "slug": t.Slug, "kind": t.Kind, "position": res.Position, "of": res.Total})
	a.invalidate(r.Context())
	a.flashT(w, r, "success", msgOrderMoved, i18n.A("name", t.Name), i18n.A("pos", strconv.Itoa(res.Position)), i18n.A("total", strconv.Itoa(res.Total)))
	Redirect(w, r, back)
}
