//go:build integration

package app

import (
	"testing"

	"hatamoto.dev/core/internal/wpimport"
)

// An item closed for comments in WordPress stays without a form here, and a
// setting the owner changed since survives a re-sync.
func TestWordPressImportKeepsCommentsClosed_Integration(t *testing.T) {
	r := newWPRig(t, modesSite)
	dump := modesDump()
	dump.Items[1].CommentsClosed = true // the post Other, which shows a comment
	dump.Items[1].Comments = []wpimport.Comment{{ID: "1", AuthorName: "Ann", AuthorEmail: "ann@example.test", Content: "Hi", Approved: "1", Date: dump.Items[1].Date}}
	dump.Items[2].CommentsClosed = true // the page About
	dump.Items[3].CommentsClosed = true // the page Team
	r.run(dump, false)

	mode := func(id string) string {
		return r.str(`SELECT coalesce((SELECT c.mode FROM hatamoto_comment_entities c JOIN hatamoto_entities e ON e.id = c.entity_id
			WHERE e.metadata->>'import_key' = $1), 'none')`, "wp:old.example.test:"+id)
	}
	for id, want := range map[string]string{"10": "none", "11": "closed", "20": "hidden", "21": "hidden"} {
		if got := mode(id); got != want {
			t.Errorf("item %s: %q, want %q", id, got, want)
		}
	}

	if _, err := r.deps.DB.Pool().Exec(r.ctx, `UPDATE hatamoto_comment_entities SET mode = 'open'
		WHERE entity_id = (SELECT id FROM hatamoto_entities WHERE metadata->>'import_key' = 'wp:old.example.test:21')`); err != nil {
		t.Fatal(err)
	}
	r.run(dump, false)
	if got := mode("21"); got != "open" {
		t.Errorf("after a re-sync the owner's setting is %q, want open", got)
	}
}
