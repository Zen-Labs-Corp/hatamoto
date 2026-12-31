package packages

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// VersionRow is one kept package version (hatamoto_package_versions), without its bytes.
type VersionRow struct {
	Kind                               Kind
	Name, Version, SHA256, SignerKeyID string
	DeveloperKey                       string
	Source                             Source
	Developer                          bool
	CreatedAt                          time.Time
	// Manifest is the archive's manifest; only Store.Version fills it (the
	// list does not read archives). A plugin's usable check needs it.
	Manifest jsontext.Value
}

// Row is the version as a package row, for the usable and trust checks. It has
// no DisabledReason: a revocation of the live row is checked separately.
func (v VersionRow) Row() Row {
	return Row{Kind: v.Kind, Name: v.Name, Version: v.Version, SHA256: v.SHA256,
		SignerKeyID: v.SignerKeyID, Source: v.Source, Developer: v.Developer, DeveloperKey: v.DeveloperKey, Manifest: v.Manifest}
}

// Versions lists the kept versions of one package, newest first, without their bytes.
func (s *Store) Versions(ctx context.Context, kind Kind, name string) ([]VersionRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT kind, name, version, sha256, COALESCE(signer_key_id, ''), source, developer,
		COALESCE(developer_key, ''), created_at FROM hatamoto_package_versions
		WHERE kind = $1 AND name = $2 ORDER BY created_at DESC, sha256 DESC`, string(kind), name)
	if err != nil {
		return nil, fmt.Errorf("packages: versions %s %q: %w", kind, name, err)
	}
	defer rows.Close()
	var out []VersionRow
	for rows.Next() {
		var v VersionRow
		var k, src string
		if err := rows.Scan(&k, &v.Name, &v.Version, &v.SHA256, &v.SignerKeyID, &src, &v.Developer, &v.DeveloperKey, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("packages: scan version: %w", err)
		}
		v.Kind, v.Source = Kind(k), Source(src)
		out = append(out, v)
	}
	return out, rows.Err()
}

// Version loads a kept package version and parses its archive. It returns
// ErrNotFound when that version was never kept. Parse does not verify the
// signature; callers do.
func (s *Store) Version(ctx context.Context, kind Kind, name, sha string) (*Package, VersionRow, error) {
	var v VersionRow
	var k, src string
	var data []byte
	err := s.pool.QueryRow(ctx, `SELECT kind, name, version, sha256, COALESCE(signer_key_id, ''), source, developer,
		COALESCE(developer_key, ''), created_at, data
		FROM hatamoto_package_versions WHERE kind = $1 AND name = $2 AND sha256 = $3`, string(kind), name, sha).
		Scan(&k, &v.Name, &v.Version, &v.SHA256, &v.SignerKeyID, &src, &v.Developer, &v.DeveloperKey, &v.CreatedAt, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, v, ErrNotFound
	}
	if err != nil {
		return nil, v, fmt.Errorf("packages: version %s %q: %w", kind, name, err)
	}
	v.Kind, v.Source = Kind(k), Source(src)
	p, err := Parse(data, DefaultLimits)
	if p != nil {
		v.Manifest = p.Manifest
	}
	return p, v, err
}
