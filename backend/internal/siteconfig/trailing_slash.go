package siteconfig

import (
	"context"
	"encoding/json/jsontext"
	"errors"

	"hatamoto.dev/core/internal/jsonx"
)

// TrailingSlashKey is the theme settings key that holds the trailing-slash
// setting (JSON true: every public page has one address ending in "/"). The
// admin writes it with PatchThemeExtra.
const TrailingSlashKey = "trailingSlash"

// ParseTrailingSlash reads the trailingSlash key of the theme settings JSON. A
// missing or unreadable value is false (the default, no slash).
func ParseTrailingSlash(themeExtra []byte) bool {
	var top map[string]jsontext.Value
	if err := jsonx.Unmarshal(themeExtra, &top, jsonx.StoredLoose); err != nil {
		return false
	}
	var on bool
	if err := jsonx.Unmarshal(top[TrailingSlashKey], &on, jsonx.StoredLoose); err != nil {
		return false
	}
	return on
}

// TrailingSlash reports whether the site uses the slash form of public URLs.
func (c *Config) TrailingSlash() bool {
	return c != nil && ParseTrailingSlash(c.ThemeExtra)
}

// SetTrailingSlash stores the setting without touching other theme keys.
func (s *Store) SetTrailingSlash(ctx context.Context, on bool) error {
	v := jsontext.Value("false")
	if on {
		v = jsontext.Value("true")
	}
	return s.PatchThemeExtra(ctx, TrailingSlashKey, v)
}

// TrailingSlashSource is the reader wired into the URL registry
// (URLRegistry().SetTrailingSlash). No settings row reads as off.
func (s *Store) TrailingSlashSource() func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		cfg, err := s.Get(ctx)
		if errors.Is(err, ErrNotConfigured) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return cfg.TrailingSlash(), nil
	}
}
