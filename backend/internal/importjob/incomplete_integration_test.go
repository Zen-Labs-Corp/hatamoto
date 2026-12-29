//go:build integration

package importjob

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/wpimport"
)

// The list of earlier imports says which one is incomplete, too.
func TestRunWithUnreachableFilesIsIncomplete(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	for name, c := range map[string]struct {
		e    wpimport.ItemError
		want bool
	}{
		"site gone":         {wpimport.ItemError{Kind: "media", ID: "9", Title: "https://old.example.test/a.pdf", Err: "x", Unreachable: true}, true},
		"file not there":    {wpimport.ItemError{Kind: "media", ID: "9", Title: "https://old.example.test/a.pdf", Err: "HTTP 404"}, false},
		"text that says so": {wpimport.ItemError{Kind: "entity", ID: "9", Title: `"unreachable": true`, Err: "x"}, false},
	} {
		id := r.runWithReport("completed", &wpimport.Result{RunID: uuid.New(), Report: &wpimport.Report{Source: "wordpress:old.example.test"}, Errors: []wpimport.ItemError{c.e}})
		run, err := r.m.Get(ctx, id)
		if err != nil || run.Incomplete != c.want {
			t.Errorf("%s: Get: %v, %v; want %v", name, run.Incomplete, err, c.want)
		}
		runs, err := r.m.Recent(ctx, 50)
		found := false
		for _, got := range runs {
			if got.ID == id {
				found = got.Incomplete == c.want
			}
		}
		if err != nil || !found {
			t.Errorf("%s: Recent is wrong (%v)", name, err)
		}
	}
}
