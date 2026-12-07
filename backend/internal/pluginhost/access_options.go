package pluginhost

import (
	"context"
	"slices"
	"time"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/sdk"
)

const (
	// accessOptionsSource is the builder.data source of the access provider that
	// lists what an editor may require of a reader.
	accessOptionsSource = "access_options"
	// accessOptionsTimeout bounds the whole option lookup.
	accessOptionsTimeout = time.Second
	maxAccessOptions     = 1000
)

// AccessOption is one choice of the "Who can read this" panel: a level
// (members, paid or tiers) with the tier slug for a tier item, and its label.
type AccessOption struct{ Level, Tier, Label string }

// AccessOptions are the choices the access provider offers. Core adds Public.
type AccessOptions struct{ Options []AccessOption }

// ListAccessOptions asks the access provider for its options with one
// builder.data request. It reports false without a provider, when the provider
// declares no access_options source or does not answer in time, and on an
// error; items with an unknown level, an invalid tier slug or no label are
// dropped.
func ListAccessOptions(ctx context.Context, rt *Runtime, h *hooks.Engine) (AccessOptions, bool) {
	if rt == nil || h == nil || !h.HasFilter(sdk.BuilderData.Name) {
		return AccessOptions{}, false
	}
	prov, ok := rt.AccessProvider()
	if !ok {
		return AccessOptions{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, accessOptionsTimeout)
	defer cancel()
	const id = "access"
	in := sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: id, Source: "ext." + prov.Plugin + "." + accessOptionsSource, Limit: maxAccessOptions}}}
	out, ok := h.Apply(ctx, sdk.BuilderData.Name, in).(sdk.BuilderDataRequest)
	if !ok || ctx.Err() != nil {
		return AccessOptions{}, false
	}
	for _, res := range out.Results {
		if res.ID != id {
			continue
		}
		if res.Error != "" {
			return AccessOptions{}, false
		}
		return AccessOptions{Options: accessOptionsOf(res.Items)}, true
	}
	return AccessOptions{}, false
}

func accessOptionsOf(items []sdk.BuilderDataItem) []AccessOption {
	var opts []AccessOption
	for _, it := range items {
		o := AccessOption{Level: it.Attrs["level"], Label: it.Title}
		switch o.Level {
		case string(entity.LevelMembers), string(entity.LevelPaid):
		case string(entity.LevelTiers):
			o.Tier = it.Attrs["tier"]
			raw, _ := jsonx.Marshal(map[string]any{"level": o.Level, "tiers": []string{o.Tier}})
			if entity.ValidateAccess(raw) != nil {
				continue
			}
		default:
			continue
		}
		if o.Label == "" || slices.ContainsFunc(opts, func(x AccessOption) bool { return x.Level == o.Level && x.Tier == o.Tier }) {
			continue
		}
		opts = append(opts, o)
	}
	return opts
}
