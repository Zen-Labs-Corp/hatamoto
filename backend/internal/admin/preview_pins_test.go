package admin

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/previewpin"
)

// fakePins keeps pins of one preview site in memory.
type fakePins struct {
	mu      sync.Mutex
	site    uuid.UUID
	pins    []previewpin.Pin
	allowed map[uuid.UUID]bool
}

func (f *fakePins) List(_ context.Context, site uuid.UUID, resolved bool) ([]previewpin.Pin, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []previewpin.Pin
	for _, p := range f.pins {
		if p.SiteID == site && (p.ResolvedAt != nil) == resolved {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakePins) Counts(context.Context, uuid.UUID) (open, resolved int, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.pins {
		if p.ResolvedAt != nil {
			resolved++
		} else {
			open++
		}
	}
	return open, resolved, nil
}

func (f *fakePins) flip(pin uuid.UUID, to *time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.pins {
		if f.pins[i].ID == pin && (f.pins[i].ResolvedAt == nil) != (to == nil) {
			f.pins[i].ResolvedAt = to
			return true
		}
	}
	return false
}

func (f *fakePins) Resolve(_ context.Context, _, pin, _ uuid.UUID) (bool, error) {
	now := t0
	return f.flip(pin, &now), nil
}

func (f *fakePins) Reopen(_ context.Context, _, pin uuid.UUID) (bool, error) {
	return f.flip(pin, nil), nil
}

func (f *fakePins) Site(_ context.Context, site uuid.UUID) (string, bool, time.Time, error) {
	if site != f.site {
		return "", false, time.Time{}, previewpin.ErrNotFound
	}
	return "Spring relaunch", true, t0.Add(48 * time.Hour), nil
}

func (f *fakePins) SetAllowComments(_ context.Context, site uuid.UUID, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.allowed == nil {
		f.allowed = map[uuid.UUID]bool{}
	}
	f.allowed[site] = on
	return nil
}

func newFakePins() *fakePins {
	done := t0
	site := fid(80)
	return &fakePins{site: site, pins: []previewpin.Pin{
		{ID: fid(91), SiteID: site, Seq: 1, PagePath: "/services", Name: "Maria", Body: "Move this button left", CreatedAt: t0.Add(-2 * time.Hour)},
		{ID: fid(92), SiteID: site, Seq: 2, PagePath: "/about", Name: "Maria", Body: "<script>alert(1)</script>", CreatedAt: t0.Add(-24 * time.Hour)},
		{ID: fid(93), SiteID: site, Seq: 3, PagePath: "/", Name: "Sam", Body: "Done already", CreatedAt: t0.Add(-48 * time.Hour), ResolvedAt: &done},
	}}
}

func pinsRig(t *testing.T, f *fakePins) (*rig, *[]AuditEvent) {
	t.Helper()
	var mu sync.Mutex
	audits := &[]AuditEvent{}
	g := newRig(t, func(d *Deps) {
		d.PreviewSites = &fakeSites{}
		d.PreviewPins = f
		d.Audit = func(_ context.Context, e AuditEvent) {
			mu.Lock()
			*audits = append(*audits, e)
			mu.Unlock()
		}
	})
	return g, audits
}

func TestPreviewPinsPage(t *testing.T) {
	t.Parallel()
	f := newFakePins()
	g, _ := pinsRig(t, f)
	path := "/admin/preview-sites/" + f.site.String() + "/comments"
	rec := g.do("GET", path, "editor-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("editor: %d", rec.Code)
	}
	body := rec.Body.String()
	has(t, body, "Move this button left", "/services", "Maria", "Open at pin", "/-/preview/open?pin="+fid(91).String(), "Resolve", "Open", "Resolved", "_blank")
	if strings.Contains(body, "<script>alert(1)</script>") || !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("visitor text is not escaped")
	}
	if strings.Contains(body, "Done already") || strings.Contains(body, "Reopen") {
		t.Error("resolved pin on the Open tab")
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}

	done := g.do("GET", path+"?status=resolved", "editor-token", nil, nil).Body.String()
	has(t, done, "Done already", "Reopen")
	if strings.Contains(done, "Move this button left") || strings.Contains(done, ">Resolve<") {
		t.Error("open pin on the Resolved tab")
	}
}

func TestPreviewPinsAccess(t *testing.T) {
	t.Parallel()
	f := newFakePins()
	g, _ := pinsRig(t, f)
	path := "/admin/preview-sites/" + f.site.String() + "/comments"
	if rec := g.do("GET", path, "", nil, nil); rec.Code != 303 {
		t.Errorf("signed out: %d", rec.Code)
	}
	if rec := g.do("GET", "/admin/preview-sites/"+fid(99).String()+"/comments", "editor-token", nil, nil); rec.Code != 404 {
		t.Errorf("unknown site: %d", rec.Code)
	}
	bare := newRig(t, func(d *Deps) { d.PreviewSites = &fakeSites{} })
	if rec := bare.do("GET", path, "editor-token", nil, nil); rec.Code != 404 {
		t.Errorf("nil store: %d", rec.Code)
	}
	if rec := bare.do("POST", path+"/"+fid(91).String()+"/resolve", "editor-token", url.Values{}, nil); rec.Code != 404 {
		t.Errorf("nil store resolve: %d", rec.Code)
	}
}

func TestPreviewPinResolveAndReopen(t *testing.T) {
	t.Parallel()
	f := newFakePins()
	g, audits := pinsRig(t, f)
	base := "/admin/preview-sites/" + f.site.String() + "/comments/"
	rec := g.do("POST", base+fid(91).String()+"/resolve", "editor-token", url.Values{}, nil)
	if rec.Code != 303 || !strings.HasSuffix(rec.Header().Get("Location"), "/comments") {
		t.Fatalf("resolve: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(*audits) != 1 || (*audits)[0].Action != auditPreviewPinResolve || (*audits)[0].Target != fid(91).String() {
		t.Fatalf("audits = %+v", *audits)
	}
	if rec := g.do("POST", base+fid(91).String()+"/resolve", "editor-token", url.Values{}, nil); rec.Code != 303 || len(*audits) != 1 {
		t.Errorf("second resolve: %d, %d audits", rec.Code, len(*audits))
	}
	rec = g.do("POST", base+fid(91).String()+"/reopen", "editor-token", url.Values{"status": {"resolved"}}, nil)
	if rec.Code != 303 || !strings.HasSuffix(rec.Header().Get("Location"), "/comments?status=resolved") {
		t.Fatalf("reopen: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(*audits) != 2 || (*audits)[1].Action != auditPreviewPinReopen {
		t.Errorf("audits = %+v", *audits)
	}
}
