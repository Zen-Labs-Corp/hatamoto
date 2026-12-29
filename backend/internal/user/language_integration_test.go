//go:build integration

package user

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/database"
)

func TestSetLanguage(t *testing.T) {
	r, _ := accessRig(t)
	u := accessUser(t, r, RoleEditor, nil)
	ctx := database.WithSuperadmin(context.Background())

	got := func() *string {
		t.Helper()
		g, err := r.GetByID(ctx, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return g.Language
	}
	if got() != nil {
		t.Fatal("a new user has a language")
	}
	if err := r.SetLanguage(ctx, u.ID, "en-xa"); err != nil {
		t.Fatal(err)
	}
	if l := got(); l == nil || *l != "en-XA" {
		t.Fatalf("language = %v, want en-XA", l)
	}
	if err := r.SetLanguage(ctx, u.ID, "not a tag!"); !errors.Is(err, ErrInvalidLanguage) {
		t.Fatalf("invalid tag err = %v", err)
	}
	if l := got(); l == nil || *l != "en-XA" {
		t.Fatalf("invalid tag changed the value: %v", l)
	}
	if err := r.SetLanguage(ctx, u.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got() != nil {
		t.Fatal(`SetLanguage("") did not clear the language`)
	}
	if err := r.SetLanguage(ctx, uuid.New(), "en-XA"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("unknown id err = %v", err)
	}
}
