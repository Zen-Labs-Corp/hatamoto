package mcpoauth

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// PurgeStats counts the rows Purge deleted.
type PurgeStats struct{ Pending, Codes, AccessTokens, RefreshTokens, Grants, Clients int64 }

// liveRefresh is true for a grant g that still has a refresh token that can be used.
const liveRefresh = `EXISTS (SELECT 1 FROM hatamoto_mcp_oauth_tokens t WHERE t.grant_id = g.id AND t.kind = 'refresh'
	AND t.spent_at IS NULL AND t.revoked_at IS NULL AND t.expires_at > now())`

// testHookPurgeTokensDeleted runs in Purge once its grant and token deletes are done, before the
// client sweep; tests only.
var testHookPurgeTokensDeleted func()

// Purge deletes what can no longer be used, on the database clock: expired pending requests,
// codes a day after they expire, expired access tokens, revoked or ended grants (with their
// tokens, spent refresh tokens included), and clients that never got a grant within a day or
// have had no grant and no activity for 30 days. A refresh token past its own expires_at can
// no longer be rotated: a replay already fails in Rotate as dead (no revoke), so deleting it
// changes no outcome and bounds the growth of spent rows. Unexpired spent refresh tokens of a
// live grant stay, for reuse detection. Lock order is Rotate's: grants first (their tokens go
// with them, so those are not counted in the token stats), then the remaining expired tokens.
func (s *Store) Purge(ctx context.Context) (PurgeStats, error) {
	var st PurgeStats
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		del := func(n *int64, sql string) error {
			tag, err := tx.Exec(ctx, sql)
			*n = tag.RowsAffected()
			return err
		}
		if err := del(&st.Pending, `DELETE FROM hatamoto_mcp_oauth_pending WHERE expires_at <= now()`); err != nil {
			return err
		}
		if err := del(&st.Codes, `DELETE FROM hatamoto_mcp_oauth_codes WHERE expires_at < now() - interval '24 hours'`); err != nil {
			return err
		}
		// The 30 day client clock starts when its last grant goes.
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_mcp_oauth_clients SET last_active_at = now()
			WHERE id IN (SELECT g.client_id FROM hatamoto_mcp_oauth_grants g
				WHERE g.revoked_at IS NOT NULL OR NOT `+liveRefresh+`)`); err != nil {
			return err
		}
		if err := del(&st.Grants, `DELETE FROM hatamoto_mcp_oauth_grants g
			WHERE g.revoked_at IS NOT NULL OR NOT `+liveRefresh); err != nil {
			return err
		}
		if err := del(&st.AccessTokens, `DELETE FROM hatamoto_mcp_oauth_tokens WHERE kind = 'access' AND expires_at <= now()`); err != nil {
			return err
		}
		if err := del(&st.RefreshTokens, `DELETE FROM hatamoto_mcp_oauth_tokens WHERE kind = 'refresh' AND expires_at <= now()`); err != nil {
			return err
		}
		if testHookPurgeTokensDeleted != nil {
			testHookPurgeTokensDeleted()
		}
		return del(&st.Clients, `DELETE FROM hatamoto_mcp_oauth_clients c
			WHERE (c.last_granted_at IS NULL AND c.created_at < now() - interval '24 hours')
			OR (c.last_granted_at IS NOT NULL
				AND NOT EXISTS (SELECT 1 FROM hatamoto_mcp_oauth_grants g WHERE g.client_id = c.id)
				AND COALESCE(c.last_active_at, c.last_granted_at) < now() - interval '30 days')`)
	})
	if err != nil {
		return PurgeStats{}, err
	}
	return st, nil
}
