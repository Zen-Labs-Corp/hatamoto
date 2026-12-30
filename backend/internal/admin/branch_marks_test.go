package admin

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
)

func TestBranchListMarks(t *testing.T) {
	c, fake, b, fm, fr := branchGrowthRig(t)
	menu := fm.add("Main", "header")
	rd := fr.add("/old", "/new", 301)
	newID := uuid.New()
	fake.items[b.ID] = []changeset.BranchItem{
		{Kind: changeset.KindEntity, Op: changeset.OpUpsert, TargetID: fid(11).String(), Rev: 1},
		{Kind: changeset.KindEntity, Op: changeset.OpDelete, TargetID: fid(13).String(), Rev: 1},
		{Kind: changeset.KindEntity, Op: changeset.OpUpsert, SourceKey: newKeyPrefix + newID.String(), Rev: 1,
			Payload: []byte(`{"schema":"service","name":"Brand new service","slug":"brand-new","status":"draft"}`)},
		{Kind: changeset.KindTerm, Op: changeset.OpUpsert, TargetID: fid(32).String(), Rev: 1},
		{Kind: changeset.KindMenu, Op: changeset.OpUpsert, TargetID: menu.ID.String(), Rev: 1},
		{Kind: changeset.KindRedirect, Op: changeset.OpUpsert, TargetID: rd.ID.String(), Rev: 1},
	}
	get := func(path string) string {
		t.Helper()
		rec := c.do(http.MethodGet, path, "owner-token", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, rec.Code)
		}
		return rec.Body.String()
	}
	body := get("/admin/entities?type=service&status=")
	for _, want := range []string{"Changed on branch", "New on branch", "Brand new service", "/admin/entities/" + newID.String(), "Deleted on branch", "(on branch QA branch)"} {
		if !strings.Contains(body, want) {
			t.Errorf("entities list lacks %q", want)
		}
	}
	for _, p := range []string{"/admin/settings/taxonomies?kind=category", "/admin/theme/menus", "/admin/settings/redirects"} {
		if body := get(p); !strings.Contains(body, "Changed on branch") {
			t.Errorf("GET %s lacks the Changed on branch mark", p)
		}
	}

	// Off a branch: no marks, no column.
	c.sessions.byToken["owner-token"].BranchID = nil
	for _, p := range []string{"/admin/entities?type=service", "/admin/settings/taxonomies?kind=category", "/admin/theme/menus", "/admin/settings/redirects"} {
		if body := get(p); strings.Contains(body, "on branch") {
			t.Errorf("GET %s off a branch shows a branch mark", p)
		}
	}
}
