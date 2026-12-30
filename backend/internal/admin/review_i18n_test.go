package admin

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestReviewPagesFollowUserLanguage(t *testing.T) {
	r := newEditQueueRig(t)
	pseudoDefault(t, r.rig)

	body := r.get(t, "owner-token", "/admin/review", "")
	wantAll(t, body, "Changes to published content that wait for a decision.", "Changes waiting for review", "Requested by", "Waiting since", "Open")

	missing := r.do("GET", "/admin/review/99", "owner-token", nil, nil)
	if missing.Code != 404 {
		t.Fatalf("missing change = %d", missing.Code)
	}
	wantAll(t, missing.Body.String(), "Change not found", "That change does not exist, or it is no longer waiting for review.", "Back to review")

	r.rv.queue = nil
	wantAll(t, r.get(t, "owner-token", "/admin/review", ""), "Nothing is waiting for review.")
}

func TestReviewDetailFollowsUserLanguage(t *testing.T) {
	r := newEditQueueRig(t)
	pseudoDefault(t, r.rig)

	body := r.get(t, "owner-token", "/admin/review/7", "")
	wantAll(t, body, "What this change would do", "Live now", "After approval", "Your decision", "Send back", "Approve and publish")
	if !strings.Contains(body, "Author Sam") {
		t.Error("the requester name is data and must stay")
	}
	// The fixture hides the empty content field only: one unchanged field.
	if one := i18n.Format(i18ntest.Pseudo("{n} unchanged field is not shown."), i18n.N(1)); !strings.Contains(body, one) {
		t.Errorf("missing pseudo unchanged line %q", one)
	}
	if strings.Contains(body, "unchanged field is not shown") {
		t.Error("English unchanged-fields line leaked under a pack")
	}

	rec := r.post(t, nil, "send-back", url.Values{"comment": {""}})
	if rec.Code != 422 {
		t.Fatalf("send back without comment = %d", rec.Code)
	}
	wantAll(t, rec.Body.String(), "Add a comment so the author knows what to change.")

	rec = r.post(t, nil, "approve", url.Values{})
	if rec.Code != 303 && rec.Code != 302 {
		t.Fatalf("approve = %d", rec.Code)
	}
	req := httptest.NewRequest("GET", "/admin/review", nil)
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}
	f := r.a.takeFlash(httptest.NewRecorder(), req)
	if f == nil || f.Message != i18ntest.Pseudo("Approved. The change is live.") {
		t.Errorf("flash = %+v", f)
	}
}
