package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
)

// runAPIKeyList prints every API key, active and revoked. Never the key or its hash.
func runAPIKeyList(ctx context.Context, args []string, logger *slog.Logger, out io.Writer) error {
	var asJSON bool
	pos, err := flagSet("apikey list", args, func(fs *flag.FlagSet) { fs.BoolVar(&asJSON, "json", false, "print JSON") })
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return errors.New("usage: hatamoto apikey list [--json]")
	}
	db, err := openDB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	keys, err := auth.NewAPIKeyService(db, logger).List(ctx)
	if err != nil {
		return err
	}
	type item struct {
		ID         string     `json:"id"`
		Name       string     `json:"name"`
		KeyPrefix  string     `json:"key_prefix"`
		Scopes     []string   `json:"scopes"`
		State      string     `json:"state"`
		LastUsedAt *time.Time `json:"last_used_at,omitempty"`
		CreatedAt  time.Time  `json:"created_at"`
	}
	items := make([]item, 0, len(keys))
	for _, k := range keys {
		scopes := make([]string, 0, len(k.Scopes))
		for _, s := range k.Scopes {
			scopes = append(scopes, string(s))
		}
		state := "active"
		if k.RevokedAt != nil {
			state = "revoked"
		} else if !k.IsActive {
			state = "inactive"
		}
		var lastUsed *time.Time
		if k.LastUsedAt != nil {
			t := k.LastUsedAt.UTC()
			lastUsed = &t
		}
		items = append(items, item{ID: k.ID.String(), Name: k.Name, KeyPrefix: k.KeyPrefix, Scopes: scopes, State: state, LastUsedAt: lastUsed, CreatedAt: k.CreatedAt.UTC()})
	}
	if asJSON {
		return printJSON(out, map[string]any{"api_keys": items})
	}
	if len(items) == 0 {
		fmt.Fprintln(out, "no API keys")
		return nil
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tPREFIX\tSCOPES\tSTATE\tLAST USED\tCREATED")
	for _, it := range items {
		scopes := strings.Join(it.Scopes, ",")
		if scopes == "" {
			scopes = "-"
		}
		last := "never"
		if it.LastUsedAt != nil {
			last = it.LastUsedAt.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", it.ID, cliText(it.Name), it.KeyPrefix, scopes, it.State, last, it.CreatedAt.UTC().Format(time.RFC3339))
	}
	return tw.Flush()
}

// runAPIKeyRevoke revokes one key by id. Revoking a revoked key changes nothing.
func runAPIKeyRevoke(ctx context.Context, args []string, logger *slog.Logger, out io.Writer) error {
	pos, err := flagSet("apikey revoke", args, func(*flag.FlagSet) {})
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: hatamoto apikey revoke <id>")
	}
	id, err := uuid.Parse(pos[0])
	if err != nil {
		return fmt.Errorf("apikey revoke: %s is not a valid id", pos[0])
	}
	db, err := openDB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	svc := auth.NewAPIKeyService(db, logger)
	k, err := svc.GetByID(ctx, id)
	if errors.Is(err, auth.ErrAPIKeyNotFound) {
		return fmt.Errorf("no API key with id %s", id)
	}
	if err != nil {
		return err
	}
	if k.RevokedAt != nil {
		fmt.Fprintf(out, "API key %s (%s) is already revoked\n", id, cliText(k.Name))
		return nil
	}
	if err := svc.Revoke(ctx, id, nil); err != nil {
		if errors.Is(err, auth.ErrAPIKeyNotFound) {
			return fmt.Errorf("no API key with id %s", id)
		}
		return err
	}
	auditCLI(ctx, db.Pool(), logger, "api_key.revoked", "api_key:"+id.String(), map[string]any{"name": k.Name, "via": "cli"})
	fmt.Fprintf(out, "revoked API key %s (%s)\n", id, cliText(k.Name))
	return nil
}
