package wpimport

import (
	"testing"

	"github.com/google/uuid"
)

func TestTermsChosen(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	all := map[string]bool{shortTerm(a): true, shortTerm(b): true, shortTerm(c): true}
	withoutB := map[string]bool{shortTerm(a): true, shortTerm(c): true}
	for _, tc := range []struct {
		name   string
		stored string
		now    []uuid.UUID
		exists map[string]bool
		want   bool
	}{
		{"same in another order", termsHash([]uuid.UUID{a, b}), []uuid.UUID{b, a}, all, false},
		{"one added", termsHash([]uuid.UUID{a}), []uuid.UUID{a, c}, all, true},
		{"one taken away", termsHash([]uuid.UUID{a, b}), []uuid.UUID{a}, all, true},
		{"its category was deleted", termsHash([]uuid.UUID{a, b}), []uuid.UUID{a}, withoutB, false},
		{"none, still none", termsHash(nil), nil, all, false},
		{"none, now one", termsHash(nil), []uuid.UUID{a}, all, true},
		{"imported before this was recorded", "", []uuid.UUID{a}, all, false},
	} {
		short := []string{}
		for _, id := range tc.now {
			short = append(short, shortTerm(id))
		}
		if got := termsChosen(tc.stored, short, tc.exists); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	many := make([]uuid.UUID, 64)
	for i := range many {
		many[i] = uuid.New()
	}
	if n := len(termsHash(many)); n > 600 {
		t.Errorf("the record of 64 terms is %d bytes; it is indexed", n)
	}
}
