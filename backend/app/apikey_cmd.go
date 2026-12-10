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
		if !k.IsActive {
			state = "revoked"
		}
		items = append(items, item{ID: k.ID.String(), Name: k.Name, KeyPrefix: k.KeyPrefix, Scopes: scopes, State: state, LastUsedAt: k.LastUsedAt, CreatedAt: k.CreatedAt})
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
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", it.ID, it.Name, it.KeyPrefix, scopes, it.State, last, it.CreatedAt.UTC().Format(time.RFC3339))
	}
	return tw.Flush()
}
