//go:build integration

package menu

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/database"
)

// emptyMenus is a content source in which menus and menu items have no rows.
type emptyMenus struct{}

func (emptyMenus) At() (time.Time, bool) { return time.Time{}, true }
func (emptyMenus) ReadOnly() bool        { return true }
func (emptyMenus) Relation(table string) string {
	return "SELECT * FROM public." + table + " WHERE false"
}
func (emptyMenus) Tables() []string { return []string{"hatamoto_menus", "hatamoto_menu_items"} }
func (emptyMenus) Memo(_ string, build func() (any, error)) (any, error) {
	return build()
}

func TestMenuReadsShadowed(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pcfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.NewWithConfig(ctx, pcfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	repo := NewPostgresRepository(db)

	sfx := uuid.NewString()[:8]
	loc := "shadow-" + sfx
	m, err := repo.CreateMenu(ctx, &CreateMenuInput{Name: "shadow", Slug: "shadow-" + sfx, Location: &loc})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.DeleteMenu(ctx, m.ID) })

	got, err := repo.GetMenusWithItemsByLocations(ctx, []string{loc})
	if err != nil || len(got) != 1 {
		t.Fatalf("live = %v, %v; want the seeded menu", got, err)
	}
	got, err = repo.GetMenusWithItemsByLocations(contentsource.With(ctx, emptyMenus{}), []string{loc})
	if err != nil || len(got) != 0 {
		t.Fatalf("as-of = %v, %v; want none", got, err)
	}
}
