package mcpoauth

import (
	"context"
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
