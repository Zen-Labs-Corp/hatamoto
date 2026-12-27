package form

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/core/internal/i18n"
)

// reservedParams are query names the page handler reads itself.
var reservedParams = []string{"page", "submitted", "form_error"}

// ReservedParam reports whether name is a query parameter the site uses for
// its own purposes, so a field may not read it.
func ReservedParam(name string) bool {
	return slices.Contains(reservedParams, strings.TrimSpace(name))
}

// CanPrefill reports whether the field is a visible input that can start with
// a value: text-like inputs, select, radio and a checkbox without choices.
func CanPrefill(f FormField) bool {
	switch f.Type {
	case FieldTypeText, FieldTypeEmail, FieldTypePhone, FieldTypeTextarea,
		FieldTypeNumber, FieldTypeURL, FieldTypeDate, FieldTypeSelect, FieldTypeRadio:
		return true
	case FieldTypeCheckbox:
		return len(f.Options) == 0
	}
	return false
}

// PrefillValue returns the value to show in the field for the raw query value,
// or false when the field would refuse it or the value is over
// maxHiddenValueRunes (dropped, never cut). A single checkbox is ticked by
// 1, true, yes or on and then shows "true".
func PrefillValue(f FormField, raw string) (string, bool) {
	if !CanPrefill(f) {
		return "", false
	}
	raw = strings.TrimSpace(raw)
	if utf8.RuneCountInString(raw) > maxHiddenValueRunes {
		return "", false
	}
	if raw == "" {
		return "", false
	}
	if f.Type == FieldTypeCheckbox {
		switch strings.ToLower(raw) {
		case "1", "true", "yes", "on":
			return "true", true
		}
		return "", false
	}
	if f.Type == FieldTypeEmail && f.BlockFreeEmail && IsFreeEmail(raw) {
		return "", false
	}
	v, msg := validateAnswer(i18n.English(), &f, raw)
	if msg != "" {
		return "", false
	}
	switch x := v.(type) {
	case string:
		return x, x != ""
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	}
	return "", false
}
