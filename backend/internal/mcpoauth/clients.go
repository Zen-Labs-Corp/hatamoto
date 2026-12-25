package mcpoauth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// RegisterClient stores a public client. The name is 1..100 runes (trimmed) and there are
// 1..10 redirect URIs of at most 2048 bytes; their syntax is the caller's job. When the
// client table is full the oldest never-granted client is evicted, and ErrClientCap is
// returned only when every client has been granted.
func (s *Store) RegisterClient(ctx context.Context, name string, redirectURIs []string) (Client, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 100 {
		return Client{}, fmt.Errorf("%w: client name", ErrInvalidInput)
	}
	if len(redirectURIs) < 1 || len(redirectURIs) > 10 {
		return Client{}, fmt.Errorf("%w: redirect uri count", ErrInvalidInput)
	}
	for _, u := range redirectURIs {
		if len(u) < 1 || len(u) > 2048 {
			return Client{}, fmt.Errorf("%w: redirect uri length", ErrInvalidInput)
		}
	}
	c := Client{Name: name, RedirectURIs: redirectURIs}
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('hatamoto_mcp_oauth_clients'))`); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM hatamoto_mcp_oauth_clients`).Scan(&count); err != nil {
			return err
		}
		if count >= s.opt.MaxClients {
			tag, err := tx.Exec(ctx, `DELETE FROM hatamoto_mcp_oauth_clients WHERE id = (
				SELECT id FROM hatamoto_mcp_oauth_clients WHERE last_granted_at IS NULL
				ORDER BY created_at, id LIMIT 1)`)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrClientCap
			}
		}
		return tx.QueryRow(ctx, `INSERT INTO hatamoto_mcp_oauth_clients (name, redirect_uris)
			VALUES ($1, $2) RETURNING id, created_at`, name, redirectURIs).Scan(&c.ID, &c.CreatedAt)
	})
	if err != nil {
		return Client{}, err
	}
	return c, nil
}

// GetClient returns a client, or ErrNotFound.
func (s *Store) GetClient(ctx context.Context, id uuid.UUID) (Client, error) {
	conn, err := s.db.GetConn(ctx)
	if err != nil {
		return Client{}, err
	}
	defer conn.Release()
	var c Client
	err = conn.QueryRow(ctx, `SELECT id, name, redirect_uris, created_at
		FROM hatamoto_mcp_oauth_clients WHERE id = $1`, id).Scan(&c.ID, &c.Name, &c.RedirectURIs, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Client{}, ErrNotFound
	}
	return c, err
}
