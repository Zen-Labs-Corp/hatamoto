package server

import (
	"context"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
)

// mediaAccessOut is the access level a read shows for a gated media item.
type mediaAccessOut struct {
	Level string   `json:"level"`
	Tiers []string `json:"tiers,omitempty"`
}

// publicMediaView is what a media read returns for m: the item itself when it
// is public, else its JSON without the fields that locate the file (URL, storage
// path, variants) and with its access level. A failed lookup counts as gated.
func (s *Server) publicMediaView(ctx context.Context, m *media.Media) any {
	return mediaView(ctx, s.mediaAccess, m)
}

// mediaAccessGetter reads a media item's access level (public when it has none).
type mediaAccessGetter interface {
	Get(ctx context.Context, id uuid.UUID) (entity.Access, error)
}

func mediaView(ctx context.Context, g mediaAccessGetter, m *media.Media) any {
	acc, err := g.Get(ctx, m.ID)
	if err == nil && !acc.Gated() {
		return m
	}
	out := mediaAccessOut{Level: string(entity.LevelUnknown)}
	if err == nil {
		out = mediaAccessOut{Level: string(acc.Level), Tiers: acc.Tiers}
	}
	raw, merr := jsonx.Marshal(m)
	view := map[string]any{}
	if merr == nil {
		_ = jsonx.Unmarshal(raw, &view)
	}
	delete(view, "public_url")
	delete(view, "storage_path")
	delete(view, "variants")
	view["access"] = out
	return view
}
