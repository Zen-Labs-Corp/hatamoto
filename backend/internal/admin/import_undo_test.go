package admin

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/authzstate"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/importundo"
)

// The page test below covers import/undo (TestEveryPageTemplateIsExercised).
func init() { areaPages["importundo"] = []string{"import/undo"} }

// fakeUndoer is the import undo service of the admin tests.
type fakeUndoer struct {
	plan     *importundo.Plan
	prevErr  error
	res      importundo.Result
	applyErr error
	canTheme []bool
	applied  []importundo.Request
}

func (f *fakeUndoer) Preview(_ context.Context, _, _ uuid.UUID, canTheme bool) (*importundo.Plan, error) {
	f.canTheme = append(f.canTheme, canTheme)
	return f.plan, f.prevErr
}

func (f *fakeUndoer) Apply(_ context.Context, req importundo.Request) (importundo.Result, error) {
	f.applied = append(f.applied, req)
	return f.res, f.applyErr
}

const undoAskKey = "entity:00000000-0000-4000-8000-0000000000f1"

func undoPlanFixture() *importundo.Plan {
	return &importundo.Plan{State: "ready",
		Rows: []importundo.Row{
			{Kind: "entity", Target: "a", Action: "created", Label: "Home", Do: importundo.Delete},
			{Kind: "redirect", Target: "1", Action: "changed", Label: "/old", Do: importundo.Restore},
			{Kind: "entity", Target: "00000000-0000-4000-8000-0000000000f1", Action: "created", Label: "About", Do: importundo.Ask, Reason: "edited after the import"},
			{Kind: "theme_active", Target: "plain", Action: "changed", Label: "Theme", Do: importundo.Blocked, Reason: "the theme was switched since"},
			{Kind: "media", Target: "m", Action: "reused", Label: "logo.png", Do: importundo.Stays},
		},
		Counts: map[string]map[importundo.Decision]int{
			"entity":       {importundo.Delete: 1, importundo.Ask: 1},
			"redirect":     {importundo.Restore: 1},
			"theme_active": {importundo.Blocked: 1},
		},
		NotUndone: []string{"Comments stay"},
	}
}

// undoRig is an import rig whose "done" run has the given undo state.
func undoRig(t *testing.T, state string) (*rig, *fakeUndoer, string, *[]AuditEvent) {
	t.Helper()
	g, f, ids := importRig(t)
	run := f.runs[ids["done"]]
	run.Undo = importjob.RunUndo{State: state}
	if state == "undone" {
		at := time.Date(2026, 3, 5, 9, 0, 0, 0, time.UTC)
		run.Undo.At = &at
	}
	fu := &fakeUndoer{plan: undoPlanFixture(), res: importundo.Result{State: "undone", Deleted: 1, Restored: 1, Kept: 1}}
	var events []AuditEvent
	g.a.deps.ImportUndo = fu
	g.a.deps.Audit = func(_ context.Context, e AuditEvent) { events = append(events, e) }
	return g, fu, "/admin/settings/import/wordpress/" + ids["done"].String(), &events
}

func TestImportUndoCardStates(t *testing.T) {
	t.Parallel()
	cases := []struct {
		state string
		want  []string
		not   []string
	}{
		{"ready", []string{`href="/admin/settings/import/wordpress/`, "Undo this import"}, []string{"ran before undo"}},
		{"partial", []string{"Finish undo"}, nil},
		{"none", []string{"This import ran before undo was available.", "disabled"}, []string{"/undo\""}},
		{"broken", []string{"could not record everything it changed"}, []string{"/undo\""}},
		{"undone", []string{"Undone on", "5 Mar 2026"}, []string{"/undo\"", "Undo this import</span>"}},
	}
	for _, c := range cases {
		g, _, base, _ := undoRig(t, c.state)
		rec := g.do("GET", base, "owner-token", nil, nil)
		body := rec.Body.String()
		if rec.Code != 200 {
			t.Fatalf("%s: report = %d", c.state, rec.Code)
		}
		for _, w := range c.want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: report lacks %q", c.state, w)
			}
		}
		for _, w := range c.not {
			if strings.Contains(body, w) {
				t.Errorf("%s: report has %q", c.state, w)
			}
		}
		if c.state == "ready" && !strings.Contains(body, base+"/undo") {
			t.Errorf("ready: no link to the undo page")
		}
		if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
			t.Errorf("%s a11y: %v", c.state, issues)
		}
	}
}

func TestImportUndoCardHiddenWithoutService(t *testing.T) {
	t.Parallel()
	g, _, ids := importRig(t)
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "Undo this import") {
		t.Error("the Undo card shows without an undo service")
	}
	if rec := g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String()+"/undo", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("GET undo without a service = %d, want 404", rec.Code)
	}
}

// A4a: a run from before undo existed has no undo page.
func TestImportUndoNoneRefused(t *testing.T) {
	t.Parallel()
	g, fu, base, _ := undoRig(t, "none")
	fu.prevErr = importundo.ErrNoLedger
	if rec := g.do("GET", base+"/undo", "owner-token", nil, nil); rec.Code != 409 {
		t.Errorf("GET undo = %d, want 409", rec.Code)
	}
}

// A4b: an undone run shows when, and neither page nor POST works.
func TestImportUndoUndoneRefused(t *testing.T) {
	t.Parallel()
	g, fu, base, _ := undoRig(t, "undone")
	fu.prevErr = importundo.ErrUndone
	if rec := g.do("GET", base+"/undo", "owner-token", nil, nil); rec.Code != 409 {
		t.Errorf("GET undo = %d, want 409", rec.Code)
	}
	grantSudo(g)
	rec := g.do("POST", base+"/undo", "owner-token", url.Values{}, nil)
	if rec.Code != 409 || len(fu.applied) != 0 {
		t.Errorf("POST undo = %d, applied %d; want 409 and none", rec.Code, len(fu.applied))
	}
}

func TestImportUndoPreviewPage(t *testing.T) {
	t.Parallel()
	g, fu, base, _ := undoRig(t, "ready")
	rec := g.do("GET", base+"/undo", "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("GET undo = %d: %s", rec.Code, body)
	}
	for _, w := range []string{"To delete", "To restore", "Pages and posts", "Redirects", "About", "edited after the import", "Keep my edit", "Undo it",
		`value="` + undoAskKey + `"`, "Cannot be undone", "the theme was switched since", "Comments stay", "Items the import found already on the site stay as they are (1)."} {
		if !strings.Contains(body, w) {
			t.Errorf("preview lacks %q", w)
		}
	}
	if !strings.Contains(body, `value="" checked`) {
		t.Error("Keep my edit is not the default")
	}
	if len(fu.canTheme) != 1 || !fu.canTheme[0] {
		t.Errorf("canTheme = %v, want [true] for the owner", fu.canTheme)
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
}

func TestImportUndoPost(t *testing.T) {
	t.Parallel()
	g, fu, base, events := undoRig(t, "ready")
	form := url.Values{"undo-2": {undoAskKey}}
	rec := g.do("POST", base+"/undo", "owner-token", form, nil)
	if rec.Code != 303 || !strings.HasPrefix(rec.Header().Get("Location"), g.a.sudoPath()) || len(fu.applied) != 0 {
		t.Fatalf("no sudo: %d %s applied %d", rec.Code, rec.Header().Get("Location"), len(fu.applied))
	}
	grantSudo(g)
	rec = g.do("POST", base+"/undo", "owner-token", form, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != base || len(fu.applied) != 1 {
		t.Fatalf("undo: %d %s applied %d", rec.Code, rec.Header().Get("Location"), len(fu.applied))
	}
	if got := fu.applied[0].Undo; len(got) != 1 || got[0] != undoAskKey {
		t.Errorf("Apply got Undo %v, want [%s]", got, undoAskKey)
	}
	var ev *AuditEvent
	for i := range *events {
		if (*events)[i].Action == AuditImportUndo {
			ev = &(*events)[i]
		}
	}
	if ev == nil || !strings.HasPrefix(ev.Target, "import_run:") || ev.Detail["deleted"] != 1 || ev.Detail["restored"] != 1 || ev.Detail["kept"] != 1 {
		t.Errorf("audit event = %+v", ev)
	}
}

// The preview names the menu locations undo gives back.
func TestImportUndoPreviewListsLocationsGivenBack(t *testing.T) {
	t.Parallel()
	g, fu, base, _ := undoRig(t, "ready")
	fu.plan.Rows = append(fu.plan.Rows, importundo.Row{Kind: "menu", Target: "00000000-0000-4000-8000-0000000000f3", Action: "changed", Label: "Main", Do: importundo.Restore,
		Before: []byte(`{"location":"primary"}`)})
	body := g.do("GET", base+"/undo", "owner-token", nil, nil).Body.String()
	for _, w := range []string{"Menu locations given back", "primary", "goes back to the menu"} {
		if !strings.Contains(body, w) {
			t.Errorf("preview lacks %q", w)
		}
	}
}

// Every edited row has its own radio group: two rows can both be set to "Undo it".
func TestImportUndoRowsHaveOwnRadioNames(t *testing.T) {
	t.Parallel()
	g, fu, base, _ := undoRig(t, "ready")
	const second = "entity:00000000-0000-4000-8000-0000000000f2"
	fu.plan.Rows = append(fu.plan.Rows, importundo.Row{Kind: "entity", Target: "00000000-0000-4000-8000-0000000000f2", Action: "created", Label: "Contact", Do: importundo.Ask, Reason: "edited after the import"})
	body := g.do("GET", base+"/undo", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `name="undo-2"`) || !strings.Contains(body, `name="undo-5"`) || strings.Contains(body, `name="undo"`) {
		t.Errorf("radio names are not one per row: %s", body)
	}
	grantSudo(g)
	rec := g.do("POST", base+"/undo", "owner-token", url.Values{"undo-2": {undoAskKey}, "undo-5": {second}}, nil)
	if rec.Code != 303 || len(fu.applied) != 1 || len(fu.applied[0].Undo) != 2 {
		t.Fatalf("POST = %d, applied %+v", rec.Code, fu.applied)
	}
}

func TestImportUndoPostUnknownKey(t *testing.T) {
	t.Parallel()
	g, fu, base, _ := undoRig(t, "ready")
	grantSudo(g)
	rec := g.do("POST", base+"/undo", "owner-token", url.Values{"undo-2": {"entity:not-in-the-plan"}}, nil)
	if rec.Code != 422 || len(fu.applied) != 0 {
		t.Errorf("POST = %d, applied %d; want 422 and none", rec.Code, len(fu.applied))
	}
}

func TestImportUndoPostPartial(t *testing.T) {
	t.Parallel()
	g, fu, base, _ := undoRig(t, "ready")
	fu.res = importundo.Result{State: "partial", Failed: 2}
	grantSudo(g)
	rec := g.do("POST", base+"/undo", "owner-token", url.Values{}, nil)
	if rec.Code != 303 || len(fu.applied) != 1 {
		t.Fatalf("POST = %d, applied %d", rec.Code, len(fu.applied))
	}
}

// Not parallel: it installs a process-wide authorizer.
func TestImportUndoWithoutThemeManage(t *testing.T) {
	g, fu, base, _ := undoRig(t, "ready")
	authzstate.Set(denyAction{authz.ActionThemeManage})
	t.Cleanup(authzstate.Reset)
	if rec := g.do("GET", base+"/undo", "owner-token", nil, nil); rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	if len(fu.canTheme) != 1 || fu.canTheme[0] {
		t.Errorf("canTheme = %v, want [false]", fu.canTheme)
	}
	grantSudo(g)
	g.do("POST", base+"/undo", "owner-token", url.Values{}, nil)
	if len(fu.applied) != 1 || fu.applied[0].CanTheme {
		t.Errorf("Apply request = %+v, want CanTheme false", fu.applied)
	}
}
