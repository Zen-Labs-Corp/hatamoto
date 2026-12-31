//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// TestLiveTranslations checks the batched lookup keeps published copies in the asked locales only.
func TestLiveTranslations(t *testing.T) {
	ctx := context.Background()
	svc, schemaID, _ := localeFixture(t, `{}`)
	db := newIntegrationDB(t)
	gs := NewGroupStore(db.Pool())
	mk := func(slug, locale, status string) uuid.UUID {
		t.Helper()
		e, err := svc.CreateEntity(ctx, nil, &CreateEntityInput{SchemaID: schemaID, Name: slug, Slug: slug, Locale: locale, Attributes: jsontext.Value(`{}`)})
		if err != nil {
			t.Fatalf("create %s/%s: %v", slug, locale, err)
		}
		if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_entities SET status = $2 WHERE id = $1`, e.ID, status); err != nil {
			t.Fatal(err)
		}
		return e.ID
	}
	en, fr, es := mk("a", "en", "published"), mk("a", "fr", "published"), mk("a", "es", "draft")
	lone := mk("b", "en", "published")
	if _, err := gs.Link(ctx, en, fr, es); err != nil {
		t.Fatalf("link: %v", err)
	}

	got, err := gs.LiveTranslations(ctx, []uuid.UUID{fr, en, lone}, []string{"fr", "en", "es"})
	if err != nil {
		t.Fatal(err)
	}
	for _, asked := range []uuid.UUID{en, fr} {
		sibs := got[asked]
		if len(sibs) != 2 || sibs[0].Locale != "en" || sibs[0].ID != en || sibs[1].Locale != "fr" || sibs[1].ID != fr {
			t.Errorf("translations of %s = %+v, want published en and fr", asked, sibs)
		}
	}
	if _, ok := got[lone]; ok {
		t.Errorf("an id without a group is present: %+v", got[lone])
	}
	only, err := gs.LiveTranslations(ctx, []uuid.UUID{en}, []string{"fr"})
	if err != nil || len(only[en]) != 1 || only[en][0].ID != fr {
		t.Errorf("tag filter = %+v, %v", only, err)
	}
	if empty, err := gs.LiveTranslations(ctx, nil, []string{"en"}); err != nil || len(empty) != 0 {
		t.Errorf("empty ids = %+v, %v", empty, err)
	}
}

// TestTrashedTranslationLeavesGroup checks a trashed copy no longer counts in its
// group (members, locale uniqueness, link candidates) and that restoring it
// refuses when its locale was taken meanwhile.
func TestTrashedTranslationLeavesGroup(t *testing.T) {
	ctx := context.Background()
	svc, schemaID, _ := localeFixture(t, `{}`)
	db := newIntegrationDB(t)
	gs := NewGroupStore(db.Pool())
	repo := NewPostgresEntityRepository(db)
	mk := func(slug, locale string) uuid.UUID {
		t.Helper()
		e, err := svc.CreateEntity(ctx, nil, &CreateEntityInput{SchemaID: schemaID, Name: slug, Slug: slug, Locale: locale, Attributes: jsontext.Value(`{}`)})
		if err != nil {
			t.Fatalf("create %s/%s: %v", slug, locale, err)
		}
		return e.ID
	}
	en, fr := mk("g", "en"), mk("g", "fr")
	if _, err := gs.Link(ctx, en, fr); err != nil {
		t.Fatalf("link: %v", err)
	}
	if err := repo.Trash(ctx, fr, nil); err != nil {
		t.Fatal(err)
	}
	ms, err := gs.Members(ctx, en)
	if err != nil || len(ms) != 1 || ms[0].ID != en {
		t.Fatalf("members after trash = %+v, %v; want only en", ms, err)
	}
	if got, err := gs.MembersFor(ctx, []uuid.UUID{ms[0].Group}); err != nil || len(got[ms[0].Group]) != 1 {
		t.Fatalf("MembersFor after trash = %+v, %v", got, err)
	}
	fr2 := mk("g2", "fr")
	if _, err := gs.Link(ctx, en, fr2); err != nil {
		t.Fatalf("a new fr copy must link while the old one is trashed: %v", err)
	}
	if _, err := repo.Restore(ctx, fr); !errors.Is(err, ErrLocaleTaken) {
		t.Fatalf("restore with the locale taken = %v, want ErrLocaleTaken", err)
	}
}
