package mcpoauth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// CodeInput is what the consent step records for one authorization code.
type CodeInput struct {
	ClientID, UserID                     uuid.UUID
	RedirectURI, CodeChallenge, Resource string
	Scopes                               []string
}

// IssueCode stores a single-use code for CodeTTL and returns its plain value. No grant is
// created here: the grant appears when the code is exchanged.
func (s *Store) IssueCode(ctx context.Context, in CodeInput) (string, error) {
	if err := validScopes(in.Scopes); err != nil {
		return "", err
	}
	if len(in.CodeChallenge) != 43 || len(in.RedirectURI) < 1 || len(in.RedirectURI) > 2048 ||
		len(in.Resource) < 1 || len(in.Resource) > 2048 {
		return "", fmt.Errorf("%w: code field", ErrInvalidInput)
	}
	code, hash, err := newSecret("")
	if err != nil {
		return "", err
	}
	conn, err := s.db.GetConn(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Release()
	_, err = conn.Exec(ctx, `INSERT INTO hatamoto_mcp_oauth_codes
		(code_hash, client_id, user_id, redirect_uri, code_challenge, resource, scopes, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now() + $8 * interval '1 second')`,
		hash, in.ClientID, in.UserID, in.RedirectURI, in.CodeChallenge, in.Resource, in.Scopes, CodeTTL.Seconds())
	if err != nil {
		return "", err
	}
	return code, nil
}

// ExchangeInput is the token request that redeems a code.
type ExchangeInput struct {
	Code                            string
	ClientID                        uuid.UUID
	RedirectURI, Verifier, Resource string
}

// testHookExchangeGrantLocked runs right after ExchangeCode locks the grant row; tests only.
var testHookExchangeGrantLocked func()

// ExchangeCode redeems a code for a first token pair. The code is consumed on every path
// after it is found, so a failed check never leaves it usable. Redeeming a used code
// revokes the tokens that came from it. The grant for (person, client) is created or, when
// live and still refreshable, replaced in place with the new scopes and its old tokens revoked;
// a live grant with no usable refresh token is revoked and a new one created.
func (s *Store) ExchangeCode(ctx context.Context, in ExchangeInput, allow AllowFunc) (Pair, error) {
	var (
		pair     Pair
		outcome  error       // returned after the transaction commits
		revoked  []uuid.UUID // grants revoked; reported after the commit
		replaced []uuid.UUID // live grants whose tokens were replaced in place; reported after the commit
	)
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var (
			codeID, clientID, userID uuid.UUID
			redirect, challenge, res string
			scopes                   []string
			expired, used            bool
		)
		err := tx.QueryRow(ctx, `SELECT id, client_id, user_id, redirect_uri, code_challenge, resource, scopes,
				expires_at <= now(), used_at IS NOT NULL
			FROM hatamoto_mcp_oauth_codes WHERE code_hash = $1 FOR UPDATE`, hashSecret(in.Code)).
			Scan(&codeID, &clientID, &userID, &redirect, &challenge, &res, &scopes, &expired, &used)
		if errors.Is(err, pgx.ErrNoRows) {
			outcome = ErrCodeInvalid
			return nil
		}
		if err != nil {
			return err
		}
		if used {
			rows, err := tx.Query(ctx, `UPDATE hatamoto_mcp_oauth_tokens SET revoked_at = now()
				WHERE family_id = $1 AND revoked_at IS NULL RETURNING grant_id`, codeID)
			if err != nil {
				return err
			}
			if revoked, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
				return err
			}
			outcome = ErrCodeReused
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_mcp_oauth_codes SET used_at = now() WHERE id = $1`, codeID); err != nil {
			return err
		}
		if expired || clientID != in.ClientID || redirect != in.RedirectURI || res != in.Resource ||
			!VerifyPKCE(in.Verifier, challenge) {
			outcome = ErrCodeInvalid
			return nil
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
		// One live grant per (person, client): serialise exchanges for the pair, so two first
		// exchanges cannot both INSERT (uq_hatamoto_mcp_oauth_grants_live, SQLSTATE 23505).
		// The two-int lock form is a key space of its own.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('hatamoto_mcp_oauth_grant'),
			hashtext($1::text || $2::text))`, userID, clientID); err != nil {
			return err
		}
		var (
			grantID uuid.UUID
			usable  bool
		)
		err = tx.QueryRow(ctx, `SELECT g.id, `+liveRefresh+` FROM hatamoto_mcp_oauth_grants g
			WHERE g.user_id = $1 AND g.client_id = $2 AND g.revoked_at IS NULL FOR UPDATE`, userID, clientID).Scan(&grantID, &usable)
		if testHookExchangeGrantLocked != nil {
			testHookExchangeGrantLocked()
		}
		insertGrant := func() error {
			return tx.QueryRow(ctx, `INSERT INTO hatamoto_mcp_oauth_grants (user_id, client_id, scopes, resource)
				VALUES ($1, $2, $3, $4) RETURNING id`, userID, clientID, scopes, res).Scan(&grantID)
		}
		switch {
		case err == nil && usable:
			if _, err := tx.Exec(ctx, `UPDATE hatamoto_mcp_oauth_grants SET scopes = $2, resource = $3, updated_at = now()
				WHERE id = $1`, grantID, scopes, res); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE hatamoto_mcp_oauth_tokens SET revoked_at = now()
				WHERE grant_id = $1 AND revoked_at IS NULL`, grantID); err != nil {
				return err
			}
			replaced = append(replaced, grantID)
		case err == nil:
			// Stale: no usable refresh token left, and purge may be deleting the row right now.
			if _, err := tx.Exec(ctx, `UPDATE hatamoto_mcp_oauth_grants SET revoked_at = now(), revoked_by = NULL
				WHERE id = $1`, grantID); err != nil {
				return err
			}
			revoked = append(revoked, grantID)
			if err := insertGrant(); err != nil {
				return err
			}
		case errors.Is(err, pgx.ErrNoRows):
			if err := insertGrant(); err != nil {
				return err
			}
		default:
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_mcp_oauth_clients
			SET last_granted_at = now(), last_active_at = now() WHERE id = $1`, clientID); err != nil {
			return err
		}
		if pair, err = issuePair(ctx, tx, grantID, codeID); err != nil {
			return err
		}
		pair.Scopes, pair.Person = scopes, p
		return nil
	})
	if err != nil {
		return Pair{}, err
	}
	s.revoked(revoked)
	s.replaced(replaced)
	if outcome != nil {
		return Pair{}, outcome
	}
	return pair, nil
}
