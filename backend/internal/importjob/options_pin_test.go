package importjob

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/wpimport"
)

// Options.Types is the one field where nil and empty differ: nil imports all
// post types, an empty list imports none. A stored options column must keep
// that distinction when it is read back.

func selection(o Options) wpimport.Selection {
	return wpimport.Selection{Types: o.Types, Drafts: o.Drafts, Menus: o.Menus, WooPages: o.WooPages}
}

func TestOptionsTypesNilMeansAll(t *testing.T) {
	if DefaultOptions().Types != nil {
		t.Fatal("DefaultOptions must select every type (nil Types)")
	}
	dump := func() *wpimport.Dump {
		return &wpimport.Dump{Items: []wpimport.Item{{Type: "post", Status: "publish"}, {Type: "page", Status: "publish"}}}
	}
	for _, c := range []struct {
		name    string
		stored  string
		wantNil bool
		kept    int
	}{
		{"absent", `{"drafts":true,"media":true,"menus":true}`, true, 2},
		{"null", `{"types":null,"drafts":true,"media":true,"menus":true}`, true, 2},
		{"empty list", `{"types":[],"drafts":true,"media":true,"menus":true}`, false, 0},
		{"one type", `{"types":["page"],"drafts":true,"media":true,"menus":true}`, false, 1},
		{"legacy without no_seo_live", `{"types":null,"drafts":true,"media":true,"menus":true,"keep_patterns":false,"keep_edited":false}`, true, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			var o Options
			if err := jsonx.Unmarshal([]byte(c.stored), &o, jsonx.StoredLoose); err != nil {
				t.Fatal(err)
			}
			if (o.Types == nil) != c.wantNil {
				t.Fatalf("Types = %#v, nil wanted: %v", o.Types, c.wantNil)
			}
			if o.NoSEOLive {
				t.Fatal("stored options without no_seo_live must keep the live read on")
			}
			d := dump()
			selection(o).Apply(d)
			if len(d.Items) != c.kept {
				t.Fatalf("kept %d items, want %d", len(d.Items), c.kept)
			}
		})
	}
}

// Runs stored before the forms step have none of the form keys: forms stay on,
// entries stay off, and the new keys are absent from the stored column until set.
func TestStoredOptionsFormKeys(t *testing.T) {
	var o Options
	if err := jsonx.Unmarshal([]byte(`{"drafts":true,"media":true,"menus":true,"keep_patterns":false,"keep_edited":false,"no_seo_live":false}`), &o, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	if o.NoForms || o.FormEntries || o.FormFiles != 0 {
		t.Fatalf("old options decoded to %+v, want forms on, entries off, no files", o)
	}
	b, err := jsonx.Marshal(Options{NoForms: true, FormEntries: true, FormFiles: 2})
	if err != nil {
		t.Fatal(err)
	}
	var back Options
	if err := jsonx.Unmarshal(b, &back, jsonx.StoredLoose); err != nil || !back.NoForms || !back.FormEntries || back.FormFiles != 2 {
		t.Fatalf("form keys did not survive: %s -> %+v, %v", b, back, err)
	}
	b, _ = jsonx.Marshal(DefaultOptions())
	if strings.Contains(string(b), "form") {
		t.Fatalf("default options store form keys: %s", b)
	}
}

// Runs stored before restore_deleted read back with it off, and the default
// options do not store the key.
func TestStoredOptionsRestoreDeleted(t *testing.T) {
	var o Options
	if err := jsonx.Unmarshal([]byte(`{"drafts":true,"media":true,"menus":true,"keep_patterns":false,"keep_edited":true,"no_seo_live":false}`), &o, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	if o.RestoreDeleted || !o.KeepEdited {
		t.Fatalf("old options decoded to %+v, want restore_deleted off and keep_edited on", o)
	}
	b, err := jsonx.Marshal(Options{RestoreDeleted: true})
	if err != nil || !strings.Contains(string(b), `"restore_deleted":true`) {
		t.Fatalf("restore_deleted not stored: %s, %v", b, err)
	}
	var back Options
	if err := jsonx.Unmarshal(b, &back, jsonx.StoredLoose); err != nil || !back.RestoreDeleted {
		t.Fatalf("restore_deleted did not survive: %s -> %+v, %v", b, back, err)
	}
	b, _ = jsonx.Marshal(DefaultOptions())
	if strings.Contains(string(b), "restore_deleted") {
		t.Fatalf("default options store restore_deleted: %s", b)
	}
}

// Runs stored before the old-site check have no key: the check stays on, and
// the key is absent from the stored column until the check is switched off.
func TestStoredOptionsProbeKey(t *testing.T) {
	var o Options
	if err := jsonx.Unmarshal([]byte(`{"drafts":true,"media":true,"menus":true,"no_seo_live":false}`), &o, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	if o.NoProbeRedirects {
		t.Fatal("old options must keep the old-site check on")
	}
	b, _ := jsonx.Marshal(DefaultOptions())
	if strings.Contains(string(b), "no_probe_redirects") {
		t.Fatalf("default options store the key: %s", b)
	}
	b, _ = jsonx.Marshal(Options{NoProbeRedirects: true})
	var back Options
	if err := jsonx.Unmarshal(b, &back, jsonx.StoredLoose); err != nil || !back.NoProbeRedirects {
		t.Fatalf("key did not survive: %s -> %+v, %v", b, back, err)
	}
}

func TestOptionsWooPagesStoredOnlyWhenOn(t *testing.T) {
	b, err := jsonx.Marshal(DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "woo_pages") {
		t.Errorf("default options store woo_pages: %s", b)
	}
	var o Options
	if err := jsonx.Unmarshal([]byte(`{"woo_pages":true}`), &o, jsonx.StoredLoose); err != nil || !o.WooPages {
		t.Errorf("woo_pages read back %v, %v", o.WooPages, err)
	}
}
