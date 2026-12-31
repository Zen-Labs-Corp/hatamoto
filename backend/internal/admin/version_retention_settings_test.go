package admin

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
)

type fakeVersionRetention struct {
	keep       int
	saved      []int
	years      *int
	yearsSaved []*int
}

func (f *fakeVersionRetention) HistoryYears(context.Context) (*int, error) { return f.years, nil }
func (f *fakeVersionRetention) SetHistoryYears(_ context.Context, y *int) error {
	f.yearsSaved = append(f.yearsSaved, y)
	f.years = y
	return nil
}

func (f *fakeVersionRetention) Keep(context.Context) (int, error) { return f.keep, nil }
func (f *fakeVersionRetention) SetKeep(_ context.Context, n int) error {
	f.saved = append(f.saved, n)
	f.keep = n
	return nil
}

func newVersionRetentionRig(t *testing.T, svc *fakeVersionRetention) *perfRig {
	t.Helper()
	p := newPerfRig(t, nil)
	p.a.deps.VersionRetention = svc
	p.a.deps.Trash = &fakeTrash{}
	return p
}

const versionRetentionURL = "/admin/settings/versions"

func TestVersionRetentionPage(t *testing.T) {
	t.Parallel()

	p := newVersionRetentionRig(t, &fakeVersionRetention{keep: 50})
	rec := p.do("GET", versionRetentionURL, "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	for _, want := range []string{`value="50"`, `min="10"`, `max="500"`, `name="history"`, `name="years"`, `min="1"`, `max="100"`, "Keep published history", "Draft versions to keep per item"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if !strings.Contains(body, `value="forever" checked`) || strings.Contains(body, `value="years" checked`) {
		t.Error("Forever is not the default choice")
	}
	if strings.Contains(body, "30 days") {
		t.Error("page still says 30 days")
	}
	compareGolden(t, "pages/settings-versions.html", normalizePage(body))
}

func TestVersionRetentionHistoryYears(t *testing.T) {
	t.Parallel()

	svc := &fakeVersionRetention{keep: 50}
	p := newVersionRetentionRig(t, svc)
	rec := p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {"50"}, "history": {"years"}, "years": {"5"}}, nil)
	if rec.Code != 303 {
		t.Fatalf("save = %d", rec.Code)
	}
	if len(svc.yearsSaved) != 1 || svc.yearsSaved[0] == nil || *svc.yearsSaved[0] != 5 || len(svc.saved) != 0 {
		t.Fatalf("saved years %v, keep %v", svc.yearsSaved, svc.saved)
	}
	if len(p.events) != 1 || p.events[0].Action != "history.retention" || p.events[0].Detail["old"] != "forever" || p.events[0].Detail["new"] != 5 {
		t.Fatalf("audit = %+v", p.events)
	}
	body := p.do("GET", versionRetentionURL, "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `value="years" checked`) || !strings.Contains(body, `value="5"`) {
		t.Error("the saved cap is not shown again")
	}

	// Back to forever; the years field is ignored.
	if rec := p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {"50"}, "history": {"forever"}, "years": {"junk"}}, nil); rec.Code != 303 {
		t.Fatalf("forever save = %d", rec.Code)
	}
	if svc.years != nil || len(p.events) != 2 || p.events[1].Detail["new"] != "forever" || p.events[1].Detail["old"] != 5 {
		t.Fatalf("years %v, audit %+v", svc.years, p.events)
	}
	// A form without the history field keeps a stored cap.
	svc.years = ptr(5)
	n := len(svc.yearsSaved)
	if rec := p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {"50"}}, nil); rec.Code != 303 {
		t.Fatalf("keep-only save = %d", rec.Code)
	}
	if len(svc.yearsSaved) != n || svc.years == nil || *svc.years != 5 {
		t.Fatalf("a post without history reset the cap: %v saved %v", svc.years, svc.yearsSaved)
	}
	svc.years = nil
	// Unchanged: nothing saved, nothing audited.
	p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {"50"}, "history": {"forever"}}, nil)
	if len(svc.yearsSaved) != 2 || len(p.events) != 2 {
		t.Errorf("an unchanged cap was saved or audited: %v %d", svc.yearsSaved, len(p.events))
	}
}

func TestVersionRetentionHistoryYearsValidation(t *testing.T) {
	t.Parallel()

	for _, y := range []string{"0", "101", "abc", ""} {
		svc := &fakeVersionRetention{keep: 50}
		p := newVersionRetentionRig(t, svc)
		rec := p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {"80"}, "history": {"years"}, "years": {y}}, nil)
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), "Enter a number of years from 1 to 100.") {
			t.Errorf("%q: %d, want a field error", y, rec.Code)
		}
		if len(svc.saved) != 0 || len(svc.yearsSaved) != 0 || len(p.events) != 0 {
			t.Errorf("%q: an invalid form was partly saved", y)
		}
	}
	// Both fields wrong: both messages.
	p := newVersionRetentionRig(t, &fakeVersionRetention{keep: 50})
	body := p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {"1"}, "history": {"years"}, "years": {"0"}}, nil).Body.String()
	if !strings.Contains(body, "Enter a number from 10 to 500.") || !strings.Contains(body, "Enter a number of years from 1 to 100.") {
		t.Error("summary lacks one of the errors")
	}
}

func TestVersionRetentionSave(t *testing.T) {
	t.Parallel()

	svc := &fakeVersionRetention{keep: 20}
	p := newVersionRetentionRig(t, svc)
	rec := p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {" 80 "}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != versionRetentionURL {
		t.Fatalf("save = %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if len(svc.saved) != 1 || svc.saved[0] != 80 {
		t.Fatalf("saved = %v", svc.saved)
	}
	if len(p.events) != 1 || p.events[0].Action != "entity-versions.limit" || p.events[0].Detail["old"] != 20 || p.events[0].Detail["new"] != 80 {
		t.Fatalf("audit = %+v", p.events)
	}
	if body := p.do("GET", versionRetentionURL, "owner-token", nil, nil).Body.String(); !strings.Contains(body, `value="80"`) {
		t.Error("the saved value is not shown again")
	}

	// The same value again changes nothing and writes no audit row.
	if rec := p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {"80"}}, nil); rec.Code != 303 {
		t.Fatalf("repeat save = %d", rec.Code)
	}
	if len(svc.saved) != 1 || len(p.events) != 1 {
		t.Errorf("an unchanged value was saved or audited: %v %d", svc.saved, len(p.events))
	}
}

func TestVersionRetentionValidation(t *testing.T) {
	t.Parallel()

	for _, v := range []string{"9", "501", "abc", "", "1.5"} {
		svc := &fakeVersionRetention{keep: 50}
		p := newVersionRetentionRig(t, svc)
		rec := p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {v}}, nil)
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), "Enter a number from 10 to 500.") {
			t.Errorf("%q: %d, want a field error", v, rec.Code)
		}
		if len(svc.saved) != 0 || len(p.events) != 0 {
			t.Errorf("%q: an invalid value was saved or audited", v)
		}
	}
}

func TestVersionRetentionOwnerOnly(t *testing.T) {
	t.Parallel()

	svc := &fakeVersionRetention{keep: 50}
	p := newVersionRetentionRig(t, svc)
	if rec := p.do("GET", versionRetentionURL, "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor GET = %d", rec.Code)
	}
	if rec := p.do("POST", versionRetentionURL, "editor-token", url.Values{"keep": {"80"}}, nil); rec.Code != 403 {
		t.Errorf("editor POST = %d", rec.Code)
	}
	if len(svc.saved) != 0 || len(p.events) != 0 {
		t.Error("a refused request reached the service")
	}
}

func TestVersionRetentionUnavailable(t *testing.T) {
	t.Parallel()

	p := newPerfRig(t, nil)
	if rec := p.do("GET", versionRetentionURL, "owner-token", nil, nil); rec.Code != 503 {
		t.Errorf("GET without service = %d", rec.Code)
	}
}

func TestVersionRetentionTrashDays(t *testing.T) {
	t.Parallel()

	p := newVersionRetentionRig(t, &fakeVersionRetention{keep: 50})
	trashSvc := p.a.deps.Trash.(*fakeTrash)
	body := p.do("GET", versionRetentionURL, "owner-token", nil, nil).Body.String()
	for _, want := range []string{`name="trash_days"`, `value="30"`, "Keep trashed items for", "Days, 1 to 365."} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	rec := p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {"50"}, "trash_days": {"7"}}, nil)
	if rec.Code != 303 || trashSvc.days != 7 {
		t.Fatalf("save = %d, days = %d", rec.Code, trashSvc.days)
	}
	if len(p.events) != 1 || p.events[0].Action != "trash.retention" || p.events[0].Detail["old"] != 30 || p.events[0].Detail["new"] != 7 {
		t.Errorf("audit = %+v", p.events)
	}
	// A form without the field keeps the stored value and audits nothing more.
	if rec := p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {"60"}}, nil); rec.Code != 303 || trashSvc.days != 7 || len(p.events) != 2 {
		t.Errorf("form without the field: %d days=%d events=%d", rec.Code, trashSvc.days, len(p.events))
	}
}

func TestVersionRetentionTrashDaysValidation(t *testing.T) {
	t.Parallel()

	for _, v := range []string{"0", "366", "x", ""} {
		p := newVersionRetentionRig(t, &fakeVersionRetention{keep: 50})
		rec := p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {"50"}, "trash_days": {v}}, nil)
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), "Enter a number of days from 1 to 365.") {
			t.Errorf("%q: %d, want a field error", v, rec.Code)
		}
		if got := p.a.deps.Trash.(*fakeTrash).called(); len(got) != 0 || len(p.events) != 0 {
			t.Errorf("%q: saved %v or audited %d", v, got, len(p.events))
		}
	}
}

func TestVersionRetentionWithoutTrash(t *testing.T) {
	t.Parallel()

	svc := &fakeVersionRetention{keep: 50}
	p := newVersionRetentionRig(t, svc)
	p.a.deps.Trash = nil
	if body := p.do("GET", versionRetentionURL, "owner-token", nil, nil).Body.String(); strings.Contains(body, "trash_days") {
		t.Error("the Trash row shows without a Trash service")
	}
	if rec := p.do("POST", versionRetentionURL, "owner-token", url.Values{"keep": {"80"}, "trash_days": {"0"}}, nil); rec.Code != 303 || len(svc.saved) != 1 {
		t.Errorf("save without Trash = %d, saved %v", rec.Code, svc.saved)
	}
}
