package sdk

import (
	"fmt"
	"slices"
)

// PermMediaPrivate (SDK 0.32.0) lets a plugin mint expiring links to files of
// private media folders (media.sign, media.bundle) and see private items in
// media.list and media.get when it also holds media.read. A warning
// permission; declare ^0.32.
const PermMediaPrivate Permission = "media.private"

// Host functions of the SDK 0.32 contract (private media).
const (
	// FnMediaSign is media.sign: MediaSignArgs -> []MediaLink.
	FnMediaSign = "media.sign"
	// FnMediaBundle is media.bundle: MediaBundleArgs -> MediaBundle.
	FnMediaBundle = "media.bundle"
)

// Limits of media.sign and media.bundle.
const (
	MaxMediaSignIDs      = 500
	MaxMediaBundleIDs    = 10000
	MinMediaLinkTTL      = 60    // seconds
	MaxMediaLinkTTL      = 86400 // 1 day
	MaxMediaLinkFilename = 200   // characters

	// MaxMediaBundlePartBytes bounds one part of a bundle.
	MaxMediaBundlePartBytes int64 = 4 << 30
	// MediaBundleStreams is the number of bundle streams served at once.
	MediaBundleStreams = 2
)

// Sizes of a media item a link can point at.
const (
	MediaSizeThumbnail = "thumbnail"
	MediaSizeMedium    = "medium"
	MediaSizeLarge     = "large"
	MediaSizeOriginal  = "original"
)

// MediaSignArgs is the argument of media.sign.
type MediaSignArgs struct {
	IDs        []string `json:"ids"`
	Size       string   `json:"size"`
	TTLSeconds int      `json:"ttl_s"`
	Download   bool     `json:"download,omitempty"`
	Filename   string   `json:"filename,omitempty"`
}

// MediaLink is one result of media.sign.
type MediaLink struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"` // RFC 3339 UTC
}

// MediaBundleArgs is the argument of media.bundle.
type MediaBundleArgs struct {
	IDs        []string `json:"ids"`
	Size       string   `json:"size"`
	Name       string   `json:"name"`
	TTLSeconds int      `json:"ttl_s"`
}

// MediaBundle is the result of media.bundle.
type MediaBundle struct {
	Parts []MediaBundlePart `json:"parts"`
}

// MediaBundlePart is one downloadable ZIP of a bundle.
type MediaBundlePart struct {
	URL   string `json:"url"`
	Bytes int64  `json:"bytes"`
}

// validateMediaPrivate checks that a manifest asking for media.private does
// not admit SDK 0.31.0, which has no such permission.
func (m Manifest) validateMediaPrivate() error {
	if !slices.Contains(m.Permissions, PermMediaPrivate) {
		return nil
	}
	if ok, _ := Satisfies("0.31.0", m.SDK); ok {
		return fmt.Errorf("sdk: plugin %q: permission %q needs SDK 0.32: declare \"sdk\": \"^0.32\"", m.Name, PermMediaPrivate)
	}
	return nil
}
