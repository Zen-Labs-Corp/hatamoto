//go:build integration

package history

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestLastChange(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)

	menuID := uuid.New()
	name := "snap-" + uuid.NewString()[:8]
	forgetHistory(t, db, KindMenu, menuID.String())
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, menuID) })

	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, $2, $2)`, menuID, name)
	var vf time.Time
	if err := db.Pool().QueryRow(ctx,
		`SELECT valid_from FROM hatamoto_history WHERE kind = 'menu' AND object_id = $1 AND op <> 'baseline'`,
		menuID.String()).Scan(&vf); err != nil {
		t.Fatal(err)
	}
	vf = vf.UTC()
	m := mark(t, db)

	got, ok, err := s.LastChange(ctx, vf)
	if err != nil || !ok || !got.Equal(vf) {
		t.Fatalf("LastChange(vf) = %v %v %v, want %v", got, ok, err, vf)
	}
	got, ok, err = s.LastChange(ctx, m)
	if err != nil || !ok || got.Before(vf) || got.After(m) {
		t.Fatalf("LastChange(mark) = %v %v %v, want in [%v, %v]", got, ok, err, vf, m)
	}
	got, ok, err = s.LastChange(ctx, vf.Add(-time.Microsecond))
	if err != nil {
		t.Fatal(err)
	}
	if ok && !got.Before(vf) {
		t.Fatalf("LastChange(vf-1µs) = %v, want before %v", got, vf)
	}
	if _, ok, err := s.LastChange(ctx, time.Unix(0, 0)); err != nil || ok {
		t.Fatalf("LastChange(epoch) ok=%v err=%v, want false", ok, err)
	}
}
