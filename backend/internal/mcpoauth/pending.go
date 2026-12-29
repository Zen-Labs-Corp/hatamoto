package mcpoauth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// PendingInput is an authorization request waiting for the person to sign in and consent.
type PendingInput struct {
	ClientID                                           uuid.UUID
	RedirectURI, State, CodeChallenge, Resource, Scope string
}

// Pending is a stored authorization request with its client's name.
type Pending struct {
	PendingInput
	ClientName string
	ExpiresAt  time.Time
}

// CreatePending stores a request for PendingTTL and returns its plain id; only the SHA-256
// is stored. When the table is full the oldest request is evicted. Redirect syntax is the
// caller's job.
func (s *Store) CreatePending(ctx context.Context, in PendingInput) (string, error) {
	switch {
	case len(in.RedirectURI) > 2048,
		len(in.State) < 1 || len(in.State) > 1024,
		len(in.CodeChallenge) != 43,
		len(in.Resource) < 1 || len(in.Resource) > 2048,
		len(in.Scope) > 1024:
		return "", fmt.Errorf("%w: pending request field", ErrInvalidInput)
	}
	id, hash, err := newSecret("")
	if err != nil {
		return "", err
	}
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('hatamoto_mcp_oauth_pending'))`); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM hatamoto_mcp_oauth_pending`).Scan(&count); err != nil {
			return err
		}
		if count >= s.opt.MaxPending {
			if _, err := tx.Exec(ctx, `DELETE FROM hatamoto_mcp_oauth_pending WHERE id_hash = (
				SELECT id_hash FROM hatamoto_mcp_oauth_pending ORDER BY created_at, id_hash LIMIT 1)`); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO hatamoto_mcp_oauth_pending
			(id_hash, client_id, redirect_uri, state, code_challenge, resource, scope, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, now() + $8 * interval '1 second')`,
			hash, in.ClientID, in.RedirectURI, in.State, in.CodeChallenge, in.Resource, in.Scope, PendingTTL.Seconds())
		return err
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return id, nil
}

// GetPending returns an unexpired request without consuming it, or ErrNotFound.
func (s *Store) GetPending(ctx context.Context, id string) (Pending, error) {
	conn, err := s.db.GetConn(ctx)
	if err != nil {
		return Pending{}, err
	}
	defer conn.Release()
	var p Pending
	err = conn.QueryRow(ctx, `SELECT p.client_id, p.redirect_uri, p.state, p.code_challenge, p.resource, p.scope,
			c.name, p.expires_at
		FROM hatamoto_mcp_oauth_pending p JOIN hatamoto_mcp_oauth_clients c ON c.id = p.client_id
		WHERE p.id_hash = $1 AND p.expires_at > now()`, hashSecret(id)).
		Scan(&p.ClientID, &p.RedirectURI, &p.State, &p.CodeChallenge, &p.Resource, &p.Scope, &p.ClientName, &p.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Pending{}, ErrNotFound
	}
	return p, err
}

// ConsumePending returns an unexpired request and deletes it, so it works once.
func (s *Store) ConsumePending(ctx context.Context, id string) (Pending, error) {
	conn, err := s.db.GetConn(ctx)
	if err != nil {
		return Pending{}, err
	}
	defer conn.Release()
	var p Pending
	err = conn.QueryRow(ctx, `WITH gone AS (
			DELETE FROM hatamoto_mcp_oauth_pending WHERE id_hash = $1 AND expires_at > now() RETURNING *)
		SELECT g.client_id, g.redirect_uri, g.state, g.code_challenge, g.resource, g.scope, c.name, g.expires_at
		FROM gone g JOIN hatamoto_mcp_oauth_clients c ON c.id = g.client_id`, hashSecret(id)).
		Scan(&p.ClientID, &p.RedirectURI, &p.State, &p.CodeChallenge, &p.Resource, &p.Scope, &p.ClientName, &p.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Pending{}, ErrNotFound
	}
	return p, err
}
