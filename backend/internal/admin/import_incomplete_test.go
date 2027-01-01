package admin

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/wpimport"
)

// An old site that went away during the import left a green "Completed" above a
// list of network errors. The owner has to read that files are missing and why.
func TestImportOfASiteThatWentAwayIsIncomplete(t *testing.T) {
	g, f, ids := importRig(t)
	run := *f.runs[ids["done"]]
	run.ID, run.Incomplete = uuid.MustParse("00000000-0000-4000-8000-0000000000f1"), true
	res := *run.Result
	res.Errors = []wpimport.ItemError{
		{Kind: "media", ID: "9", Title: "https://old.example.com/a.pdf", Err: "old.example.com did not answer: its address was not found", Unreachable: true},
		{Kind: "media", ID: "10", Title: "https://old.example.com/b.jpg", Err: "HTTP 404"},
	}
	run.Result = &res
	get := func() string {
		return g.do("GET", "/admin/settings/import/wordpress/"+run.ID.String(), "owner-token", nil, nil).Body.String()
	}
	f.runs[run.ID] = &run
	body := get()
	for _, want := range []string{"Incomplete", "This import is incomplete", "The old site stopped answering, so 1 file is missing here.", "Retry failed media"} {
		if !strings.Contains(body, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	if strings.Contains(body, ">Completed<") {
		t.Error("report still says Completed")
	}
	if b := importRunBadge(adminEnglish(), &importjob.Run{Status: importjob.StatusRunning, Incomplete: true}); b.Label != "Importing" {
		t.Errorf("badge of a running retry = %q", b.Label)
	}

	// A file the old site does not have is no reason to call the import incomplete.
	res.Errors = res.Errors[1:]
	run.Incomplete = false
	if body = get(); strings.Contains(body, "incomplete") || !strings.Contains(body, "Completed") {
		t.Error("one missing file makes the import incomplete")
	}
}
