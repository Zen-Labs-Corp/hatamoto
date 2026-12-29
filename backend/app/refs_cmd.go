package app

import (
	"context"
	"errors"
	"fmt"
	"io"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/refindex"
)

// runRefs runs "refs rebuild": it recomputes where each entry is used from the
// stored entries, menus and theme settings. Safe to run twice and while the
// site is in use.
func runRefs(ctx context.Context, db *database.DB, args []string, out io.Writer) error {
	if len(args) != 1 || args[0] != "rebuild" {
		return errors.New("usage: hatamoto refs rebuild")
	}
	st, err := refindex.Rebuild(ctx, db)
	if err != nil {
		return fmt.Errorf("refs rebuild: %w", err)
	}
	if st.Skipped {
		return errors.New("refs rebuild: another rebuild is running; try again in a minute")
	}
	_, err = fmt.Fprintf(out, "refs: %d uses from %d entries, %d menus and %d theme settings\n", st.Rows, st.Entities, st.Menus, st.Themes)
	return err
}
