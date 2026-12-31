//go:build integration

package previewsite

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"sync"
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
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	clean := func() { _, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_preview_sites`) }
	clean()
	t.Cleanup(clean)
	return New(db), db
}

func create(t *testing.T, s *Store, in CreateInput) (string, *Site) {
	t.Helper()
	if in.Name == "" {
		in.Name = "Client review"
	}
	if in.TTL == 0 {
		in.TTL = Lifetimes["7d"]
	}
	tok, x, err := s.Create(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return tok, x
}

func TestCreateResolve(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	tok, x := create(t, s, CreateInput{IncludeDrafts: true, CreatedByName: "Ann"})
	if len(tok) != TokenLen || x.TokenTail != tok[len(tok)-tailLen:] {
		t.Fatalf("token %q tail %q", tok, x.TokenTail)
	}
	got, st, err := s.Resolve(ctx, tok)
	if err != nil || st != Active || got.ID != x.ID || !got.IncludeDrafts || got.Name != "Client review" {
		t.Fatalf("resolve = %+v %v %v", got, st, err)
	}
	if _, st, _ := s.Resolve(ctx, "nope"); st != Unknown {
		t.Fatalf("wrong token state = %v", st)
	}
	if _, st, _ := s.Get(ctx, x.ID); st != Active {
		t.Fatalf("get state = %v", st)
	}
	if _, st, _ := s.Get(ctx, uuid.New()); st != Unknown {
		t.Fatalf("get unknown state = %v", st)
	}
	var stored []byte
	if err := db.Pool().QueryRow(ctx, `SELECT token_hash FROM hatamoto_preview_sites WHERE id = $1`, x.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(tok))
	if !bytes.Equal(stored, sum[:]) {
		t.Fatal("token is not stored as its sha256")
	}
}

func TestBranchID(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	bid := uuid.New()
	tok, x := create(t, s, CreateInput{BranchID: &bid})
	if x.BranchID == nil || *x.BranchID != bid {
		t.Fatalf("created branch = %v", x.BranchID)
	}
	got, _, err := s.Resolve(ctx, tok)
	if err != nil || got.BranchID == nil || *got.BranchID != bid {
		t.Fatalf("resolve branch = %+v %v", got, err)
	}
	if got, _, _ := s.Get(ctx, x.ID); got == nil || got.BranchID == nil || *got.BranchID != bid {
		t.Fatalf("get branch = %+v", got)
	}
	_, live := create(t, s, CreateInput{})
	if live.BranchID != nil {
		t.Fatalf("live site branch = %v", live.BranchID)
	}
	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[uuid.UUID]*uuid.UUID{}
	for _, l := range list {
		seen[l.ID] = l.BranchID
	}
	if b := seen[x.ID]; b == nil || *b != bid {
		t.Fatalf("list branch = %v", b)
	}
	if b, ok := seen[live.ID]; !ok || b != nil {
		t.Fatalf("list live branch = %v %v", b, ok)
	}
}

func TestAllowComments(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	_, x := create(t, s, CreateInput{})
	if got, _, err := s.Get(ctx, x.ID); err != nil || !got.AllowComments || !x.AllowComments {
		t.Fatalf("a new site has comments off: %+v %v", got, err)
	}
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_preview_sites SET allow_comments = false WHERE id = $1`, x.ID); err != nil {
		t.Fatal(err)
	}
	got, _, err := s.Get(ctx, x.ID)
	if err != nil || got.AllowComments {
		t.Fatalf("after the switch: %+v %v", got, err)
	}
}

func TestPassword(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	tok, x := create(t, s, CreateInput{Password: "s3cret-pass"})
	var h string
	if err := db.Pool().QueryRow(ctx, `SELECT password_hash FROM hatamoto_preview_sites WHERE id = $1`, x.ID).Scan(&h); err != nil {
		t.Fatal(err)
	}
	if h == "" || h == "s3cret-pass" {
		t.Fatalf("password stored as %q", h)
	}
	got, _, _ := s.Resolve(ctx, tok)
	if !got.HasPassword || !got.CheckPassword(ctx, "s3cret-pass") || got.CheckPassword(ctx, "wrong") {
		t.Fatal("password check wrong")
	}
	_, open := create(t, s, CreateInput{})
	if open.HasPassword || !open.CheckPassword(ctx, "anything") {
		t.Fatal("site without password must accept")
	}
}

func TestEnded(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	tokR, r := create(t, s, CreateInput{})
	if ok, err := s.Revoke(ctx, r.ID); err != nil || !ok {
		t.Fatalf("revoke = %v %v", ok, err)
	}
	if ok, _ := s.Revoke(ctx, r.ID); ok {
		t.Fatal("second revoke must report false")
	}
	if got, st, _ := s.Resolve(ctx, tokR); st != Ended || got == nil {
		t.Fatalf("revoked = %v %v", got, st)
	}
	tokE, e := create(t, s, CreateInput{})
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_preview_sites SET expires_at = now() - interval '1 minute' WHERE id = $1`, e.ID); err != nil {
		t.Fatal(err)
	}
	if got, st, _ := s.Resolve(ctx, tokE); st != Ended || got == nil {
		t.Fatalf("expired = %v %v", got, st)
	}
	if l, _ := s.List(ctx); len(l) != 0 {
		t.Fatalf("list of ended sites = %d", len(l))
	}
}

func TestCreateBounds(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	if _, _, err := s.Create(ctx, CreateInput{Name: "x", TTL: 2 * time.Hour}); !errors.Is(err, ErrTTL) {
		t.Fatalf("2h = %v", err)
	}
	if _, _, err := s.Create(ctx, CreateInput{Name: "  ", TTL: Lifetimes["1d"]}); !errors.Is(err, ErrName) {
		t.Fatalf("blank name = %v", err)
	}
	for i := 0; i < MaxActive; i++ {
		create(t, s, CreateInput{})
	}
	if _, _, err := s.Create(ctx, CreateInput{Name: "x", TTL: Lifetimes["1d"]}); !errors.Is(err, ErrTooMany) {
		t.Fatalf("21st = %v", err)
	}
	if n, _ := s.CountActive(ctx); n != MaxActive {
		t.Fatalf("count = %d", n)
	}
}

func TestRecordOpenFirstOnce(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	_, x := create(t, s, CreateInput{})
	first, err := s.RecordOpen(ctx, x.ID)
	if err != nil || !first {
		t.Fatalf("first = %v %v", first, err)
	}
	if first, _ := s.RecordOpen(ctx, x.ID); first {
		t.Fatal("second open must not be first")
	}
	_, y := create(t, s, CreateInput{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	firsts := 0
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if f, err := s.RecordOpen(ctx, y.ID); err == nil && f {
				mu.Lock()
				firsts++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if firsts != 1 {
		t.Fatalf("concurrent firsts = %d", firsts)
	}
	got, _, _ := s.Get(ctx, y.ID)
	if got.Opens != 2 || got.FirstOpenedAt == nil {
		t.Fatalf("opens = %d first = %v", got.Opens, got.FirstOpenedAt)
	}
}

func TestSweep(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	_, oldExp := create(t, s, CreateInput{})
	_, oldRev := create(t, s, CreateInput{})
	_, recent := create(t, s, CreateInput{})
	_, live := create(t, s, CreateInput{})
	for q, id := range map[string]uuid.UUID{
		`UPDATE hatamoto_preview_sites SET expires_at = now() - interval '2 hours' WHERE id = $1`:    oldExp.ID,
		`UPDATE hatamoto_preview_sites SET revoked_at = now() - interval '2 hours' WHERE id = $1`:    oldRev.ID,
		`UPDATE hatamoto_preview_sites SET expires_at = now() - interval '10 minutes' WHERE id = $1`: recent.ID,
	} {
		if _, err := db.Pool().Exec(ctx, q, id); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.Sweep(ctx)
	if err != nil || n != 2 {
		t.Fatalf("sweep = %d %v", n, err)
	}
	for id, want := range map[uuid.UUID]State{oldExp.ID: Unknown, oldRev.ID: Unknown, recent.ID: Ended, live.ID: Active} {
		if _, st, _ := s.Get(ctx, id); st != want {
			t.Fatalf("%s state = %v want %v", id, st, want)
		}
	}
}

func TestCreateConcurrentCap(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	for i := 0; i < MaxActive-1; i++ {
		create(t, s, CreateInput{})
	}
	start := make(chan struct{})
	results := make(chan error, 12)
	for i := 0; i < cap(results); i++ {
		go func() {
			<-start
			_, _, err := New(db).Create(ctx, CreateInput{Name: "Concurrent", TTL: Lifetimes["1d"]})
			results <- err
		}()
	}
	close(start)
	successes := 0
	for i := 0; i < cap(results); i++ {
		err := <-results
		if err == nil {
			successes++
		} else if !errors.Is(err, ErrTooMany) {
			t.Errorf("create: %v", err)
		}
	}
	if successes != 1 {
		t.Errorf("successful creates = %d, want 1", successes)
	}
	if n, err := s.CountActive(ctx); err != nil || n != MaxActive {
		t.Fatalf("active = %d, %v", n, err)
	}
	// Ended links do not consume the cap.
	sites, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Revoke(ctx, sites[0].ID); err != nil {
		t.Fatal(err)
	}
	create(t, s, CreateInput{})
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_preview_sites SET expires_at = now() - interval '1 minute' WHERE id = $1`, sites[1].ID); err != nil {
		t.Fatal(err)
	}
	create(t, s, CreateInput{})
}

func TestPasswordAttemptsPersistAcrossStores(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	tok, site := create(t, s, CreateInput{})
	other, _ := create(t, s, CreateInput{})
	now := time.Now().UTC().Truncate(time.Microsecond)
	s.now = func() time.Time { return now }
	for i := 0; i < 10; i++ {
		if ok, err := s.AllowPasswordAttempt(ctx, tok); err != nil || !ok {
			t.Fatalf("attempt %d: %v %v", i+1, ok, err)
		}
	}
	// Use a new pool as well as a new store, as another server process would.
	db, err := database.New(ctx, config.DatabaseConfig{URL: os.Getenv("DATABASE_URL"), MaxConnections: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	fresh := New(db)
	fresh.now = s.now
	if ok, err := fresh.AllowPasswordAttempt(ctx, tok); err != nil || ok {
		t.Fatalf("fresh store: %v %v", ok, err)
	}
	if ok, err := fresh.AllowPasswordAttempt(ctx, other); err != nil || !ok {
		t.Fatalf("other link: %v %v", ok, err)
	}
	now = now.Add(15*time.Minute - time.Microsecond)
	if ok, err := fresh.AllowPasswordAttempt(ctx, tok); err != nil || ok {
		t.Fatalf("before reset: %v %v", ok, err)
	}
	now = now.Add(time.Microsecond)
	if ok, err := fresh.AllowPasswordAttempt(ctx, tok); err != nil || !ok {
		t.Fatalf("window reset: %v %v", ok, err)
	}
	if _, err := s.Revoke(ctx, site.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := fresh.AllowPasswordAttempt(ctx, tok); err != nil || ok {
		t.Fatalf("revoked link: %v %v", ok, err)
	}
	if ok, err := fresh.AllowPasswordAttempt(ctx, "missing"); err != nil || ok {
		t.Fatalf("unknown link: %v %v", ok, err)
	}
}

func TestPasswordAttemptsConcurrent(t *testing.T) {
	s, db := fixture(t)
	tok, _ := create(t, s, CreateInput{})
	start := make(chan struct{})
	results := make(chan bool, 16)
	for i := 0; i < cap(results); i++ {
		go func() {
			<-start
			ok, err := New(db).AllowPasswordAttempt(context.Background(), tok)
			if err != nil {
				t.Errorf("attempt: %v", err)
			}
			results <- ok
		}()
	}
	close(start)
	allowed := 0
	for i := 0; i < cap(results); i++ {
		if <-results {
			allowed++
		}
	}
	if allowed != 10 {
		t.Fatalf("allowed = %d, want 10", allowed)
	}
}
