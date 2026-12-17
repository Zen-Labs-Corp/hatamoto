package schemaimpact

import (
	"context"
	"io/fs"

	"hatamoto.dev/core/internal/packages"
)

type storeSource struct{ s *packages.Store }

// StoreSource reads the installed theme and plugin packages from s. It only
// reads: it does not verify signatures or start anything.
func StoreSource(s *packages.Store) Source { return storeSource{s} }

func (ss storeSource) Packages(ctx context.Context) ([]Package, error) {
	rows, err := ss.s.List(ctx)
	if err != nil {
		return nil, err
	}
	cfg, err := ss.s.Config(ctx)
	if err != nil {
		return nil, err
	}
	var out []Package
	for _, r := range rows {
		if r.State != packages.StateInstalled || (r.Kind != packages.KindTheme && r.Kind != packages.KindPlugin) {
			continue
		}
		kind, name := r.Kind, r.Name
		out = append(out, Package{
			Kind:     string(kind),
			Name:     name,
			SHA:      r.SHA256,
			Active:   kind == packages.KindTheme && name == cfg.ActiveTheme,
			Manifest: r.Manifest,
			Open: func(ctx context.Context) (fs.FS, error) {
				p, _, err := ss.s.Load(ctx, kind, name)
				if err != nil {
					return nil, err
				}
				return p.FS(), nil
			},
		})
	}
	return out, nil
}
