package platformimport

import (
	"testing"

	"hatamoto.dev/core/internal/entity"
)

func TestKeepStoredAccess(t *testing.T) {
	cases := []struct {
		name, stored, incoming string
		want                   string // access of the item afterwards
		warn                   bool
	}{
		{"stricter in export wins (only_free to only_paid)", `{"access":{"level":"members"}}`, `{"content":"x","access":{"level":"paid"}}`, "paid", true},
		{"wider in export loses", `{"access":{"level":"paid"}}`, `{"content":"x","access":{"level":"members"}}`, "paid", true},
		{"public export keeps stored", `{"access":{"level":"members"}}`, `{"content":"x"}`, "members", true},
		{"stored public takes the export", `{"title":"t"}`, `{"content":"x","access":{"level":"paid"}}`, "paid", false},
		{"same level is silent", `{"access":"members"}`, `{"content":"x","access":{"level":"members"}}`, "members", false},
		{"stored tiers kept against paid", `{"access":{"level":"tiers","tiers":["gold"]}}`, `{"content":"x","access":{"level":"paid"}}`, "tiers", true},
		{"paid beats stored members over tiers rank", `{"access":{"level":"members"}}`, `{"content":"x","access":{"level":"tiers","tiers":["gold"]}}`, "tiers", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ii := entity.ImportItem{Attributes: []byte(c.incoming)}
			warn, err := keepStoredAccess(&ii, &entity.Entity{Attributes: []byte(c.stored)})
			if err != nil {
				t.Fatal(err)
			}
			if got := string(entity.AccessOf(ii.Attributes).Level); got != c.want {
				t.Errorf("access %s, want %s", got, c.want)
			}
			if (warn != "") != c.warn {
				t.Errorf("warning %q, want warning: %v", warn, c.warn)
			}
		})
	}
}
