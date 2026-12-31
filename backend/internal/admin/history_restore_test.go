package admin

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/historyrestore"
)

// fakeRestorer serves a fixed preview and records what was applied.
type fakeRestorer struct {
	preview  *historyrestore.Preview
	prevErr  error
	applyErr error
	res      historyrestore.Result
	applied  []historyrestore.Request
}

func (f *fakeRestorer) Preview(context.Context, historyrestore.Target, uuid.UUID) (*historyrestore.Preview, error) {
	return f.preview, f.prevErr
}

func (f *fakeRestorer) Apply(_ context.Context, req historyrestore.Request) (historyrestore.Result, error) {
	f.applied = append(f.applied, req)
	return f.res, f.applyErr
}

// The page test below covers history/restore (TestEveryPageTemplateIsExercised).
func init() { areaPages["historyrestore"] = []string{"history/restore"} }

var restoreAt = time.Date(2026, 3, 13, 16, 0, 0, 0, time.UTC)

func restoreQuery(kind history.Kind, object string) string {
	return "kind=" + string(kind) + "&object=" + object + "&asof=" + strconv.FormatInt(restoreAt.UnixMicro(), 10)
}

func restoreForm(kind history.Kind, object string, extra url.Values) url.Values {
	f := url.Values{"kind": {string(kind)}, "object": {object}, "asof": {strconv.FormatInt(restoreAt.UnixMicro(), 10)}, "basis": {"b1"}}
	for k, v := range extra {
		f[k] = v
	}
	return f
}

type restoreRig struct {
	*rig
	hist   *fakeHistory
	fake   *fakeRestorer
	events *[]AuditEvent
}

func newRestoreRig(t *testing.T) *restoreRig {
	t.Helper()
	h := &fakeHistory{}
	fake := &fakeRestorer{preview: &historyrestore.Preview{
		Basis: "b1",
		Items: []historyrestore.Item{{Key: "menu:main", Label: "Main", Restored: []byte(`"Old"`), Live: []byte(`"New"`)}},
	}}
	var events []AuditEvent
	g := newRig(t, func(d *Deps) {
		d.History = h
		d.HistoryRestore = fake
		d.Audit = func(_ context.Context, e AuditEvent) { events = append(events, e) }
	})
	return &restoreRig{g, h, fake, &events}
}

func TestHistoryRestoreRowAction(t *testing.T) {
	t.Parallel()
	g := newRestoreRig(t)
	menuID := uuid.NewString()
	g.hist.page = history.TimelinePage{Changes: []history.Change{
		{Kind: history.KindMenu, Verb: history.VerbChanged, At: restoreAt, Label: "Main", ObjectID: menuID, Count: 1},
		{Kind: history.KindThemeActive, Verb: history.VerbChanged, At: restoreAt, Label: "Plain", ObjectID: "plain", Count: 1},
		{Kind: history.KindRedirect, Verb: history.VerbRemoved, At: restoreAt, Label: "/old", ObjectID: "7", Count: 1},
	}}
	rec := g.do("GET", "/admin/history", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if n := strings.Count(body, "Restore this state"); n != 1 {
		t.Errorf("%d restore actions, want 1 (not for the active theme, not for a removed redirect)", n)
	}
	if !strings.Contains(body, "/admin/history/restore?asof="+strconv.FormatInt(restoreAt.UnixMicro(), 10)) && !strings.Contains(body, "asof="+strconv.FormatInt(restoreAt.UnixMicro(), 10)) {
		t.Errorf("the action does not carry the instant: %s", body)
	}
	if !strings.Contains(body, "object="+menuID) {
		t.Error("the action does not name the menu")
	}
}

func TestHistoryRestoreHiddenOnRowOfSeveralObjects(t *testing.T) {
	t.Parallel()
	g := newRestoreRig(t)
	g.hist.page = history.TimelinePage{Changes: []history.Change{
		{Kind: history.KindTerm, Verb: history.VerbChanged, At: restoreAt, Label: "Shoes", ObjectID: "1", Count: 5, Mixed: true},
		{Kind: history.KindTerm, Verb: history.VerbChanged, At: restoreAt, Label: "Hats", ObjectID: "2", Count: 2},
	}}
	body := g.do("GET", "/admin/history", "owner-token", nil, nil).Body.String()
	if n := strings.Count(body, "Restore this state"); n != 1 {
		t.Errorf("%d restore actions, want 1 (none for a row of several objects)", n)
	}
}

func TestHistoryRestoreMenuItemRowLinksItsMenu(t *testing.T) {
	t.Parallel()
	g := newRestoreRig(t)
	g.hist.page = history.TimelinePage{Changes: []history.Change{
		{Kind: history.KindMenuItem, Verb: history.VerbRemoved, At: restoreAt, Label: "Contact", ObjectID: "5", Parent: "menu-1", Count: 1},
		{Kind: history.KindMenuItem, Verb: history.VerbRemoved, At: restoreAt, Label: "Orphan", ObjectID: "6", Count: 1},
	}}
	body := g.do("GET", "/admin/history", "owner-token", nil, nil).Body.String()
	if strings.Count(body, "Restore this state") != 1 || !strings.Contains(body, "kind=menu&amp;object=menu-1") {
		t.Errorf("a menu item's row must offer its menu, and only when the menu is known: %s", body)
	}
}

func TestHistoryRestoreHiddenWithoutService(t *testing.T) {
	t.Parallel()
	h := &fakeHistory{page: history.TimelinePage{Changes: []history.Change{{Kind: history.KindMenu, Verb: history.VerbChanged, At: restoreAt, Label: "Main", ObjectID: "1", Count: 1}}}}
	g := newRig(t, func(d *Deps) { d.History = h })
	if body := g.do("GET", "/admin/history", "owner-token", nil, nil).Body.String(); strings.Contains(body, "Restore this state") {
		t.Error("the action shows without a restore service")
	}
	if rec := g.do("GET", "/admin/history/restore?"+restoreQuery(history.KindMenu, "1"), "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("GET restore without a service = %d, want 404", rec.Code)
	}
}

func TestHistoryRestoreAccess(t *testing.T) {
	t.Parallel()
	g := newRestoreRig(t)
	if rec := g.do("GET", "/admin/history/restore?"+restoreQuery(history.KindMenu, "1"), "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor GET = %d, want 403", rec.Code)
	}
	if rec := g.do("POST", "/admin/history/restore", "editor-token", restoreForm(history.KindMenu, "1", nil), nil); rec.Code != 403 || len(g.fake.applied) != 0 {
		t.Errorf("editor POST = %d, applied %d, want 403 and none", rec.Code, len(g.fake.applied))
	}
	for _, q := range []string{"kind=theme_active&object=x&asof=1", "kind=menu&object=&asof=1", "kind=menu&object=1&asof=nope"} {
		if rec := g.do("GET", "/admin/history/restore?"+q, "owner-token", nil, nil); rec.Code != 400 {
			t.Errorf("GET %s = %d, want 400", q, rec.Code)
		}
	}
}

func TestHistoryRestoreKindActions(t *testing.T) {
	t.Parallel()
	for _, k := range []history.Kind{history.KindMenu, history.KindMenuItem, history.KindTerm, history.KindRedirect, history.KindSiteConfig, history.KindThemeSettings, history.KindEntitySchema, history.KindMediaMeta} {
		if _, ok := kindAction(k); !ok {
			t.Errorf("no permission for %s", k)
		}
	}
	for _, k := range []history.Kind{history.KindThemeActive, history.KindEntityPublished} {
		if _, ok := kindAction(k); ok {
			t.Errorf("%s must not be restorable here", k)
		}
	}
}

func TestHistoryRestorePageAndApply(t *testing.T) {
	t.Parallel()
	g := newRestoreRig(t)
	rec := g.do("GET", "/admin/history/restore?"+restoreQuery(history.KindMediaMeta, "m1"), "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `name="basis" value="b1"`) || !strings.Contains(body, "Main") || !strings.Contains(body, "hm-diff") {
		t.Fatalf("GET = %d: %s", rec.Code, body)
	}

	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}

	g.fake.res = historyrestore.Result{Changeset: 9, Items: 1, Forced: []string{"menu:main"}}
	rec = g.do("POST", "/admin/history/restore", "owner-token", restoreForm(history.KindMediaMeta, "m1", url.Values{"confirm": {"menu:main"}}), nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/history?kind=media&object=m1" {
		t.Fatalf("POST = %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(g.fake.applied) != 1 || g.fake.applied[0].Basis != "b1" || len(g.fake.applied[0].Confirmed) != 1 || g.fake.applied[0].User != g.owner.ID {
		t.Errorf("applied = %+v", g.fake.applied)
	}
	if len(*g.events) != 1 || (*g.events)[0].Action != "history.restore" || (*g.events)[0].Target != "media_meta:m1" || (*g.events)[0].Detail["changeset"] != int64(9) {
		t.Errorf("audit = %+v", *g.events)
	}
	if !strings.Contains(flashText(t, rec), "restored") {
		t.Errorf("flash = %q", flashText(t, rec))
	}
	if auditLabels["history.restore"] != "Earlier state restored" {
		t.Error("the audit action has no label")
	}
}

func TestHistoryRestoreRefusals(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"unconfirmed": {historyrestore.ErrUnconfirmed, "Tick the box"},
		"stale":       {historyrestore.ErrStale, "Something changed while you were looking"},
	} {
		g := newRestoreRig(t)
		g.fake.applyErr = tc.err
		g.fake.preview.Items[0].Conflict = &historyrestore.Conflict{Actor: &g.editor.ID, At: restoreAt, Count: 2}
		rec := g.do("POST", "/admin/history/restore", "owner-token", restoreForm(history.KindMenu, "m1", nil), nil)
		body := rec.Body.String()
		if rec.Code != http.StatusConflict || !strings.Contains(body, tc.want) {
			t.Errorf("%s: %d, want 409 with %q: %s", name, rec.Code, tc.want, body)
		}
		if !strings.Contains(body, "Edited since by") || !strings.Contains(body, `name="confirm" id="confirm-menu:main"`) && !strings.Contains(body, `value="menu:main"`) {
			t.Errorf("%s: the conflict and its checkbox are missing: %s", name, body)
		}
		if len(*g.events) != 0 {
			t.Errorf("%s: audited a refused restore", name)
		}
	}
}

func TestHistoryRestoreNothingToDo(t *testing.T) {
	t.Parallel()
	g := newRestoreRig(t)
	g.fake.preview, g.fake.prevErr = nil, historyrestore.ErrNothing
	rec := g.do("GET", "/admin/history/restore?"+restoreQuery(history.KindMenu, "m1"), "owner-token", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "already matches") || strings.Contains(rec.Body.String(), "<span>Restore this state</span>") {
		t.Errorf("GET = %d: want the notice and no button: %s", rec.Code, rec.Body.String())
	}
}

func TestHistoryRestoreBlocked(t *testing.T) {
	t.Parallel()
	g := newRestoreRig(t)
	g.fake.preview.Blocked = historyrestore.BlockedTooOld
	rec := g.do("GET", "/admin/history/restore?"+restoreQuery(history.KindMenu, "m1"), "owner-token", nil, nil)
	if !strings.Contains(rec.Body.String(), "older than the history") || strings.Contains(rec.Body.String(), "<span>Restore this state</span>") {
		t.Errorf("blocked page: %s", rec.Body.String())
	}
}

func TestHistoryRestoreRefusedOnBranch(t *testing.T) {
	t.Parallel()
	fake := &fakeRestorer{}
	bf, b := newFakeBranches("QA branch")
	g := newRig(t, func(d *Deps) {
		d.Branches = bf
		d.History = &fakeHistory{}
		d.HistoryRestore = fake
	})
	g.sessions.byToken["owner-token"].BranchID = &b.ID
	rec := g.do("POST", "/admin/history/restore", "owner-token", restoreForm(history.KindMenu, "m1", nil), nil)
	if rec.Code != http.StatusConflict || len(fake.applied) != 0 {
		t.Errorf("POST on a branch = %d, applied %d, want 409 and none", rec.Code, len(fake.applied))
	}
}

func TestHistoryObjectFilter(t *testing.T) {
	t.Parallel()
	g := newRestoreRig(t)
	rec := g.do("GET", "/admin/history?kind=menus&object=m1", "owner-token", nil, nil)
	if g.hist.last.Object != "m1" {
		t.Errorf("query object = %q", g.hist.last.Object)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Only this object") {
		t.Fatalf("no chip: %s", body)
	}
	i := strings.Index(body, "Only this object")
	if !strings.Contains(body[i:], `href="/admin/history?kind=menus"`) {
		t.Errorf("the chip's remove link must keep the kind: %s", body[i:])
	}
}

func TestHistoryButton(t *testing.T) {
	t.Parallel()
	fm := newFakeMenus()
	m := fm.add("Main", "header")
	g := newRig(t, func(d *Deps) {
		d.Growth.Menus = fm
		d.Growth.Pickers = fakePickers{}
		d.History = &fakeHistory{}
	})
	owner := g.do("GET", "/admin/theme/menus/"+m.ID.String(), "owner-token", nil, nil)
	if owner.Code != 200 || !strings.Contains(owner.Body.String(), "/admin/history?kind=menus&amp;object="+m.ID.String()) {
		t.Errorf("owner: %d, History button missing", owner.Code)
	}
	editor := g.do("GET", "/admin/theme/menus/"+m.ID.String(), "editor-token", nil, nil)
	if strings.Contains(editor.Body.String(), "/admin/history") {
		t.Error("an editor sees the History button")
	}
	if b := g.a.historyButton(context.Background(), "menus", "x"); b != nil {
		t.Error("a request without a role gets a button")
	}
	bare := newRig(t, func(d *Deps) { d.Growth.Menus = fm; d.Growth.Pickers = fakePickers{} })
	if strings.Contains(bare.do("GET", "/admin/theme/menus/"+m.ID.String(), "owner-token", nil, nil).Body.String(), "/admin/history") {
		t.Error("the button shows without History")
	}
}
