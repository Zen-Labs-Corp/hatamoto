package siteconfig

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/themestrings"
)

// ErrKeyNotAllowed is returned for a site setting that cannot be changed on a branch.
var ErrKeyNotAllowed = errors.New("setting is not allowed on a branch")

// themeExtraPrefix starts every theme_extra path.
const themeExtraPrefix = "theme_extra."

// branchColumns maps an allowlisted column key to its column; the SQL column
// name comes only from here, never from input.
var branchColumns = map[string]string{
	"company_name":  "company_name",
	"tagline":       "tagline",
	"logo_url":      "logo_url",
	"favicon_url":   "favicon_url",
	"primary_color": "primary_color",
}

// branchExtraPaths are the allowlisted fixed theme_extra paths.
var branchExtraPaths = map[string]bool{
	"theme_extra.colors.secondary":         true,
	"theme_extra.colors.accent":            true,
	"theme_extra.colors.background":        true,
	"theme_extra.colors.text":              true,
	"theme_extra.typography.fontFamily":    true,
	"theme_extra.typography.headingFamily": true,
	"theme_extra.borderRadius.sm":          true,
	"theme_extra.borderRadius.md":          true,
	"theme_extra.borderRadius.lg":          true,
}

// liveOnlyColumns lists every other column load reads, so a test forces a
// decision when a column is added.
var liveOnlyColumns = []string{
	"custom_domain", "theme_extra", "timezone", "homepage_entity_id",
	"notification_email", "postal_address", "language", "phone", "business_hours",
	"legacy_wp_redirects", "public_base_url", "setup_completed_at", "updated_at",
	"page_cache_enabled", "page_cache_ttl_secs", "page_cache_ttl_seconds",
	"page_cache_max_mb", "page_preload_enabled", "page_preload_interval_seconds",
	"page_preload_mode", "page_preload_after_changes",
	"locales", "prefix_all", "x_default_locale",
	"business_profile", "locale_profiles", "sitemap_naming", "menus_seeded_at",
	"compress_responses", "two_factor_policy",
	"site_access_mode", "site_access_retry_after", "site_access_password_hash",
	"site_access_epoch", "site_access_heading", "site_access_message",
	"entity_versions_keep", "audit_retention_days", "agent_audit_retention_days",
	"admin_brand_name", "admin_logo_url", "admin_accent",
	"admin_managed_by_text", "admin_managed_by_url",
	"visitor_entry", "review_enabled", "csp_enforce",
	"public_content_api", "public_content_api_as_of", "mcp_oauth_enabled",
	"media_max_doc_mb", "media_max_av_mb", "admin_language",
}

// branchSegmentRE is what one theme string path segment (theme or tag) must match.
var branchSegmentRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// BranchKeyAllowed reports whether a site settings key may be changed on a branch.
func BranchKeyAllowed(path string) bool {
	if _, ok := branchColumns[path]; ok {
		return true
	}
	if branchExtraPaths[path] {
		return true
	}
	segs := strings.Split(path, ".")
	return len(segs) == 5 && segs[0] == "theme_extra" && segs[1] == "themeStrings" &&
		branchSegmentRE.MatchString(segs[2]) && branchSegmentRE.MatchString(segs[3]) &&
		themestrings.ValidKey(segs[4])
}

// extraSegments returns the theme_extra path below the column name, or nil
// when path is not a theme_extra path.
func extraSegments(path string) []string {
	rest, ok := strings.CutPrefix(path, themeExtraPrefix)
	if !ok {
		return nil
	}
	return strings.Split(rest, ".")
}

// parseExtra decodes a raw theme_extra document; empty or null is an empty map.
func parseExtra(raw []byte) (map[string]any, error) {
	m := map[string]any{}
	if len(raw) == 0 {
		return m, nil
	}
	if err := jsonx.Unmarshal(raw, &m, jsonx.StoredLoose); err != nil {
		return nil, fmt.Errorf("failed to decode theme_extra: %w", err)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

// extraGet reads the nested value at segs.
func extraGet(m map[string]any, segs []string) (any, bool) {
	var cur any = m
	for _, s := range segs {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = obj[s]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// extraSet sets the nested value at segs, creating parents; on del it removes
// the leaf and prunes parents left empty.
func extraSet(m map[string]any, segs []string, v any, del bool) {
	if len(segs) == 0 {
		return
	}
	head := segs[0]
	if len(segs) == 1 {
		if del {
			delete(m, head)
		} else {
			m[head] = v
		}
		return
	}
	child, ok := m[head].(map[string]any)
	if !ok {
		if del {
			return
		}
		child = map[string]any{}
		m[head] = child
	}
	extraSet(child, segs[1:], v, del)
	if del && len(child) == 0 {
		delete(m, head)
	}
}

// columnValue returns the Config field of an allowlisted column key.
func columnValue(cfg *Config, path string) (string, bool) {
	switch path {
	case "company_name":
		return cfg.CompanyName, true
	case "tagline":
		return cfg.Tagline, true
	case "logo_url":
		return cfg.LogoURL, true
	case "favicon_url":
		return cfg.FaviconURL, true
	case "primary_color":
		return cfg.PrimaryColor, true
	}
	return "", false
}

// KeyValue returns the key's value in cfg as JSON (ok is false when absent).
// Column keys are always present, as JSON strings.
func KeyValue(cfg *Config, path string) (jsontext.Value, bool) {
	if !BranchKeyAllowed(path) {
		return nil, false
	}
	if s, ok := columnValue(cfg, path); ok {
		b, err := jsonx.Marshal(s)
		return b, err == nil
	}
	m, err := parseExtra(cfg.ThemeExtra)
	if err != nil {
		return nil, false
	}
	v, ok := extraGet(m, extraSegments(path))
	if !ok {
		return nil, false
	}
	b, err := jsonx.Marshal(v, jsonx.Output)
	return b, err == nil
}

// WithKey returns a copy of cfg with the key set, or removed when del, for showing
// the branch value in the admin. A removed column becomes empty text.
func WithKey(cfg Config, path string, value jsontext.Value, del bool) (Config, error) {
	if !BranchKeyAllowed(path) {
		return cfg, fmt.Errorf("%w: %q", ErrKeyNotAllowed, path)
	}
	if col, ok := branchColumns[path]; ok {
		s, err := decodeColumn(col, value, del)
		if err != nil {
			return cfg, err
		}
		switch path {
		case "company_name":
			cfg.CompanyName = s
		case "tagline":
			cfg.Tagline = s
		case "logo_url":
			cfg.LogoURL = s
		case "favicon_url":
			cfg.FaviconURL = s
		case "primary_color":
			cfg.PrimaryColor = s
		}
		return cfg, nil
	}
	raw, err := rebuildExtra(cfg.ThemeExtra, path, value, del)
	if err != nil {
		return cfg, err
	}
	cfg.ThemeExtra = raw
	return cfg, nil
}

// decodeColumn turns a JSON string value into the column text; del gives "".
func decodeColumn(col string, value jsontext.Value, del bool) (string, error) {
	if del {
		if col == "company_name" {
			return "", fmt.Errorf("%w: company_name cannot be removed", ErrKeyNotAllowed)
		}
		return "", nil
	}
	var s string
	if err := jsonx.Unmarshal(value, &s, jsonx.Stored); err != nil {
		return "", fmt.Errorf("failed to decode %s as text: %w", col, err)
	}
	return s, nil
}

// rebuildExtra applies one key change to a raw theme_extra document.
func rebuildExtra(raw []byte, path string, value jsontext.Value, del bool) (jsontext.Value, error) {
	m, err := parseExtra(raw)
	if err != nil {
		return nil, err
	}
	var v any
	if !del {
		if err := jsonx.Unmarshal(value, &v, jsonx.Stored); err != nil {
			return nil, fmt.Errorf("failed to decode value for %s: %w", path, err)
		}
	}
	extraSet(m, extraSegments(path), v, del)
	out, err := jsonx.Marshal(m, jsonx.Output)
	if err != nil {
		return nil, fmt.Errorf("failed to encode theme_extra: %w", err)
	}
	return out, nil
}

// KeyValueTx reads one key of the live row inside tx, locking the row FOR UPDATE.
func KeyValueTx(ctx context.Context, tx pgx.Tx, path string) (jsontext.Value, bool, error) {
	return keyValueTx(ctx, tx, path, " FOR UPDATE")
}

// KeyValueReadTx reads one key of the live row inside tx without a row lock, so
// it also works in a read-only transaction.
func KeyValueReadTx(ctx context.Context, tx pgx.Tx, path string) (jsontext.Value, bool, error) {
	return keyValueTx(ctx, tx, path, "")
}

// keyValueTx is KeyValueTx with the row lock clause lock ("" or " FOR UPDATE";
// a constant, never input).
func keyValueTx(ctx context.Context, tx pgx.Tx, path, lock string) (jsontext.Value, bool, error) {
	if !BranchKeyAllowed(path) {
		return nil, false, fmt.Errorf("%w: %q", ErrKeyNotAllowed, path)
	}
	if col, ok := branchColumns[path]; ok {
		var s *string
		if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT %s FROM hatamoto_site_config WHERE id = TRUE%s`, col, lock)).Scan(&s); err != nil {
			return nil, false, fmt.Errorf("failed to read %s: %w", path, err)
		}
		if s == nil {
			return nil, false, nil
		}
		b, err := jsonx.Marshal(*s)
		return b, err == nil, err
	}
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT theme_extra FROM hatamoto_site_config WHERE id = TRUE`+lock).Scan(&raw); err != nil {
		return nil, false, fmt.Errorf("failed to read theme_extra: %w", err)
	}
	m, err := parseExtra(raw)
	if err != nil {
		return nil, false, err
	}
	v, ok := extraGet(m, extraSegments(path))
	if !ok {
		return nil, false, nil
	}
	b, err := jsonx.Marshal(v, jsonx.Output)
	if err != nil {
		return nil, false, fmt.Errorf("failed to encode %s: %w", path, err)
	}
	return b, true, nil
}

// SetKeyTx writes one key in tx: a column UPDATE, or theme_extra rebuilt in Go
// (parents created; on del the leaf is removed and empty parents pruned). It
// bumps updated_at and does NOT invalidate the cache (the writer's After does).
func SetKeyTx(ctx context.Context, tx pgx.Tx, path string, value jsontext.Value, del bool) error {
	if !BranchKeyAllowed(path) {
		return fmt.Errorf("%w: %q", ErrKeyNotAllowed, path)
	}
	if col, ok := branchColumns[path]; ok {
		s, err := decodeColumn(col, value, del)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE hatamoto_site_config SET %s = $1, updated_at = NOW() WHERE id = TRUE`, col), s); err != nil {
			return fmt.Errorf("failed to write %s: %w", path, err)
		}
		return nil
	}
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT theme_extra FROM hatamoto_site_config WHERE id = TRUE FOR UPDATE`).Scan(&raw); err != nil {
		return fmt.Errorf("failed to read theme_extra: %w", err)
	}
	out, err := rebuildExtra(raw, path, value, del)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE hatamoto_site_config SET theme_extra = $1::jsonb, updated_at = NOW() WHERE id = TRUE`, []byte(out)); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}
