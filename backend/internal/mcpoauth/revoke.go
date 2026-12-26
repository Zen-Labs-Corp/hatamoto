package mcpoauth

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// revokeWhere revokes the live grants matching cond (a SQL condition on alias g, with
// arguments from $3) and bumps last_active_at of their clients. It returns the ids of the
// grants it revoked and tells the OnRevoke hook. Rows are kept: purge deletes them later.
func (s *Store) revokeWhere(ctx context.Context, by *uuid.UUID, cond string, args ...any) ([]uuid.UUID, error) {
	conn, err := s.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `WITH r AS (
			UPDATE hatamoto_mcp_oauth_grants g SET revoked_at = now(), revoked_by = $1
			WHERE g.revoked_at IS NULL AND (`+cond+`) RETURNING g.id, g.client_id),
		c AS (UPDATE hatamoto_mcp_oauth_clients SET last_active_at = now()
			WHERE id IN (SELECT client_id FROM r))
		SELECT id FROM r`, append([]any{by}, args...)...)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	s.revoked(ids)
	return ids, nil
}

// RevokedGrant is the grant behind a token passed to RevokeByToken.
type RevokedGrant struct {
	GrantID, UserID, ClientID uuid.UUID
	PersonName, ClientName    string
}

// RevokeByToken revokes the live grant behind an access or refresh token, whatever the
// token's own state. clientID, when not uuid.Nil, must be the grant's client, else the token
// counts as unknown. revoked is true only when this call revoked a live grant: an unknown or
// foreign token, another client's token and an already revoked grant all give false (RFC 7009
// answers 200 either way; the caller audits only on true).
func (s *Store) RevokeByToken(ctx context.Context, token string, clientID uuid.UUID) (RevokedGrant, bool, error) {
	if !strings.HasPrefix(token, AccessPrefix) && !strings.HasPrefix(token, RefreshPrefix) {
		return RevokedGrant{}, false, nil
	}
	conn, err := s.db.GetConn(ctx)
	if err != nil {
		return RevokedGrant{}, false, err
	}
	var rg RevokedGrant
	err = conn.QueryRow(ctx, `SELECT g.id, g.user_id, g.client_id, COALESCE(NULLIF(u.name, ''), u.email), c.name
		FROM hatamoto_mcp_oauth_tokens t
		JOIN hatamoto_mcp_oauth_grants g ON g.id = t.grant_id
		JOIN hatamoto_users u ON u.id = g.user_id
		JOIN hatamoto_mcp_oauth_clients c ON c.id = g.client_id
		WHERE t.token_hash = $1`, hashSecret(token)).
		Scan(&rg.GrantID, &rg.UserID, &rg.ClientID, &rg.PersonName, &rg.ClientName)
	conn.Release()
	if errors.Is(err, pgx.ErrNoRows) {
		return RevokedGrant{}, false, nil
	}
	if err != nil {
		return RevokedGrant{}, false, err
	}
	if clientID != uuid.Nil && clientID != rg.ClientID {
		return RevokedGrant{}, false, nil
	}
	ids, err := s.revokeWhere(ctx, nil, `g.id = $2`, rg.GrantID)
	if err != nil {
		return RevokedGrant{}, false, err
	}
	return rg, len(ids) > 0, nil
}

// RevokeOwn revokes a live grant that belongs to userID, or returns ErrNotFound.
func (s *Store) RevokeOwn(ctx context.Context, userID, grantID uuid.UUID) error {
	ids, err := s.revokeWhere(ctx, &userID, `g.id = $2 AND g.user_id = $3`, grantID, userID)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return ErrNotFound
	}
	return nil
}

// RevokeAny revokes a live grant on behalf of an administrator, or returns ErrNotFound.
func (s *Store) RevokeAny(ctx context.Context, grantID, by uuid.UUID) error {
	ids, err := s.revokeWhere(ctx, &by, `g.id = $2`, grantID)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return ErrNotFound
	}
	return nil
}

// RevokeGrantsForUser revokes every live grant of a person (removal, end of access, sign
// out everywhere) and deletes their unused codes first, so a code issued just before cannot
// mint a new grant. It returns the number of grants revoked. Used codes stay (purge keeps
// them a day for reuse detection).
func (s *Store) RevokeGrantsForUser(ctx context.Context, userID uuid.UUID) (int64, error) {
	if err := s.deleteUnusedCodes(ctx, userID); err != nil {
		return 0, err
	}
	ids, err := s.revokeWhere(ctx, nil, `g.user_id = $2`, userID)
	return int64(len(ids)), err
}

func (s *Store) deleteUnusedCodes(ctx context.Context, userID uuid.UUID) error {
	conn, err := s.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	_, err = conn.Exec(ctx, `DELETE FROM hatamoto_mcp_oauth_codes WHERE user_id = $1 AND used_at IS NULL`, userID)
	return err
}

// listGrants returns live grants (with a refresh token that can still be used), newest use
// first. A zero userID lists everyone.
func (s *Store) listGrants(ctx context.Context, userID uuid.UUID) ([]GrantView, error) {
	conn, err := s.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `SELECT g.id, g.client_id, g.user_id, c.name, COALESCE(NULLIF(u.name, ''), u.email),
			g.scopes, g.created_at, g.last_used_at
		FROM hatamoto_mcp_oauth_grants g
		JOIN hatamoto_mcp_oauth_clients c ON c.id = g.client_id
		JOIN hatamoto_users u ON u.id = g.user_id
		WHERE g.revoked_at IS NULL AND ($1 = '00000000-0000-0000-0000-000000000000'::uuid OR g.user_id = $1)
			AND EXISTS (SELECT 1 FROM hatamoto_mcp_oauth_tokens t WHERE t.grant_id = g.id AND t.kind = 'refresh'
				AND t.spent_at IS NULL AND t.revoked_at IS NULL AND t.expires_at > now())
		ORDER BY COALESCE(g.last_used_at, g.created_at) DESC, g.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GrantView
	for rows.Next() {
		var v GrantView
		if err := rows.Scan(&v.ID, &v.ClientID, &v.UserID, &v.ClientName, &v.PersonName, &v.Scopes, &v.CreatedAt, &v.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ListForUser lists a person's live grants.
func (s *Store) ListForUser(ctx context.Context, userID uuid.UUID) ([]GrantView, error) {
	if userID == uuid.Nil {
		return nil, ErrNotFound
	}
	return s.listGrants(ctx, userID)
}

// ListAll lists every live grant, for administrators.
func (s *Store) ListAll(ctx context.Context) ([]GrantView, error) {
	return s.listGrants(ctx, uuid.Nil)
}
