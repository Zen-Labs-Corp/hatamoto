//go:build integration

package mcpoauth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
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

// Purge deletes a grant and its tokens while a rotation of that grant's refresh token starts.
// Both must take the grant row before the token rows (SQLSTATE 40P01 otherwise).
func TestLockOrderPurgeVsRotate(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	ended := tokMint(t, r, u, c)
	r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET expires_at = now() - interval '1 second' WHERE grant_id = $1 AND kind = 'refresh'`, ended.GrantID)

	locked, release := make(chan struct{}), make(chan struct{})
	testHookPurgeClientsTouched = func() {
		close(locked)
		<-release
	}
	t.Cleanup(func() { testHookPurgeClientsTouched = nil })

	var wg sync.WaitGroup
	var purgeErr, rotateErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, purgeErr = r.store.Purge(ctx)
	}()
	<-locked
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, rotateErr = r.store.Rotate(ctx, tokRotate(c, ended.Refresh), nil)
	}()
	time.Sleep(300 * time.Millisecond)
	close(release)
	wg.Wait()

	if purgeErr != nil {
		t.Errorf("purge: %v", purgeErr)
	}
	if !errors.Is(rotateErr, ErrInvalidToken) {
		t.Errorf("rotate = %v, want ErrInvalidToken", rotateErr)
	}
	for _, err := range []error{purgeErr, rotateErr} {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "40P01" {
			t.Errorf("deadlock: %v", err)
		}
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1`, ended.GrantID); n != 0 {
		t.Errorf("ended grant left = %d", n)
	}
}

// Purge sweeps a client's grants while a re-consent of another person's live grant for the same
// client starts. The re-consent locks its grant, then that grant's tokens (an expired access token
// Purge also deletes), then the client; Purge must take grants, tokens, then clients (40P01 otherwise).
func TestLockOrderPurgeVsReconsent(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	c := r.newClient(t)
	live := tokMint(t, r, r.newUser(t, "editor"), c)
	ended := tokMint(t, r, r.newUser(t, "editor"), c)
	r.exec(t, `UPDATE hatamoto_mcp_oauth_grants SET revoked_at = now() WHERE id = $1`, ended.GrantID)
	r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET expires_at = now() - interval '1 second' WHERE grant_id = $1 AND kind = 'access'`, live.GrantID)
	var liveUser uuid.UUID
	if err := r.db.Pool().QueryRow(ctx, `SELECT user_id FROM hatamoto_mcp_oauth_grants WHERE id = $1`, live.GrantID).Scan(&liveUser); err != nil {
		t.Fatal(err)
	}
	code, verifier := codeFlow(t, r, liveUser, c, codeReadWriteScopes())

	locked, release := make(chan struct{}), make(chan struct{})
	testHookPurgeClientsTouched = func() {
		close(locked)
		<-release
	}
	t.Cleanup(func() { testHookPurgeClientsTouched = nil })

	var wg sync.WaitGroup
	var purgeErr, exchangeErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, purgeErr = r.store.Purge(ctx)
	}()
	<-locked
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, exchangeErr = r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil)
	}()
	time.Sleep(300 * time.Millisecond)
	close(release)
	wg.Wait()

	if purgeErr != nil {
		t.Errorf("purge: %v", purgeErr)
	}
	if exchangeErr != nil {
		t.Errorf("exchange: %v", exchangeErr)
	}
	for _, err := range []error{purgeErr, exchangeErr} {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "40P01" {
			t.Errorf("deadlock: %v", err)
		}
	}
}
