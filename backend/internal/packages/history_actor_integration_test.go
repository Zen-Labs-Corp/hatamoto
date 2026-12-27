//go:build integration

package packages

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
)

// openThemeSettingsActor returns changed_by of the open theme_settings history
// row of the rig theme.
func (r *rig) openThemeSettingsActor() *uuid.UUID {
	r.t.Helper()
	var got *uuid.UUID
	err := r.pool.QueryRow(context.Background(), `SELECT changed_by FROM hatamoto_history
		WHERE kind = 'theme_settings' AND object_id = 'sunrise' AND valid_to IS NULL`).Scan(&got)
	if err != nil {
		r.t.Fatalf("open theme_settings history row: %v", err)
	}
	return got
}

// A theme settings save by a signed-in user stamps that user on the history
// row; a save with no user on the context records none. The admin route
// passes the request context, which the admin auth middleware stamps; that
// chain is covered by the server's TestHistoryActor_AdminSettingsSave_Integration.
func TestHistoryActor_ThemeSettings_Integration(t *testing.T) {
	r := asOfRig(t)
	r.installVersioned("1.0.0")
	actor := uuid.New()

	ctx := database.WithUser(context.Background(), actor)
	if errs, err := r.mgr.SaveThemeSettings(ctx, "sunrise", map[string]any{"accent": "#123456"}); err != nil || len(errs) != 0 {
		t.Fatal(errs, err)
	}
	if got := r.openThemeSettingsActor(); got == nil || *got != actor {
		t.Fatalf("changed_by = %v, want %s", got, actor)
	}

	r.saveAccent("#654321")
	if got := r.openThemeSettingsActor(); got != nil {
		t.Fatalf("background changed_by = %s, want NULL", got)
	}
}
