//go:build integration

package mcpoauth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// A re-consent exchange holds the grant lock while a refresh rotation of the same grant starts.
// Both must take the grant row before the token rows, or the two deadlock (SQLSTATE 40P01).
func TestLockOrderReconsentVsRotate(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	code, verifier := codeFlow(t, r, u, c, codeReadScopes())
	first, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil)
	if err != nil {
		t.Fatal(err)
	}
	code2, verifier2 := codeFlow(t, r, u, c, codeReadWriteScopes())

	locked, release := make(chan struct{}), make(chan struct{})
	testHookExchangeGrantLocked = func() {
		close(locked)
		<-release
	}
	t.Cleanup(func() { testHookExchangeGrantLocked = nil })

	var wg sync.WaitGroup
	var exchangeErr, rotateErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, exchangeErr = r.store.ExchangeCode(ctx, codeExchange(c, code2, verifier2), nil)
	}()
	<-locked
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, rotateErr = r.store.Rotate(ctx, RotateInput{Refresh: first.Refresh, ClientID: c.ID, Resource: codeResource}, nil)
	}()
	time.Sleep(300 * time.Millisecond)
	close(release)
	wg.Wait()

	if exchangeErr != nil {
		t.Errorf("exchange: %v", exchangeErr)
	}
	if !errors.Is(rotateErr, ErrInvalidToken) {
		t.Errorf("rotate = %v, want ErrInvalidToken", rotateErr)
	}
	for _, err := range []error{exchangeErr, rotateErr} {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "40P01" {
			t.Errorf("deadlock: %v", err)
		}
	}
}
