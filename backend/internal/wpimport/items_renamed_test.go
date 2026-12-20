package wpimport

import (
	"fmt"
	"testing"
)

func TestRenamedWarning(t *testing.T) {
	if got := renamedWarning(nil); got != "" {
		t.Errorf("no renamed items: %q, want no warning", got)
	}
	one := []string{`page "Home" home -> home-2`}
	if got, want := renamedWarning(one), `1 item was saved under a numbered slug because its slug is taken on this site: page "Home" home -> home-2`; got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	var many []string
	for i := range 7 {
		many = append(many, fmt.Sprintf("post %q p%d -> p%d-2", fmt.Sprint(i), i, i))
	}
	want := `7 items were saved under a numbered slug because their slug is taken on this site: post "0" p0 -> p0-2, post "1" p1 -> p1-2, post "2" p2 -> p2-2, post "3" p3 -> p3-2, post "4" p4 -> p4-2 and 2 more`
	if got := renamedWarning(many); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
