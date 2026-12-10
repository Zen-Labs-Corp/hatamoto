package pluginhost

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/pmlink"
	"hatamoto.dev/sdk"
)

// mediaSizes are the sizes of a media item a private link can point at.
var mediaSizes = []string{sdk.MediaSizeThumbnail, sdk.MediaSizeMedium, sdk.MediaSizeLarge, sdk.MediaSizeOriginal}

// checkMediaLinkArgs validates what media.sign and media.bundle share: the id
// list (1..maxIDs, well-formed, distinct), the size and the ttl.
func checkMediaLinkArgs(fn string, ids []string, maxIDs int, size string, ttl int) ([]uuid.UUID, error) {
	if len(ids) == 0 || len(ids) > maxIDs {
		return nil, invalid("%s: ids must hold 1 to %d ids", fn, maxIDs)
	}
	if !slices.Contains(mediaSizes, size) {
		return nil, invalid("%s: size must be one of %s", fn, strings.Join(mediaSizes, ", "))
	}
	if ttl < sdk.MinMediaLinkTTL || ttl > sdk.MaxMediaLinkTTL {
		return nil, invalid("%s: ttl_s must be %d to %d", fn, sdk.MinMediaLinkTTL, sdk.MaxMediaLinkTTL)
	}
	out := make([]uuid.UUID, len(ids))
	seen := make(map[uuid.UUID]bool, len(ids))
	for i, s := range ids {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, invalid("%s: %q is not a media id", fn, s)
		}
		if seen[id] {
			return nil, invalid("%s: %s is listed twice", fn, id)
		}
		seen[id] = true
		out[i] = id
	}
	return out, nil
}

// privateMediaItems loads the items of ids, in order. An unknown or public
// item, or one that has no copy of size, is invalid_argument naming its id.
func (a *API) privateMediaItems(ctx context.Context, fn string, ids []uuid.UUID, size string) ([]*media.Media, error) {
	items := make([]*media.Media, len(ids))
	for i, id := range ids {
		m, err := a.svc.Media.Get(ctx, id)
		if errors.Is(err, media.ErrMediaNotFound) {
			return nil, invalid("%s: %s is not a private media item", fn, id)
		}
		if err != nil {
			return nil, err
		}
		_, _, err = a.svc.Media.PrivateObject(m, size)
		switch {
		case errors.Is(err, media.ErrNotPrivate):
			return nil, invalid("%s: %s is not a private media item", fn, id)
		case errors.Is(err, media.ErrSizeNotAvailable):
			return nil, invalid("%s: %s is not an image: use size original", fn, id)
		case err != nil:
			return nil, unavailable("private media storage")
		}
		items[i] = m
	}
	return items, nil
}

// mediaLinkURL is the absolute URL of a token when the site has a base URL.
func (a *API) mediaLinkURL(ctx context.Context, tok string) string {
	u := pmlink.Prefix + tok
	if a.svc.Paths != nil {
		if base := a.svc.Paths.BaseURL(ctx); base != "" {
			u = strings.TrimRight(base, "/") + u
		}
	}
	return u
}

// fnMediaSign mints expiring links to files of private folders, in ids order.
// Order: strict arguments, then the items, so an invalid call changes nothing.
func fnMediaSign(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[sdk.MediaSignArgs](raw)
	if err != nil {
		return nil, err
	}
	ids, err := checkMediaLinkArgs(sdk.FnMediaSign, args.IDs, sdk.MaxMediaSignIDs, args.Size, args.TTLSeconds)
	if err != nil {
		return nil, err
	}
	if args.Filename != "" && !pmlink.ValidFilename(args.Filename) {
		return nil, invalid("media.sign: filename must be a plain file name of 1 to %d characters", sdk.MaxMediaLinkFilename)
	}
	if a.svc.Media == nil || a.svc.MediaLinks == nil {
		return nil, unavailable(sdk.FnMediaSign)
	}
	if _, err := a.privateMediaItems(ctx, sdk.FnMediaSign, ids, args.Size); err != nil {
		return nil, err
	}
	exp := time.Now().Add(time.Duration(args.TTLSeconds) * time.Second).UTC().Truncate(time.Second)
	links := make([]sdk.MediaLink, len(ids))
	for i, id := range ids {
		tok, err := a.svc.MediaLinks.Sign(pmlink.Claims{Kind: pmlink.KindFile, ID: id, Exp: exp,
			Size: args.Size, Download: args.Download, Filename: args.Filename})
		if err != nil {
			return nil, invalid("media.sign: %v", err)
		}
		links[i] = sdk.MediaLink{ID: id.String(), URL: a.mediaLinkURL(ctx, tok), ExpiresAt: exp.Format(time.RFC3339)}
	}
	if a.svc.MediaLinkAudit != nil {
		a.svc.MediaLinkAudit(ctx, e.plugin, pmlink.ActionSign, ids[0].String(),
			map[string]any{"count": len(ids), "size": args.Size, "ttl_s": args.TTLSeconds, "download": args.Download})
	}
	return links, nil
}

// MediaBundleStore persists the layout behind a media.bundle link;
// *media.BundleStore implements it.
type MediaBundleStore interface {
	Create(ctx context.Context, b *media.Bundle) error
}

// fnMediaBundle plans the files of private folders into store-only ZIP parts
// of at most 4 GiB and returns one expiring link per part. Order: strict
// arguments, the items and the plan, then the per-plugin limiter, so an
// invalid call spends no token.
func fnMediaBundle(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[sdk.MediaBundleArgs](raw)
	if err != nil {
		return nil, err
	}
	ids, err := checkMediaLinkArgs(sdk.FnMediaBundle, args.IDs, sdk.MaxMediaBundleIDs, args.Size, args.TTLSeconds)
	if err != nil {
		return nil, err
	}
	if !pmlink.ValidFilename(args.Name) {
		return nil, invalid("media.bundle: name must be a plain file name of 1 to %d characters", sdk.MaxMediaLinkFilename)
	}
	if a.svc.Media == nil || a.svc.MediaLinks == nil || a.svc.MediaBundles == nil {
		return nil, unavailable(sdk.FnMediaBundle)
	}
	items, err := a.privateMediaItems(ctx, sdk.FnMediaBundle, ids, args.Size)
	if err != nil {
		return nil, err
	}
	entries, err := a.svc.Media.BundleEntries(ctx, items, args.Size)
	if err != nil {
		return nil, unavailable("private media storage")
	}
	parts, err := media.PlanParts(entries)
	var tooLarge *media.TooLargeError
	if errors.As(err, &tooLarge) {
		return nil, invalid("media.bundle: %s is too large for one part of at most %d bytes", tooLarge.ID, media.MaxPartBytes)
	}
	if err != nil {
		return nil, err
	}
	if !a.limits(e.plugin).bundles.Allow() {
		return nil, herr(sdk.ErrRateLimited, "media.bundle: at most 60 bundles per minute")
	}
	exp := time.Now().Add(time.Duration(args.TTLSeconds) * time.Second).UTC().Truncate(time.Second)
	b := &media.Bundle{ID: uuid.New(), Plugin: e.plugin, Size: args.Size, Name: args.Name, Parts: parts, ExpiresAt: exp}
	if err := a.svc.MediaBundles.Create(ctx, b); err != nil {
		return nil, err
	}
	out := sdk.MediaBundle{Parts: make([]sdk.MediaBundlePart, len(parts))}
	for i, p := range parts {
		tok, err := a.svc.MediaLinks.Sign(pmlink.Claims{Kind: pmlink.KindBundle, ID: b.ID, Exp: exp,
			Size: args.Size, Part: uint16(i), Filename: args.Name})
		if err != nil {
			return nil, invalid("media.bundle: %v", err)
		}
		out.Parts[i] = sdk.MediaBundlePart{URL: a.mediaLinkURL(ctx, tok), Bytes: p.Bytes}
	}
	if a.svc.MediaLinkAudit != nil {
		a.svc.MediaLinkAudit(ctx, e.plugin, pmlink.ActionBundle, b.ID.String(),
			map[string]any{"count": len(ids), "parts": len(parts), "size": args.Size, "ttl_s": args.TTLSeconds})
	}
	return out, nil
}
