//go:build integration

package wpimport

import (
	"log/slog"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

// A Theme Builder footer becomes a layout part that nobody sees until it is
// switched on, and a second run leaves the owner's edits to it alone.
func TestImportDiviLayoutPart_Integration(t *testing.T) {
	const footer = `<item><title>Global</title><link>https://old.example.test/et_footer_layout/global/</link><content:encoded><![CDATA[[et_pb_section fb_built="1"][et_pb_row][et_pb_column type="4_4"][et_pb_text]<p>ABN 00 000 000 000</p>[/et_pb_text][et_pb_menu][/et_pb_menu][/et_pb_column][/et_pb_row][/et_pb_section]]]></content:encoded><wp:post_id>9001</wp:post_id><wp:post_name>global</wp:post_name><wp:status>publish</wp:status><wp:post_type>et_footer_layout</wp:post_type></item>`
	x := diviWXR(t)
	i := strings.LastIndex(x, "</channel>")
	e := newACFEnv(t, x[:i]+footer+x[i:])
	dropDiviForms(e)
	t.Cleanup(func() { dropDiviForms(e) })
	if _, err := entity.EnsureReuseSchemas(e.ctx, e.db.Pool(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	part := func() string {
		return e.text(`SELECT coalesce(string_agg(name || '|' || (attributes->>'slot') || '|' || (attributes->'page_doc')::text, ' '), '') FROM hatamoto_entities WHERE metadata->>'import_key' = $1`, KeyPrefix(e.srv.URL)+"9001")
	}
	run := func() *Result { // the steps of acfEnv.run, then this one
		r := e.run()
		if err := r.importDiviParts(e.ctx); err != nil {
			t.Fatal(err)
		}
		return r.res
	}
	res := run()
	if got := part(); !strings.HasPrefix(got, "Divi footer|footer|") || !strings.Contains(got, "ABN 00 000 000 000") || !strings.Contains(got, `"menu"`) {
		t.Fatalf("part = %s, warnings %q", got, res.Warnings)
	}
	if w := strings.Join(res.Warnings, "\n"); !strings.Contains(w, `"Divi footer" saved as 1 layout part, not switched on`) {
		t.Errorf("warnings = %s", w)
	}
	if _, err := e.db.Pool().Exec(e.ctx, `UPDATE hatamoto_entities SET name = 'My footer' WHERE metadata->>'import_key' = $1`, KeyPrefix(e.srv.URL)+"9001"); err != nil {
		t.Fatal(err)
	}
	res = run()
	if got := part(); !strings.HasPrefix(got, "My footer|footer|") {
		t.Errorf("after a second run the part = %.60s", got)
	}
	if w := strings.Join(res.Warnings, "\n"); strings.Contains(w, "Theme Builder") {
		t.Errorf("second run warnings = %s", w)
	}
}
