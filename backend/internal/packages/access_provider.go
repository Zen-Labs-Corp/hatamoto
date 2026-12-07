package packages

import (
	"errors"
	"fmt"

	"hatamoto.dev/sdk"
)

// ErrAccessProviderTaken is returned when a plugin declares access_provider
// while another installed plugin already does.
var ErrAccessProviderTaken = errors.New("package: another plugin is already the access provider")

// accessProviderConflict returns ErrAccessProviderTaken when p declares
// access_provider and another plugin among rows does. Disabled plugins count,
// so enabling one never surprises; a package being removed does not, and the
// plugin itself (an upgrade) is skipped.
func accessProviderConflict(rows []Row, p *Package) error {
	if p.Kind != KindPlugin {
		return nil
	}
	man, err := p.PluginManifest()
	if err != nil || !man.AccessProvider {
		return nil
	}
	for _, r := range rows {
		if r.Kind != KindPlugin || r.Name == p.Name || r.State == StateUninstalling {
			continue
		}
		var other sdk.Manifest
		if decodeManifest(r.Manifest, &other) != nil {
			continue
		}
		if other.AccessProvider {
			return fmt.Errorf("%w: %q", ErrAccessProviderTaken, r.Name)
		}
	}
	return nil
}
