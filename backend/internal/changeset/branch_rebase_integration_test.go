//go:build integration

package changeset

import (
	"bytes"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestRebaseBranchItemKeepsPayload(t *testing.T) {
	f := newFixture(t)
	id := f.liveEntity("rb-" + f.tag)
	cs := f.branchCS()
	by := uuid.New()
	a, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "mine"), By: by})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_entities SET version = version + 1, updated_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if c := f.branchConflictFor(cs, id); !f.hasReason(c, ConflictLiveChanged) {
		t.Fatalf("conflict = %+v, want live_changed", c)
	}
	if _, err := f.eng.RebaseBranchItem(f.ctx, cs, KindEntity, id, "9", f.entityToken(id), by); !errors.Is(err, ErrBranchStale) {
		t.Fatalf("stale token error = %v", err)
	}
	seen := f.entityToken(id)
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_entities SET version = version + 1, updated_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.eng.RebaseBranchItem(f.ctx, cs, KindEntity, id, a.Token(), seen, by); !errors.Is(err, ErrLiveMoved) {
		t.Fatalf("live moved after the compare: error = %v, want ErrLiveMoved", err)
	}
	b, err := f.eng.RebaseBranchItem(f.ctx, cs, KindEntity, id, a.Token(), f.entityToken(id), by)
	if err != nil {
		t.Fatal(err)
	}
	if b.BaseToken != f.entityToken(id) || b.BaseToken == a.BaseToken || !bytes.Equal(b.Payload, a.Payload) || b.Rev != a.Rev+1 {
		t.Fatalf("rebased = base %q rev %d, want live %q rev %d with the same payload", b.BaseToken, b.Rev, f.entityToken(id), a.Rev+1)
	}
	if b.BasedAt == nil || !b.BasedAt.After(*a.BasedAt) {
		t.Fatalf("based_at %v did not move past %v", b.BasedAt, a.BasedAt)
	}
	if c := f.branchConflictFor(cs, id); c != nil {
		t.Fatalf("conflict after keep: %+v", c)
	}
	// The editor that still holds the old revision is stale now.
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "old tab"), Token: a.Token(), By: by}); !errors.Is(err, ErrBranchStale) {
		t.Fatalf("old editor error = %v", err)
	}

	// Live deleted: nothing to re-base on.
	if _, err := f.db.Pool().Exec(f.ctx, `DELETE FROM hatamoto_entities WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.eng.RebaseBranchItem(f.ctx, cs, KindEntity, id, b.Token(), "", by); !errors.Is(err, ErrLiveGone) {
		t.Fatalf("deleted live error = %v, want ErrLiveGone", err)
	}
	if _, err := f.eng.RebaseBranchItem(f.ctx, cs, KindEntity, uuid.NewString(), "1", "", by); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no item error = %v, want ErrNotFound", err)
	}
}

func TestRebaseBranchItemRefusesNewAndClosed(t *testing.T) {
	f := newFixture(t)
	cs := f.branchCS()
	by := uuid.New()
	n, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.newEntryItem("n-"+f.tag, "new-"+f.tag, ""), By: by})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.eng.RebaseBranchItem(f.ctx, cs, KindEntity, "n-"+f.tag, n.Token(), "", by); !errors.Is(err, ErrInvalidItem) {
		t.Fatalf("new item error = %v, want ErrInvalidItem", err)
	}
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_branches SET status = 'discarded' WHERE changeset_id = $1`, cs); err != nil {
		t.Fatal(err)
	}
	if _, err := f.eng.RebaseBranchItem(f.ctx, cs, KindEntity, "n-"+f.tag, n.Token(), "", by); !errors.Is(err, ErrBranchClosed) {
		t.Fatalf("closed error = %v, want ErrBranchClosed", err)
	}
}

func TestRebaseBranchItemSettingsKey(t *testing.T) {
	f, _ := settingsFixture(t, "t-"+uuid.NewString()[:8])
	cs := f.branchCS()
	by := uuid.New()
	site := "site:company_name"
	a, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: settingSave(KindSiteSettings, site, `"Mine"`, "").Item, By: by})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_site_config SET company_name = $1`, "Moved "+uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if c := f.branchConflictFor(cs, site); !f.hasReason(c, ConflictLiveChanged) {
		t.Fatalf("conflict = %+v, want live_changed", c)
	}
	b, err := f.eng.RebaseBranchItem(f.ctx, cs, KindSiteSettings, site, a.Token(), f.liveSettingToken(KindSiteSettings, site), by)
	if err != nil {
		t.Fatal(err)
	}
	if b.BaseToken != f.liveSettingToken(KindSiteSettings, site) || b.BaseToken == a.BaseToken {
		t.Fatalf("base %q, want the live token %q", b.BaseToken, f.liveSettingToken(KindSiteSettings, site))
	}
	if c := f.branchConflictFor(cs, site); c != nil {
		t.Fatalf("conflict after keep: %+v", c)
	}
}
