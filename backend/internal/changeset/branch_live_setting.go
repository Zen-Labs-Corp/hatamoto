package changeset

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
)

// BranchLiveSetting returns the live stored value of the settings key a
// settings item targets (JSON null when absent), for the Branch page's Live
// column. It is ErrUnknownKind for a kind that is not a settings kind.
func (e *Engine) BranchLiveSetting(ctx context.Context, kind Kind, target string) (jsontext.Value, error) {
	if !isSettingsKind(kind) {
		return nil, fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	tx, err := e.readTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin read: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read-only
	v, err := settingLiveValue(ctx, tx, kind, target, false)
	if err != nil {
		return nil, err
	}
	if len(v) == 0 {
		return jsontext.Value("null"), nil
	}
	return v, nil
}
