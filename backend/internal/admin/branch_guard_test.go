package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/branch"
)

// branchRig is a rig whose owner session works on the branch of fake.
func branchRig(t *testing.T) (*rig, *fakeBranches, *branch.Branch) {
	t.Helper()
	fake, b := newFakeBranches("QA branch")
	g := newRig(t, func(d *Deps) {
		d.Branches = fake
		d.BranchViewLink = func(id uuid.UUID, next string) string {
			return "/-/branch?branch=" + id.String() + "&next=" + url.QueryEscape(next)
		}
	})
	g.sessions.byToken["owner-token"].BranchID = &b.ID
	return g, fake, b
}

func TestBranchLiveOnlyScreens(t *testing.T) {
	g, fake, _ := branchRig(t)
	posts := []string{
		"/admin/settings/types", "/admin/plugins/check-updates", "/admin/settings/users", "/admin/theme/additional-css",
		"/admin/forms", "/admin/settings/webhooks", "/admin/comments/bulk",
	}
	for _, p := range posts {
		rec := g.do(http.MethodPost, p, "owner-token", url.Values{"x": {"1"}}, nil)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Switch to Live to change this.") {
			t.Errorf("POST %s = %d, want 409 with the live-only text: %s", p, rec.Code, rec.Body.String())
		}
	}
	if len(fake.saves) != 0 || len(fake.creates) != 0 {
		t.Errorf("a refused write reached the branch store: %v %v", fake.saves, fake.creates)
	}
	for _, p := range []string{"/admin/settings/types", "/admin/plugins", "/admin/settings/users", "/admin/theme/themes", "/admin/forms", "/admin/settings/webhooks", "/admin/comments"} {
		if rec := g.do(http.MethodGet, p, "owner-token", nil, nil); rec.Code == http.StatusConflict {
			t.Errorf("GET %s = %d, want the screen, not the refusal", p, rec.Code)
		}
	}
	if !liveOnly("/settings/types") || !liveOnly("/theme/themes") || liveOnly("/theme/menus") || liveOnly("/theme/menus/x") || liveOnly("/entities") {
		t.Error("liveOnly misclassifies a screen")
	}
}

func TestBranchGuardAllowsEntitySave(t *testing.T) {
	g, _, b := branchRig(t)
	var posted string
	var reached bool
	h := g.a.branchGuard(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		reached = true
		posted = branchFrom(r.Context()).Posted()
	}))
	form := url.Values{branchItemField: {"3"}}
	r := httptest.NewRequest(http.MethodPost, "/admin/entities/"+uuid.NewString(), strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Pattern = "POST /admin/entities/{id}"
	r = r.WithContext(contextWithBranch(r.Context(), &branchReq{B: b}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if !reached || rec.Code == http.StatusConflict || posted != "3" {
		t.Errorf("entity save reached=%v code=%d posted=%q, want it through with token 3", reached, rec.Code, posted)
	}
	// Through the real mux the route is not refused either.
	rec = g.do(http.MethodPost, "/admin/entities/"+uuid.NewString(), "owner-token", url.Values{"name": {"x"}}, nil)
	if rec.Code == http.StatusConflict {
		t.Errorf("POST /entities/{id} on a branch = 409, want it to reach the handler")
	}
	// A route outside the list is refused.
	rec = g.do(http.MethodPost, "/admin/entities/"+uuid.NewString()+"/duplicate", "owner-token", url.Values{"x": {"1"}}, nil)
	if rec.Code != http.StatusConflict {
		t.Errorf("duplicate on a branch = %d, want 409", rec.Code)
	}
}

func TestBranchGuardOffBranch(t *testing.T) {
	fake, _ := newFakeBranches("QA branch")
	g := newRig(t, func(d *Deps) { d.Branches = fake })
	rec := g.do(http.MethodPost, "/admin/settings/types", "owner-token", url.Values{"x": {"1"}}, nil)
	if rec.Code == http.StatusConflict {
		t.Errorf("POST off a branch = 409, want the unchanged behaviour")
	}
	if len(fake.sets) != 0 {
		t.Errorf("a session without a branch was written: %v", fake.sets)
	}
}

func TestBranchClosedFallsBackToLive(t *testing.T) {
	g, fake, b := branchRig(t)
	fake.branches[b.ID].Status = branch.StatusMerged
	rec := g.do(http.MethodGet, "/admin/profile", "owner-token", nil, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "data-hm-branch-strip") {
		t.Fatalf("GET on a merged branch = %d, want 200 on live without a strip", rec.Code)
	}
	if len(fake.sets) != 1 || fake.sets[0].Branch != nil || fake.sets[0].Session != g.sessions.byToken["owner-token"].ID {
		t.Errorf("session branch writes = %+v, want one clear", fake.sets)
	}
	rec = g.do(http.MethodPost, "/admin/settings/types", "owner-token", url.Values{"x": {"1"}}, nil)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Nothing was saved") {
		t.Errorf("a write on a closed branch = %d, want 409: the request must not run on live", rec.Code)
	}
}

// A session whose branch cannot be confirmed must not carry a write on as live.
func TestBranchLostRefusesWrites(t *testing.T) {
	form := url.Values{"name": {"x"}, branchItemField: {"3"}}
	target := "/admin/entities/" + uuid.NewString()

	t.Run("lookup error is 503 and keeps the session branch", func(t *testing.T) {
		g, fake, _ := branchRig(t)
		fake.getErr = errors.New("pool timeout")
		rec := g.do(http.MethodPost, target, "owner-token", form, nil)
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("POST = %d, want 503: %s", rec.Code, rec.Body.String())
		}
		if len(fake.sets) != 0 {
			t.Errorf("a lookup error cleared the session branch: %+v", fake.sets)
		}
		if rec := g.do(http.MethodGet, "/admin/profile", "owner-token", nil, nil); rec.Code == http.StatusServiceUnavailable || rec.Code == http.StatusConflict {
			t.Errorf("GET = %d, want the screen", rec.Code)
		}
	})
	t.Run("closed branch is 409 and clears the session branch", func(t *testing.T) {
		g, fake, b := branchRig(t)
		fake.branches[b.ID].Status = branch.StatusMerged
		rec := g.do(http.MethodPost, target, "owner-token", form, nil)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Nothing was saved") {
			t.Errorf("POST = %d, want 409 with the lost text: %s", rec.Code, rec.Body.String())
		}
		if len(fake.sets) != 1 || fake.sets[0].Branch != nil {
			t.Errorf("sets = %+v, want one clear", fake.sets)
		}
	})
	t.Run("missing branch is 409", func(t *testing.T) {
		g, fake, b := branchRig(t)
		delete(fake.branches, b.ID)
		if rec := g.do(http.MethodPost, target, "owner-token", form, nil); rec.Code != http.StatusConflict {
			t.Errorf("POST = %d, want 409", rec.Code)
		}
	})
}

func TestBranchGuardRecordsEmptyItemField(t *testing.T) {
	g, _, b := branchRig(t)
	for _, c := range []struct {
		form   url.Values
		has    bool
		posted string
	}{
		{url.Values{branchItemField: {noItemToken}}, true, ""},
		{url.Values{branchItemField: {"2"}}, true, "2"},
		{url.Values{"x": {"1"}}, false, ""},
	} {
		var br *branchReq
		h := g.a.branchGuard(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { br = branchFrom(r.Context()) }))
		r := httptest.NewRequest(http.MethodPost, "/admin/settings/taxonomies/terms/"+uuid.NewString(), strings.NewReader(c.form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Pattern = "POST /admin/settings/taxonomies/terms/{id}"
		r = r.WithContext(contextWithBranch(r.Context(), &branchReq{B: b}))
		h.ServeHTTP(httptest.NewRecorder(), r)
		if br == nil || br.HasPosted() != c.has || br.Posted() != c.posted {
			t.Errorf("form %v: has=%v posted=%q, want has=%v posted=%q", c.form, br.HasPosted(), br.Posted(), c.has, c.posted)
		}
	}
}

// On a branch a content action is audited as a branch save, never as the live action.
func TestBranchAuditRelabelsLiveActions(t *testing.T) {
	g, _, b := branchRig(t)
	var got []AuditEvent
	g.a.deps.Audit = func(_ context.Context, e AuditEvent) { got = append(got, e) }
	live := httptest.NewRequest(http.MethodPost, "/admin/settings/redirects", nil)
	onBranch := live.WithContext(contextWithBranch(live.Context(), &branchReq{B: b}))

	g.a.audit(onBranch, AuditRedirectDeleted, "r1", map[string]any{"source": "/old"})
	g.a.audit(onBranch, AuditMediaUploaded, "m1", nil)
	g.a.audit(live, AuditRedirectDeleted, "r2", nil)
	g.a.audit(onBranch, AuditUserPasswordChanged, "u1", nil)
	g.a.audit(onBranch, "user.totp.disable", "u1", nil)
	g.a.audit(onBranch, "mcp_oauth.consent", "c1", nil)
	if len(got) != 6 {
		t.Fatalf("events = %+v", got)
	}
	if e := got[0]; e.Action != "branch.save" || e.Detail["action"] != AuditRedirectDeleted || e.Detail["branch"] != b.ID.String() || e.Target != "r1" {
		t.Errorf("branch delete audited as %+v, want branch.save naming the action and the branch", e)
	}
	if got[1].Action != AuditMediaUploaded {
		t.Errorf("a live upload on a branch audited as %q, want it unchanged", got[1].Action)
	}
	if got[2].Action != AuditRedirectDeleted {
		t.Errorf("a live delete audited as %q, want it unchanged", got[2].Action)
	}
	for i, want := range []string{AuditUserPasswordChanged, "user.totp.disable", "mcp_oauth.consent"} {
		if got[3+i].Action != want {
			t.Errorf("security action %q on a branch audited as %q, want it unchanged", want, got[3+i].Action)
		}
	}
}
