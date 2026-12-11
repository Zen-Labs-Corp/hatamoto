package admin

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// openRig is the package rig with a form store and an entity store holding one
// submission and one entry.
func openRig(t *testing.T) (g *rig, sid, fid string, eid string) {
	t.Helper()
	g, _, _ = newPackageRig(t)
	ff := newFakeForms()
	fm := ff.addForm("Requests")
	sub := ff.addSub(fm, "new", time.Now(), map[string]any{"name": "Jane Doe"})
	fe := newFakeEntities()
	sc := fe.addSchema(1, "Page", "page", `{"type":"object","properties":{}}`, `{}`, false)
	e := fe.addEntity(2, sc, "About", "about", entity.StatusPublished, `{}`, t0)
	g.a.deps.Growth.Forms = ff
	g.a.deps.Content.Entities = fe
	return g, sub.ID.String(), fm.ID.String(), e.ID.String()
}

func openAdminReq(screen, id string) map[string]any {
	return map[string]any{"op": "admin.open", "screen": screen, "id": id}
}

func TestBridgeOpenAdminSubmission(t *testing.T) {
	t.Parallel()
	g, sid, fid, _ := openRig(t)
	for _, tok := range []string{"owner-token", "editor-token"} {
		rec := bridge(g, "board", tok, openAdminReq("form.submission", sid))
		var out struct {
			OK  bool   `json:"ok"`
			URL string `json:"url"`
		}
		if rec.Code != 200 || jsonx.Unmarshal(rec.Body.Bytes(), &out) != nil || !out.OK {
			t.Fatalf("%s: %d %s", tok, rec.Code, rec.Body.String())
		}
		if want := "/admin/forms/design/" + fid + "/submissions?s=" + sid; out.URL != want {
			t.Errorf("%s: url %q, want %q", tok, out.URL, want)
		}
	}
}

func TestBridgeOpenAdminEntity(t *testing.T) {
	t.Parallel()
	g, _, _, eid := openRig(t)
	rec := bridge(g, "board", "editor-token", openAdminReq("entity.edit", eid))
	var out struct {
		OK  bool   `json:"ok"`
		URL string `json:"url"`
	}
	if rec.Code != 200 || jsonx.Unmarshal(rec.Body.Bytes(), &out) != nil || !out.OK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if want := "/admin/entities/" + eid + "/edit"; out.URL != want {
		t.Errorf("url %q, want %q", out.URL, want)
	}
}

func TestBridgeOpenAdminRefusals(t *testing.T) {
	t.Parallel()
	g, _, _, _ := openRig(t)

	rec := bridge(g, "board", "owner-token", openAdminReq("settings", uuid.NewString()))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "unknown screen") {
		t.Errorf("unknown screen: %d %s", rec.Code, rec.Body.String())
	}

	var first string
	for name, req := range map[string]map[string]any{
		"missing submission": openAdminReq("form.submission", uuid.NewString()),
		"missing entity":     openAdminReq("entity.edit", uuid.NewString()),
		"not a uuid":         openAdminReq("entity.edit", "7"),
		"empty id":           openAdminReq("form.submission", ""),
	} {
		rec := bridge(g, "board", "owner-token", req)
		if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"permission_denied"`) || !strings.Contains(rec.Body.String(), openRefusal) {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "url") {
			t.Errorf("%s: a refusal carries an address: %s", name, rec.Body.String())
		}
		if first == "" {
			first = rec.Body.String()
		} else if rec.Body.String() != first {
			t.Errorf("%s: the refusal differs: %s vs %s", name, rec.Body.String(), first)
		}
	}

	// Not another role's page.
	if rec := bridge(g, "ownerui", "editor-token", openAdminReq("entity.edit", uuid.NewString())); rec.Code != 404 {
		t.Errorf("editor on an owner-only page: %d", rec.Code)
	}
}

func TestAdminTargetRoleRefused(t *testing.T) {
	t.Parallel()
	g, sid, _, eid := openRig(t)
	ctx := context.WithValue(context.Background(), userKey, &CurrentUser{ID: uuid.NewString(), Email: "c@example.com", Role: "contributor"})

	if _, known, ok := g.a.adminTarget(ctx, "form.submission", sid); !known || ok {
		t.Errorf("contributor on a submission: known=%v ok=%v", known, ok)
	}
	// A published entry is not a contributor's to edit (own drafts only).
	if _, known, ok := g.a.adminTarget(ctx, "entity.edit", eid); !known || ok {
		t.Errorf("contributor on a published entry: known=%v ok=%v", known, ok)
	}
	if _, known, _ := g.a.adminTarget(ctx, "nope", eid); known {
		t.Error("an unknown screen reads as known")
	}
	owner := context.WithValue(context.Background(), userKey, &CurrentUser{ID: g.owner.ID.String(), Role: "owner"})
	if _, _, ok := g.a.adminTarget(owner, "form.submission", sid); !ok {
		t.Error("owner refused a submission")
	}
}
