package i18n_test

import (
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func TestTemplateText(t *testing.T) {
	adm := adminFixture(t)
	l := i18n.NewAdminResolver(adm, nil).For("en")
	tests := []struct {
		name string
		id   string
		args []any
		want string
	}{
		{"no args", "admin.t.hello", nil, "Hello {name}"},
		{"name value", "admin.t.hello", []any{"name", "Ann"}, "Hello Ann"},
		{"count plural one", "admin.t.items", []any{1}, "1 item"},
		{"count plural other", "admin.t.items", []any{3}, "3 items"},
		{"int64 count", "admin.t.items", []any{int64(3)}, "3 items"},
		{"whole float count", "admin.t.items", []any{float64(2)}, "2 items"},
		{"fractional float is no count", "admin.t.hello", []any{2.5, "x"}, "Hello {name}"},
		{"odd trailing arg ignored", "admin.t.hello", []any{"name", "Ann", "extra"}, "Hello Ann"},
		{"non-string value", "admin.t.hello", []any{"name", 42}, "Hello 42"},
	}
	for _, tc := range tests {
		if got := i18n.TemplateText(l, tc.id, tc.args...); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
