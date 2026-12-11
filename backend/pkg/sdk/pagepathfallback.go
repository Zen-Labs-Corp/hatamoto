package sdk

import "fmt"

// validatePagePathFallback checks Manifest.PagePathFallback (SDK 0.32). It is
// inert when the flag is off, so older manifests are unaffected.
func (m Manifest) validatePagePathFallback() error {
	if !m.PagePathFallback {
		return nil
	}
	if len(m.PagePathPrefixes) == 0 {
		return fmt.Errorf("sdk: plugin %q: page_path_fallback needs at least one page_path_prefixes entry", m.Name)
	}
	if ok, _ := Satisfies("0.31.0", m.SDK); ok {
		return fmt.Errorf("sdk: plugin %q: page_path_fallback needs SDK 0.32: declare \"sdk\": \"^0.32\"", m.Name)
	}
	return nil
}
