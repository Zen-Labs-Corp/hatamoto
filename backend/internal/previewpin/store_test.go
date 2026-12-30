//go:build integration

package previewpin

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

func fixture(t *testing.T) (*Store, *database.DB) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	db, err := database.New(context.Background(), config.DatabaseConfig{URL: dsn, MaxConnections: 8, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return New(db), db
}

// site inserts a preview site row valid for a day and removes it on cleanup.
func site(t *testing.T, db *database.DB) uuid.UUID {
	t.Helper()
	id := uuid.New()
	hash := make([]byte, 32)
	_, _ = rand.Read(hash)
	if _, err := db.Pool().Exec(context.Background(), `
		INSERT INTO hatamoto_preview_sites (id, name, token_hash, expires_at)
		VALUES ($1, 'Spring', $2, now() + interval '1 day')`, id, hash); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_preview_sites WHERE id = $1`, id)
	})
	return id
}

// user inserts a staff user and removes it on cleanup.
func user(t *testing.T, db *database.DB) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO hatamoto_users (id, email, role, name) VALUES ($1, $2, 'editor', 'U')`, id, id.String()+"@example.com"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_users WHERE id = $1`, id) })
	return id
}

func pin(siteID uuid.UUID) NewPin {
	return NewPin{SiteID: siteID, PagePath: "/services", Selector: "main>p:nth-child(2)",
		OffsetX: 0.25, OffsetY: 0.5, ViewportW: 1280, Name: "Maria", Body: "Move this button left"}
}

func TestPinSeqPerSite(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	a, b := site(t, db), site(t, db)
	for want := 1; want <= 3; want++ {
		p, _, err := s.Create(ctx, pin(a), true)
		if err != nil || p.Seq != want {
			t.Fatalf("site a pin %d: %v seq %v", want, err, p)
		}
	}
	if p, _, err := s.Create(ctx, pin(b), true); err != nil || p.Seq != 1 {
		t.Fatalf("site b first pin: %v %v", err, p)
	}
}

func TestPinCapAndResolveFreesSlot(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	id := site(t, db)
	var first *Pin
	for i := 0; i < MaxOpen; i++ {
		p, _, err := s.Create(ctx, pin(id), false)
		if err != nil {
			t.Fatalf("pin %d: %v", i+1, err)
		}
		if first == nil {
			first = p
		}
	}
	if _, _, err := s.Create(ctx, pin(id), false); !errors.Is(err, ErrTooMany) {
		t.Fatalf("201st pin: err = %v, want ErrTooMany", err)
	}
	if ok, err := s.Resolve(ctx, id, first.ID, user(t, db)); err != nil || !ok {
		t.Fatalf("resolve: %v %v", ok, err)
	}
	if p, _, err := s.Create(ctx, pin(id), false); err != nil || p.Seq != MaxOpen+1 {
		t.Fatalf("after resolve: %v %v", err, p)
	}
}

func TestPinClosedAndUnknownSite(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	exec := func(q string, id uuid.UUID) {
		t.Helper()
		if _, err := db.Pool().Exec(ctx, q, id); err != nil {
			t.Fatal(err)
		}
	}
	revoked, expired, off := site(t, db), site(t, db), site(t, db)
	exec(`UPDATE hatamoto_preview_sites SET revoked_at = now() WHERE id = $1`, revoked)
	exec(`UPDATE hatamoto_preview_sites SET expires_at = now() - interval '1 minute' WHERE id = $1`, expired)
	if err := s.SetAllowComments(ctx, off, false); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]uuid.UUID{"revoked": revoked, "expired": expired, "comments off": off} {
		if _, _, err := s.Create(ctx, pin(id), true); !errors.Is(err, ErrClosed) {
			t.Errorf("%s: err = %v, want ErrClosed", name, err)
		}
	}
	if _, _, err := s.Create(ctx, pin(uuid.New()), true); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown site: err = %v, want ErrNotFound", err)
	}
	if err := s.SetAllowComments(ctx, uuid.New(), true); !errors.Is(err, ErrNotFound) {
		t.Errorf("allow on unknown site: %v", err)
	}
}

func TestPinNotifyStamp(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	id := site(t, db)
	state := func() (pending bool) {
		t.Helper()
		if err := db.Pool().QueryRow(ctx, `SELECT notify_pending FROM hatamoto_preview_sites WHERE id = $1`, id).Scan(&pending); err != nil {
			t.Fatal(err)
		}
		return pending
	}
	if _, send, err := s.Create(ctx, pin(id), true); err != nil || send == nil || state() {
		t.Fatalf("first pin: send=%v pending=%v err=%v", send, state(), err)
	}
	if _, send, err := s.Create(ctx, pin(id), true); err != nil || send != nil || !state() {
		t.Fatalf("second pin within the hour: send=%v pending=%v err=%v", send, state(), err)
	}
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_preview_sites SET last_notified_at = now() - interval '61 minutes' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, send, err := s.Create(ctx, pin(id), true); err != nil || send == nil || state() {
		t.Fatalf("pin after 61 min: send=%v pending=%v err=%v", send, state(), err)
	}
	other := site(t, db)
	if _, send, err := s.Create(ctx, pin(other), false); err != nil || send != nil {
		t.Fatalf("mail not ready: send=%v err=%v", send, err)
	}
	var pending bool
	if err := db.Pool().QueryRow(ctx, `SELECT notify_pending FROM hatamoto_preview_sites WHERE id = $1`, other).Scan(&pending); err != nil || !pending {
		t.Errorf("mail not ready must leave the site pending: %v %v", pending, err)
	}
}

func TestPinResolveReopenListCounts(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	id := site(t, db)
	by := user(t, db)
	p1, _, _ := s.Create(ctx, pin(id), false)
	other := pin(id)
	other.PagePath = "/about"
	p2, _, _ := s.Create(ctx, other, false)
	if ok, err := s.Resolve(ctx, id, p1.ID, by); err != nil || !ok {
		t.Fatalf("resolve: %v %v", ok, err)
	}
	if ok, _ := s.Resolve(ctx, id, p1.ID, by); ok {
		t.Error("second resolve must report false")
	}
	if ok, _ := s.Resolve(ctx, uuid.New(), p2.ID, by); ok {
		t.Error("resolve through another site must report false")
	}
	if o, r, err := s.Counts(ctx, id); err != nil || o != 1 || r != 1 {
		t.Errorf("counts = %d/%d %v", o, r, err)
	}
	if open, _ := s.List(ctx, id, false); len(open) != 1 || open[0].ID != p2.ID {
		t.Errorf("open list = %+v", open)
	}
	if done, _ := s.List(ctx, id, true); len(done) != 1 || done[0].ID != p1.ID {
		t.Errorf("resolved list = %+v", done)
	}
	if page, _ := s.ListPage(ctx, id, "/services"); len(page) != 0 {
		t.Errorf("resolved pin listed on its page: %+v", page)
	}
	if ok, err := s.Reopen(ctx, id, p1.ID); err != nil || !ok {
		t.Fatalf("reopen: %v %v", ok, err)
	}
	if page, _ := s.ListPage(ctx, id, "/services"); len(page) != 1 || page[0].ID != p1.ID {
		t.Errorf("page pins = %+v", page)
	}
	if got, err := s.Get(ctx, p1.ID); err != nil || got.Name != "Maria" || got.ResolvedAt != nil {
		t.Errorf("get = %+v %v", got, err)
	}
	if _, err := s.Get(ctx, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("get unknown: %v", err)
	}
	name, active, _, err := s.Site(ctx, id)
	if err != nil || name != "Spring" || !active {
		t.Errorf("site = %q %v %v", name, active, err)
	}
}

func TestPinsDieWithSite(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	id := site(t, db)
	if _, _, err := s.Create(ctx, pin(id), false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, `DELETE FROM hatamoto_preview_sites WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_preview_pins WHERE site_id = $1`, id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("pins left after site delete: %d %v", n, err)
	}
}

func TestListPageClosedSite(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	live, revoked, expired, off := site(t, db), site(t, db), site(t, db), site(t, db)
	for _, id := range []uuid.UUID{live, revoked, expired, off} {
		if _, _, err := s.Create(ctx, pin(id), false); err != nil {
			t.Fatal(err)
		}
	}
	for q, id := range map[string]uuid.UUID{
		`UPDATE hatamoto_preview_sites SET revoked_at = now() WHERE id = $1`:                       revoked,
		`UPDATE hatamoto_preview_sites SET expires_at = now() - interval '1 minute' WHERE id = $1`: expired,
		`UPDATE hatamoto_preview_sites SET allow_comments = false WHERE id = $1`:                   off,
	} {
		if _, err := db.Pool().Exec(ctx, q, id); err != nil {
			t.Fatal(err)
		}
	}
	if pins, err := s.ListPage(ctx, live, "/services"); err != nil || len(pins) != 1 {
		t.Fatalf("live site: %d pins, %v", len(pins), err)
	}
	for name, id := range map[string]uuid.UUID{"revoked": revoked, "expired": expired, "comments off": off} {
		if _, err := s.ListPage(ctx, id, "/services"); !errors.Is(err, ErrClosed) {
			t.Errorf("%s: err = %v, want ErrClosed", name, err)
		}
	}
	if _, err := s.ListPage(ctx, uuid.New(), "/services"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown site: err = %v, want ErrNotFound", err)
	}
}
