package admin

import (
	"context"
	"encoding/json/jsontext"
	"net/url"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/schemaimpact"
)

// themeRefs stands in for a scanned theme: single-event.html reads two fields at line 12.
var themeRefs = []schemaimpact.Package{{Kind: "theme", Name: "fancy", Active: true, Refs: []schemaimpact.Ref{
	{File: "layouts/single-event.html", Line: 12, Field: "featured", Schema: "service", Certain: true},
	{File: "layouts/single.html", Line: 3, Field: "featured"},
}}}

// impactRig is a content rig whose impact hook records the renames it is given.
type impactRig struct {
	*contentRig
	renames []map[string]string
}

func newImpactRig(t *testing.T) *impactRig {
	t.Helper()
	ir := &impactRig{}
	ir.contentRig = newContentRigWith(t, func(d *Deps) {
		d.Content.SchemaImpact = func(_ context.Context, cur *entity.EntitySchema, proposed jsontext.Value, renames map[string]string) (*schemaimpact.Report, error) {
			ir.renames = append(ir.renames, renames)
			return schemaimpact.Build(cur, proposed, renames, themeRefs)
		}
	})
	return ir
}

// proposed is the schema the editor would build from the rows.
func (c *contentRig) proposed(t *testing.T, rows []schemaField) jsontext.Value {
	t.Helper()
	s, ok := buildSchema(c.service.Schema, rows)
	if !ok {
		t.Fatal("rows do not build")
	}
	return s
}

func dropRow(f url.Values, key string) {
	f["field"] = slices.DeleteFunc(f["field"], func(k string) bool { return k == key })
}

func TestSchemaBreakingSaveNeedsConfirm(t *testing.T) {
	t.Parallel()
	c := newImpactRig(t)
	path := "/admin/settings/types/" + fid(1).String()
	before := string(c.service.Schema)

	rec := c.post(path, schemaPost(c.contentRig, func(f url.Values) { dropRow(f, "r2") }))
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "Tick the box to save this breaking change") {
		t.Fatalf("unconfirmed: %d\n%s", rec.Code, rec.Body)
	}
	if string(c.service.Schema) != before {
		t.Fatal("a refused save wrote the schema")
	}

	rows := fieldRows(c.service.Schema)
	token, _ := entity.ConfirmToken(c.service.Schema, c.proposed(t, slices.DeleteFunc(slices.Clone(rows), func(r schemaField) bool { return r.Key == "r2" })))
	// a token from some other change does not confirm this one
	rec = c.post(path, schemaPost(c.contentRig, func(f url.Values) { dropRow(f, "r2"); f.Set("confirm_breaking", "0000") }))
	if rec.Code != 422 {
		t.Fatalf("wrong token: %d", rec.Code)
	}
	rec = c.post(path, schemaPost(c.contentRig, func(f url.Values) { dropRow(f, "r2"); f.Set("confirm_breaking", token) }))
	if rec.Code != 303 {
		t.Fatalf("confirmed: %d\n%s", rec.Code, rec.Body)
	}
	if strings.Contains(string(c.service.Schema), `"featured"`) {
		t.Fatal("confirmed save did not remove the field")
	}
}

func TestSchemaRenameUsesOrig(t *testing.T) {
	t.Parallel()
	c := newImpactRig(t)
	path := "/admin/settings/types/" + fid(1).String()
	rec := c.post(path, schemaPost(c.contentRig, func(f url.Values) { f.Set("f.r0.name", "blurb") }))
	if rec.Code != 422 {
		t.Fatalf("rename: %d", rec.Code)
	}
	last := c.renames[len(c.renames)-1]
	if len(last) != 1 || last["summary"] != "blurb" {
		t.Fatalf("renames = %v", last)
	}
}

func TestSchemaRemoveThenAddIsNotARename(t *testing.T) {
	t.Parallel()
	c := newImpactRig(t)
	path := "/admin/settings/types/" + fid(1).String()
	// remove the last row, then add one: nextKey hands out the same key again
	rows := fieldRows(c.service.Schema)
	last := rows[len(rows)-1].Key
	rows, _ = applySchemaFieldOp(rows, "remove:"+last, "")
	rows, _ = applySchemaFieldOp(rows, "add", "text")
	if rows[len(rows)-1].Key != last {
		t.Skipf("key %s was not reused", last)
	}
	rec := c.post(path, schemaPost(c.contentRig, func(f url.Values) {
		f.Set("f."+last+".name", "seo_title")
		f.Set("f."+last+".orig", "")
		f.Set("f."+last+".kind", "text")
	}))
	if rec.Code != 422 {
		t.Fatalf("status %d", rec.Code) // meta_title is gone: breaking
	}
	if got := c.renames[len(c.renames)-1]; len(got) != 0 {
		t.Fatalf("renames = %v", got)
	}
}

func TestSchemaNonBreakingSaveNeedsNoConfirm(t *testing.T) {
	t.Parallel()
	c := newImpactRig(t)
	path := "/admin/settings/types/" + fid(1).String()
	rec := c.post(path, schemaPost(c.contentRig, func(f url.Values) {
		f.Add("field", "r5")
		f.Set("f.r5.name", "level")
		f.Set("f.r5.kind", "text")
	}))
	if rec.Code != 303 {
		t.Fatalf("%d\n%s", rec.Code, rec.Body)
	}
	if !strings.Contains(string(c.service.Schema), `"level"`) {
		t.Fatal("not saved")
	}
}

func TestSchemaGateWorksWithoutHook(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	rec := c.post("/admin/settings/types/"+fid(1).String(), schemaPost(c, func(f url.Values) { dropRow(f, "r2") }))
	if rec.Code != 422 {
		t.Fatalf("%d", rec.Code)
	}
}

func TestSchemaImpactScreens(t *testing.T) {
	t.Parallel()
	c := newImpactRig(t)
	path := "/admin/settings/types/" + fid(1).String()

	// the editor lists what uses the type
	body := c.get(t, "owner-token", path, "")
	has(t, body, `id="used-by"`, "layouts/single-event.html:12", "Theme fancy", "uses")

	// a refused breaking save shows the notice, the table and the checkbox
	rec := c.post(path, schemaPost(c.contentRig, func(f url.Values) { dropRow(f, "r2") }))
	if rec.Code != 422 {
		t.Fatalf("%d", rec.Code)
	}
	has(t, rec.Body.String(), "This change can break templates or plugins", "Removed featured", "layouts/single-event.html:12", "layouts/single.html:3", "may use",
		`id="confirm_breaking"`, `type="checkbox"`, `name="f.r0.orig" value="summary"`)
	if issues := a11y.Check(normalizePage(rec.Body.String()), a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}
}

func TestSchemaUsedByStaysAfterValidationError(t *testing.T) {
	t.Parallel()
	c := newImpactRig(t)
	rec := c.post("/admin/settings/types/"+fid(1).String(), schemaPost(c.contentRig, func(f url.Values) { f.Set("name", "") }))
	if rec.Code != 422 {
		t.Fatalf("%d", rec.Code)
	}
	has(t, rec.Body.String(), `id="used-by"`, "layouts/single-event.html:12")
}

func TestSchemaImpactUncheckedIsShown(t *testing.T) {
	t.Parallel()
	failed := []schemaimpact.Package{{Kind: "theme", Name: "broken", Unchecked: true}}
	c := newContentRigWith(t, func(d *Deps) {
		d.Content.SchemaImpact = func(_ context.Context, cur *entity.EntitySchema, proposed jsontext.Value, renames map[string]string) (*schemaimpact.Report, error) {
			return schemaimpact.Build(cur, proposed, renames, failed)
		}
	})
	body := c.get(t, "owner-token", "/admin/settings/types/"+fid(1).String(), "")
	has(t, body, "Could not check: broken")
	if strings.Contains(body, "Nothing installed uses this type") {
		t.Fatal("an unchecked scan reads as no dependents")
	}

	c = newContentRigWith(t, func(d *Deps) {
		d.Content.SchemaImpact = func(context.Context, *entity.EntitySchema, jsontext.Value, map[string]string) (*schemaimpact.Report, error) {
			return nil, context.DeadlineExceeded
		}
	})
	rec := c.post("/admin/settings/types/"+fid(1).String(), schemaPost(c, func(f url.Values) { dropRow(f, "r2") }))
	has(t, rec.Body.String(), "Could not check: all packages")
}
