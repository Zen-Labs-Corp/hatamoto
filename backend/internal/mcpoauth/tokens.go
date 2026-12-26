package mcpoauth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// issuePair inserts an access (AccessTTL) and a refresh (RefreshTTL) row for grantID in tx,
// both with familyID, and returns the plain tokens with their database expiry times.
func issuePair(ctx context.Context, tx pgx.Tx, grantID, familyID uuid.UUID) (Pair, error) {
	p := Pair{GrantID: grantID}
	insert := func(prefix, kind string, ttl time.Duration) (string, time.Time, error) {
		plain, hash, err := newSecret(prefix)
		if err != nil {
			return "", time.Time{}, err
		}
		var exp time.Time
		err = tx.QueryRow(ctx, `INSERT INTO hatamoto_mcp_oauth_tokens (grant_id, kind, token_hash, family_id, expires_at)
			VALUES ($1, $2, $3, $4, now() + $5 * interval '1 second') RETURNING expires_at`,
			grantID, kind, hash, familyID, ttl.Seconds()).Scan(&exp)
		return plain, exp, err
	}
	var err error
	if p.Access, p.AccessExpires, err = insert(AccessPrefix, "access", AccessTTL); err != nil {
		return Pair{}, err
	}
	if p.Refresh, p.RefreshExpires, err = insert(RefreshPrefix, "refresh", RefreshTTL); err != nil {
		return Pair{}, err
	}
	return p, nil
}

// VerifyAccess checks an access token and returns its grant with the person's live role.
// A token that is unknown, expired or on a revoked grant gives ErrInvalidToken; a person whose
// access has ended gives ErrUserGone. A deleted person takes the grant with it (cascade).
func (s *Store) VerifyAccess(ctx context.Context, token string) (Access, error) {
	if !strings.HasPrefix(token, AccessPrefix) {
		return Access{}, ErrInvalidToken
	}
	conn, err := s.db.GetConn(ctx)
	if err != nil {
		return Access{}, err
	}
	defer conn.Release()
	var a Access
	row := conn.QueryRow(ctx, `SELECT t.expires_at, g.id, g.client_id, c.name, g.scopes, g.resource, `+personCols+`
		FROM hatamoto_mcp_oauth_tokens t
		JOIN hatamoto_mcp_oauth_grants g ON g.id = t.grant_id
		JOIN hatamoto_mcp_oauth_clients c ON c.id = g.client_id
		JOIN hatamoto_users u ON u.id = g.user_id
		WHERE t.token_hash = $1 AND t.kind = 'access' AND t.revoked_at IS NULL
			AND t.expires_at > now() AND g.revoked_at IS NULL`, hashSecret(token))
	err = row.Scan(&a.Expires, &a.GrantID, &a.ClientID, &a.ClientName, &a.Scopes, &a.Resource,
		&a.Person.UserID, &a.Person.Name, &a.Person.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return Access{}, ErrInvalidToken
	}
	if err != nil {
		return Access{}, err
	}
	if a.Person.Role == "" {
		return Access{}, ErrUserGone
	}
	return a, nil
}

// TouchGrant records that a grant was just used.
func (s *Store) TouchGrant(ctx context.Context, grantID uuid.UUID) error {
	conn, err := s.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	_, err = conn.Exec(ctx, `UPDATE hatamoto_mcp_oauth_grants SET last_used_at = now() WHERE id = $1`, grantID)
	return err
}

// RotateInput is a refresh-token request.
type RotateInput struct {
	Refresh  string
	ClientID uuid.UUID
	Resource string
}

// Rotate spends a refresh token and issues a new pair in the same chain. A replay inside
// RefreshGrace gives ErrRefreshGrace and changes nothing (the first response may have been
// lost); a replay after it revokes the grant and gives ErrRefreshReuse. Both come wrapped in
// a *RefreshError (use errors.As) that carries the grant id. Nothing is spent
// when the person is gone or the allow hook refuses. Lock order: grant, then tokens.
func (s *Store) Rotate(ctx context.Context, in RotateInput, allow AllowFunc) (Pair, error) {
	if !strings.HasPrefix(in.Refresh, RefreshPrefix) {
		return Pair{}, ErrInvalidToken
	}
	var (
		pair    Pair
		outcome error       // returned after the transaction commits
		revoked []uuid.UUID // the grant a reuse revoked; reported after the commit
	)
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var (
			tokenID, familyID, grantID, clientID, userID uuid.UUID
			resource                                     string
			scopes                                       []string
			spent, dead, inGrace                         bool
		)
		// Lock order (every writer): grant row, then token rows, then the client row. ExchangeCode,
		// Purge and revokeWhere do the same.
		var lockedGrant uuid.UUID
		err := tx.QueryRow(ctx, `SELECT g.id FROM hatamoto_mcp_oauth_grants g
			WHERE g.id = (SELECT grant_id FROM hatamoto_mcp_oauth_tokens WHERE token_hash = $1 AND kind = 'refresh')
			FOR NO KEY UPDATE`, hashSecret(in.Refresh)).Scan(&lockedGrant)
		if errors.Is(err, pgx.ErrNoRows) {
			outcome = ErrInvalidToken
			return nil
		}
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT t.id, t.family_id, g.id, g.client_id, g.user_id, g.resource, g.scopes,
				t.spent_at IS NOT NULL,
				t.revoked_at IS NOT NULL OR g.revoked_at IS NOT NULL OR t.expires_at <= now(),
				COALESCE(t.spent_at > now() - $2 * interval '1 second', false)
			FROM hatamoto_mcp_oauth_tokens t JOIN hatamoto_mcp_oauth_grants g ON g.id = t.grant_id
			WHERE t.token_hash = $1 AND t.kind = 'refresh' FOR UPDATE OF t`,
			hashSecret(in.Refresh), RefreshGrace.Seconds()).
			Scan(&tokenID, &familyID, &grantID, &clientID, &userID, &resource, &scopes, &spent, &dead, &inGrace)
		if errors.Is(err, pgx.ErrNoRows) {
			outcome = ErrInvalidToken
			return nil
		}
		if err != nil {
			return err
		}
		if dead || clientID != in.ClientID || resource != in.Resource {
			outcome = ErrInvalidToken
			return nil
		}
		if spent && !inGrace {
			tag, err := tx.Exec(ctx, `UPDATE hatamoto_mcp_oauth_grants SET revoked_at = now(), revoked_by = NULL
				WHERE id = $1 AND revoked_at IS NULL`, grantID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				revoked = append(revoked, grantID)
			}
			_, err = tx.Exec(ctx, `UPDATE hatamoto_mcp_oauth_clients SET last_active_at = now() WHERE id = $1`, clientID)
			outcome = &RefreshError{GrantID: grantID, UserID: userID, Err: ErrRefreshReuse}
			return err
		}
		var p Person
		err = scanPerson(tx.QueryRow(ctx, `SELECT `+personCols+` FROM hatamoto_users u WHERE u.id = $1`, userID), &p)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && p.Role == "" {
			outcome = ErrUserGone
			return nil
		}
		if err != nil {
			return err
		}
		if allow != nil {
			if err := allow(ctx, p); err != nil {
				outcome = err
				return nil
			}
		}
		if spent { // a replay inside the grace window: the person is still live and allowed
			outcome = &RefreshError{GrantID: grantID, UserID: userID, Role: p.Role, Err: ErrRefreshGrace}
			return nil
		}
		var id uuid.UUID
		err = tx.QueryRow(ctx, `UPDATE hatamoto_mcp_oauth_tokens SET spent_at = now()
			WHERE id = $1 AND spent_at IS NULL RETURNING id`, tokenID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			outcome = &RefreshError{GrantID: grantID, UserID: userID, Role: p.Role, Err: ErrRefreshGrace}
			return nil
		}
		if err != nil {
			return err
		}
		if pair, err = issuePair(ctx, tx, grantID, familyID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_mcp_oauth_grants SET last_used_at = now() WHERE id = $1`, grantID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_mcp_oauth_clients SET last_active_at = now() WHERE id = $1`, clientID); err != nil {
			return err
		}
		pair.Scopes, pair.Person = scopes, p
		return nil
	})
	if err != nil {
		return Pair{}, err
	}
	s.revoked(revoked)
	if outcome != nil {
		return Pair{}, outcome
	}
	return pair, nil
}
