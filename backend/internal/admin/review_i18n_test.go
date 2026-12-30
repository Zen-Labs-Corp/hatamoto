package admin

import (
	"testing"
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
