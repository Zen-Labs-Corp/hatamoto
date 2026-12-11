package packages

import (
	"errors"
	"fmt"

	"hatamoto.dev/sdk"
)

// ErrPageFallbackTaken is returned when a plugin declares page_path_fallback
// for a prefix another installed plugin already declares it for.
var ErrPageFallbackTaken = errors.New("package: another plugin already serves this page path fallback")

// pageFallbackConflict returns ErrPageFallbackTaken when p declares
// page_path_fallback on a prefix another plugin among rows also declares it
// on. Disabled plugins count, so enabling one never surprises; a package being
// removed does not, and the plugin itself (an upgrade) is skipped.
func pageFallbackConflict(rows []Row, p *Package) error {
	if p.Kind != KindPlugin {
		return nil
	}
	man, err := p.PluginManifest()
	if err != nil || !man.PagePathFallback {
		return nil
	}
	for _, r := range rows {
		if r.Kind != KindPlugin || r.Name == p.Name || r.State == StateUninstalling {
			continue
		}
		var other sdk.Manifest
		if decodeManifest(r.Manifest, &other) != nil || !other.PagePathFallback {
			continue
		}
		for _, prefix := range man.PagePathPrefixes {
			for _, theirs := range other.PagePathPrefixes {
				if prefix == theirs {
					return fmt.Errorf("%w: prefix %q is served by plugin %q", ErrPageFallbackTaken, prefix, r.Name)
				}
			}
		}
	}
	return nil
}

// otherFallbackPrefixes maps each page_path_fallback prefix of an enabled,
// installed plugin other than self to that plugin, whether or not it is loaded
// yet (the load-time check).
func otherFallbackPrefixes(rows []Row, self string) map[string]string {
	out := map[string]string{}
	for _, r := range rows {
		if r.Kind != KindPlugin || r.Name == self || !r.Enabled || r.State != StateInstalled {
			continue
		}
		var man sdk.Manifest
		if decodeManifest(r.Manifest, &man) != nil || !man.PagePathFallback {
			continue
		}
		for _, prefix := range man.PagePathPrefixes {
			out[prefix] = r.Name
		}
	}
	return out
}
