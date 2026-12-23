package admin

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
)

type fakeMediaLimits struct {
	cur   MediaLimits
	saved [][2]*int
}

func (f *fakeMediaLimits) MediaLimits(context.Context) (MediaLimits, error) { return f.cur, nil }
func (f *fakeMediaLimits) SetMediaLimits(_ context.Context, doc, av *int) error {
	f.saved = append(f.saved, [2]*int{doc, av})
	f.cur.DocMB, f.cur.AVMB = doc, av
	return nil
}

func newMediaLimitsRig(t *testing.T, svc *fakeMediaLimits) *perfRig {
	t.Helper()
	p := newPerfRig(t, nil)
	p.a.deps.MediaLimits = svc
	return p
}

func newFakeMediaLimits() *fakeMediaLimits {
	return &fakeMediaLimits{cur: MediaLimits{DocDefaultMB: 50, AVDefaultMB: 300, DocMaxMB: 100, AVMaxMB: 300}}
}

const mediaLimitsURL = "/admin/settings/media-limits"

func TestMediaLimitsPage(t *testing.T) {
	t.Parallel()

	p := newMediaLimitsRig(t, newFakeMediaLimits())
	rec := p.do("GET", mediaLimitsURL, "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	for _, want := range []string{"Upload size limits", "Documents and images (MB)", "Audio and video (MB)", `placeholder="50"`, "Host maximum 100 MB.", "Host maximum 300 MB."} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}

func TestMediaLimitsSave(t *testing.T) {
	t.Parallel()

	svc := newFakeMediaLimits()
	p := newMediaLimitsRig(t, svc)
	rec := p.do("POST", mediaLimitsURL, "owner-token", url.Values{"documents_mb": {" 80 "}, "av_mb": {""}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != mediaLimitsURL {
		t.Fatalf("save = %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if len(svc.saved) != 1 || svc.saved[0][0] == nil || *svc.saved[0][0] != 80 || svc.saved[0][1] != nil {
		t.Fatalf("saved = %v", svc.saved)
	}
	if len(p.events) != 1 || p.events[0].Action != "media.limits" {
		t.Fatalf("audit = %+v", p.events)
	}
	if body := p.do("GET", mediaLimitsURL, "owner-token", nil, nil).Body.String(); !strings.Contains(body, `value="80"`) {
		t.Error("the saved value is not shown again")
	}

	// The same values again change nothing and write no audit row.
	if rec := p.do("POST", mediaLimitsURL, "owner-token", url.Values{"documents_mb": {"80"}}, nil); rec.Code != 303 {
		t.Fatalf("repeat save = %d", rec.Code)
	}
	if len(svc.saved) != 1 || len(p.events) != 1 {
		t.Errorf("an unchanged value was saved or audited: %d %d", len(svc.saved), len(p.events))
	}

	// Empty clears back to the default.
	if rec := p.do("POST", mediaLimitsURL, "owner-token", url.Values{"documents_mb": {""}, "av_mb": {""}}, nil); rec.Code != 303 {
		t.Fatalf("clear = %d", rec.Code)
	}
	if len(svc.saved) != 2 || svc.saved[1][0] != nil || svc.saved[1][1] != nil {
		t.Errorf("clear saved = %v", svc.saved)
	}
}

func TestMediaLimitsValidation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		form url.Values
		want string
	}{
		{"above the host maximum", url.Values{"documents_mb": {"200"}}, "Enter a whole number from 1 to 100, or leave it empty for the default (50 MB)."},
		{"zero", url.Values{"documents_mb": {"0"}}, "Enter a whole number from 1 to 100"},
		{"text", url.Values{"documents_mb": {"abc"}}, "Enter a whole number from 1 to 100"},
		{"av above the host maximum", url.Values{"av_mb": {"301"}}, "Enter a whole number from 1 to 300"},
		{"av below documents", url.Values{"documents_mb": {"80"}, "av_mb": {"20"}}, "Audio and video cannot be lower than documents and images."},
		{"av below the default documents", url.Values{"av_mb": {"20"}}, "Audio and video cannot be lower than documents and images."},
	}
	for _, c := range cases {
		svc := newFakeMediaLimits()
		p := newMediaLimitsRig(t, svc)
		rec := p.do("POST", mediaLimitsURL, "owner-token", c.form, nil)
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d, want a field error %q", c.name, rec.Code, c.want)
		}
		if len(svc.saved) != 0 || len(p.events) != 0 {
			t.Errorf("%s: an invalid value was saved or audited", c.name)
		}
	}
}

func TestMediaLimitsOwnerOnly(t *testing.T) {
	t.Parallel()

	svc := newFakeMediaLimits()
	p := newMediaLimitsRig(t, svc)
	if rec := p.do("GET", mediaLimitsURL, "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor GET = %d", rec.Code)
	}
	if rec := p.do("POST", mediaLimitsURL, "editor-token", url.Values{"documents_mb": {"80"}}, nil); rec.Code != 403 {
		t.Errorf("editor POST = %d", rec.Code)
	}
	if len(svc.saved) != 0 || len(p.events) != 0 {
		t.Error("a refused request reached the service")
	}
}

func TestMediaLimitsUnavailable(t *testing.T) {
	t.Parallel()

	p := newPerfRig(t, nil)
	if rec := p.do("GET", mediaLimitsURL, "owner-token", nil, nil); rec.Code != 503 {
		t.Errorf("GET without service = %d", rec.Code)
	}
}
