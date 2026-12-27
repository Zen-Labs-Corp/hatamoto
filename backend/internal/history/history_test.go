package history

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestKinds(t *testing.T) {
	ks := Kinds()
	if len(ks) != 10 {
		t.Fatalf("kinds = %d, want 10", len(ks))
	}
	seen := map[Kind]bool{}
	for _, k := range ks {
		if !k.Valid() || seen[k] {
			t.Errorf("kind %q invalid or duplicated", k)
		}
		seen[k] = true
	}
	if Kind("nope").Valid() || Kind("").Valid() {
		t.Error("unknown kind reported valid")
	}
	ks[0] = "x"
	if Kinds()[0] == "x" {
		t.Error("Kinds returns shared slice")
	}
}

func TestShortCircuitsWithoutDB(t *testing.T) {
	s := NewStore(nil)
	ctx := context.Background()
	if ok, err := s.MediaReferenced(ctx, "m", []string{"", ""}); ok || err != nil {
		t.Errorf("MediaReferenced = %v, %v", ok, err)
	}
	if n, err := s.Prune(ctx, time.Time{}); n != 0 || err != nil {
		t.Errorf("Prune = %d, %v", n, err)
	}
}

func TestMediaNeedles(t *testing.T) {
	const id = "0b9d6c1e-0000-4000-8000-000000000001"
	cases := []struct {
		name string
		keys []string
		want []string // nil: only the property checks
	}{
		{"id only", []string{id}, []string{id}},
		{"shared prefix", []string{id, "2026/01/a1b2c3d4.jpg", "2026/01/a1b2c3d4_medium.jpg", "2026/01/a1b2c3d4_large.webp"},
			[]string{id, "2026/01/a1b2c3d4"}},
		{"short prefix", []string{"a.jpg", "b.jpg"}, []string{"a.jpg", "b.jpg"}},
		{"cut inside a rune", []string{"media/日本語x.jpg", "media/日本語y.jpg"}, nil},
		{"rune cut by lead byte", []string{"media/aaaa日", "media/aaaa本"}, nil},
		{"single path", []string{id, "dir/unique.jpg"}, []string{id, "dir/unique.jpg"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := mediaNeedles(id, c.keys)
			if c.want != nil && !reflect.DeepEqual(got, c.want) {
				t.Errorf("needles = %q, want %q", got, c.want)
			}
			for _, n := range got {
				if !utf8.ValidString(n) {
					t.Errorf("needle %q is not valid UTF-8", n)
				}
			}
			for _, k := range c.keys {
				found := false
				for _, n := range got {
					found = found || strings.Contains(k, n)
				}
				if !found {
					t.Errorf("no needle of %q is inside key %q", got, k)
				}
			}
		})
	}
}

func TestLikeContains(t *testing.T) {
	for in, want := range map[string]string{
		"dir/a.jpg": "%dir/a.jpg%",
		"50%_off":   `%50\%\_off%`,
		`a\b`:       `%a\\b%`,
		`\%`:        `%\\\%%`,
	} {
		if got := likeContains(in); got != want {
			t.Errorf("likeContains(%q) = %q, want %q", in, got, want)
		}
	}
}
