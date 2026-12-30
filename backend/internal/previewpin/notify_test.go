//go:build integration

package previewpin

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestClaimDigest(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	id := site(t, db)
	if _, _, err := s.Create(ctx, pin(id), true); err != nil { // mailed now
		t.Fatal(err)
	}
	if _, _, err := s.Create(ctx, pin(id), true); err != nil { // pending
		t.Fatal(err)
	}
	has := func(due []Due) *Due {
		for i := range due {
			if due[i].SiteID == id {
				return &due[i]
			}
		}
		return nil
	}
	due, err := s.ClaimDigest(ctx)
	if err != nil || has(due) != nil {
		t.Fatalf("stamped moments ago must not be claimed: %v %v", has(due), err)
	}
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_preview_sites SET last_notified_at = now() - interval '10 minutes' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if due, _ := s.ClaimDigest(ctx); has(due) != nil {
		t.Fatal("stamped 10 minutes ago must not be claimed")
	}
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_preview_sites SET last_notified_at = now() - interval '61 minutes' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_preview_pins SET created_at = now() - interval '90 minutes' WHERE site_id = $1 AND seq = 1`, id); err != nil {
		t.Fatal(err)
	}
	due, err = s.ClaimDigest(ctx)
	d := has(due)
	if err != nil || d == nil || d.NewPins != 1 || d.FirstPage != "/services" {
		t.Fatalf("claim = %+v %v", d, err)
	}
	if due, _ := s.ClaimDigest(ctx); has(due) != nil {
		t.Fatal("a claimed site must not be claimed again")
	}
}

func TestClaimDigestOnce(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	id := site(t, db)
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_preview_sites SET notify_pending = true WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	got := 0
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			due, err := s.ClaimDigest(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			for _, d := range due {
				if d.SiteID == id {
					mu.Lock()
					got++
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	if got != 1 {
		t.Fatalf("site claimed %d times, want 1", got)
	}
}

func TestClaimDigestSkipsEndedSites(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	id := site(t, db)
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_preview_sites SET notify_pending = true, revoked_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	due, _ := s.ClaimDigest(ctx)
	for _, d := range due {
		if d.SiteID == id {
			t.Fatal("revoked site claimed")
		}
	}
}

func TestMarkPending(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	id := site(t, db)
	if err := s.MarkPending(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	var pending bool
	if err := db.Pool().QueryRow(ctx, `SELECT notify_pending FROM hatamoto_preview_sites WHERE id = $1`, id).Scan(&pending); err != nil || !pending {
		t.Fatalf("pending = %v %v", pending, err)
	}
}

// clockAt moves the store's clock to base+d.
func clockAt(s *Store, base time.Time, d time.Duration) {
	s.now = func() time.Time { return base.Add(d) }
}

func TestFailedImmediateMailIsCountedByDigest(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	id := site(t, db)
	base := time.Now().UTC().Truncate(time.Microsecond)
	clockAt(s, base, 0)
	_, mail, err := s.Create(ctx, pin(id), true)
	if err != nil || mail == nil || mail.Count != 1 {
		t.Fatalf("create: %+v %v", mail, err)
	}
	// The send failed: the site goes back to the digest.
	if err := s.MarkPending(ctx, id, mail.Since); err != nil {
		t.Fatal(err)
	}
	clockAt(s, base, 61*time.Minute)
	due, err := s.ClaimDigest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range due {
		if d.SiteID == id {
			if d.NewPins != 1 || d.FirstPage != "/services" {
				t.Fatalf("digest = %+v, want the failed pin counted", d)
			}
			return
		}
	}
	t.Fatal("the site was not claimed by the digest")
}

func TestImmediateMailCountsPendingPins(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	id := site(t, db)
	base := time.Now().UTC().Truncate(time.Microsecond)
	clockAt(s, base, 0)
	if _, m, err := s.Create(ctx, pin(id), true); err != nil || m == nil { // A, mailed
		t.Fatal(m, err)
	}
	clockAt(s, base, 20*time.Minute)
	if _, m, err := s.Create(ctx, pin(id), true); err != nil || m != nil { // B, held for the digest
		t.Fatal(m, err)
	}
	clockAt(s, base, 65*time.Minute)
	_, m, err := s.Create(ctx, pin(id), true) // C, mailed now
	if err != nil || m == nil || m.Count != 2 || m.FirstPage != "/services" || m.Since == nil {
		t.Fatalf("immediate mail = %+v, want B and C counted (%v)", m, err)
	}
	// If that mail fails, the digest counts both again.
	if err := s.MarkPending(ctx, id, m.Since); err != nil {
		t.Fatal(err)
	}
	clockAt(s, base, 130*time.Minute)
	due, err := s.ClaimDigest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range due {
		if d.SiteID == id && d.NewPins != 2 {
			t.Fatalf("digest = %+v, want 2", d)
		}
	}
}
