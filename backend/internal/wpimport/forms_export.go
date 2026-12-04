package wpimport

import (
	"bytes"
	"fmt"
	"io"
	"sort"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
)

const (
	// MaxFormFileBytes caps one uploaded form export file. Real exports are
	// tens of KiB; the cap is the PHP reader's, so a .nff is never accepted
	// here and then refused by the parser.
	MaxFormFileBytes = phpMaxLen
	// MaxFormFiles is how many form export files one import takes.
	MaxFormFiles = 8
)

// ParseFormExport sniffs one uploaded export and parses it as a Gravity Forms,
// WPForms or Ninja Forms file. The file is data only and never executed. All
// results are Via ViaExport; refusals wrap ErrFormFile.
func ParseFormExport(r io.Reader) ([]SourceForm, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxFormFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read the form export: %w", err)
	}
	if len(b) > MaxFormFileBytes {
		return nil, fmt.Errorf("%w: the file is larger than %d MiB", ErrFormFile, MaxFormFileBytes>>20)
	}
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	if bytes.HasPrefix(b, []byte("a:")) {
		return ParseNinjaExport(bytes.NewReader(b))
	}
	if len(b) == 0 || b[0] != '{' && b[0] != '[' {
		return nil, errFormShape
	}
	var root any
	if err := jsonx.Unmarshal(b, &root, jsonx.StoredLoose); err != nil {
		return nil, errFormShape
	}
	sample := firstFormObject(root)
	if sample == nil {
		return nil, errFormShape
	}
	switch formExportKind(sample) {
	case PluginNinja:
		return ParseNinjaExport(bytes.NewReader(b))
	case PluginWPForms:
		return ParseWPFormsExport(bytes.NewReader(b))
	case PluginGF:
		return ParseGFExport(bytes.NewReader(b))
	}
	return nil, errFormShape
}

var errFormShape = fmt.Errorf("%w: expected a Gravity Forms, WPForms or Ninja Forms export (.json or .nff)", ErrFormFile)

// firstFormObject finds the first form-like object of an export: the root
// itself, or the first object in a list or in an object keyed by form id.
func firstFormObject(root any) map[string]any {
	switch v := root.(type) {
	case []any:
		for _, e := range v {
			if m, ok := e.(map[string]any); ok {
				return m
			}
		}
	case map[string]any:
		if isFormShaped(v) {
			return v
		}
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if m, ok := v[k].(map[string]any); ok && isFormShaped(m) {
				return m
			}
		}
	}
	return nil
}

// isFormShaped reports whether m looks like one form definition.
func isFormShaped(m map[string]any) bool {
	for _, k := range []string{"fields", "actions", "settings", "title"} {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

// formExportKind names the plugin whose export has the shape of m, "" if none.
func formExportKind(m map[string]any) string {
	settings, _ := m["settings"].(map[string]any)
	if _, ok := m["actions"]; ok {
		return PluginNinja
	}
	if _, ok := m["field_id"]; ok {
		return PluginWPForms
	}
	if _, ok := settings["form_title"]; ok {
		return PluginWPForms
	}
	if _, ok := m["fields"].(map[string]any); ok && settings != nil {
		return PluginWPForms
	}
	if _, ok := m["fields"].([]any); ok && settings != nil {
		// Ninja Forms keeps its title and key under settings with a field list.
		if _, ok := settings["title"]; ok {
			return PluginNinja
		}
	}
	if _, ok := m["fields"]; ok {
		return PluginGF
	}
	if _, ok := m["title"]; ok && !strings.HasPrefix(fmt.Sprint(m["title"]), "<") {
		return PluginGF
	}
	return ""
}
