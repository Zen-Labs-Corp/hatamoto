//go:build integration

package database

import (
	"context"
	"errors"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// slowDialPool opens a pool whose every new connection takes dialDelay to dial.
func slowDialPool(t *testing.T, maxConns int32, dialDelay time.Duration) *DB {
	t.Helper()
	dsn := os.Getenv("HATAMOTO_TEST_DB_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("HATAMOTO_TEST_DB_URL not set")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns, cfg.MinConns = maxConns, 0
	d := &net.Dialer{}
	cfg.ConnConfig.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		select {
		case <-time.After(dialDelay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return d.DialContext(ctx, network, addr)
	}
	db, err := NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

// A burst on a pool that is still dialing must wait for the dial instead of
// tripping the bound.
func TestColdPoolBurstGetsNoPoolBusy(t *testing.T) {
	// The dial outlasts the first bound by half a bound, so a late timer on a
	// busy host still finds the pool dialing; the grace covers the rest.
	const bound = time.Second
	db := slowDialPool(t, 4, bound*3/2)

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx := WithAcquireBoundGrowth(context.Background(), bound, db.PoolGrowing)
			conn, err := db.GetConn(ctx)
			if err != nil {
				errs <- err
				return
			}
			time.Sleep(10 * time.Millisecond)
			conn.Release()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("acquire failed: %v", err)
	}
}

// With every connection taken and none being opened the guard still answers
// ErrPoolBusy after one bound.
func TestExhaustedPoolStillPoolBusy(t *testing.T) {
	const bound = 500 * time.Millisecond
	db := slowDialPool(t, 2, 0)

	ctx := context.Background()
	for i := 0; i < 2; i++ {
		conn, err := db.Pool().Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
	}
	if db.PoolGrowing() {
		t.Fatal("PoolGrowing = true with every connection held")
	}
	bctx := WithAcquireBoundGrowth(ctx, bound, db.PoolGrowing)
	start := time.Now()
	_, err := db.GetConn(bctx)
	if !errors.Is(err, ErrPoolBusy) {
		t.Fatalf("err = %v, want ErrPoolBusy", err)
	}
	if d := time.Since(start); d >= bound+bound/2 {
		t.Fatalf("took %s, want one bound (%s), not a grace", d, bound)
	}
}

// Room in the pool is not growth: only a dial in flight is.
func TestPoolGrowingOnlyWhileDialing(t *testing.T) {
	db := slowDialPool(t, 4, 300*time.Millisecond)
	if db.PoolGrowing() {
		t.Fatal("PoolGrowing = true with nothing being dialed")
	}
	// The ping at open left one idle connection: take it so the next acquire dials.
	held, err := db.GetConn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if conn, err := db.GetConn(context.Background()); err == nil {
			conn.Release()
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !db.PoolGrowing() {
		if time.Now().After(deadline) {
			t.Fatal("PoolGrowing never became true during a dial")
		}
		time.Sleep(5 * time.Millisecond)
	}
	<-done
	if db.PoolGrowing() {
		t.Fatal("PoolGrowing = true after the dial finished with room left")
	}
}
