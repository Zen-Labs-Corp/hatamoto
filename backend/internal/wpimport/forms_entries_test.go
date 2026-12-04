package wpimport

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
)

const entrySecret = "ada.lovelace@secret.example"

func entryForm(load func(context.Context) ([]MappedEntry, error)) SourceForm {
	return SourceForm{
		Plugin: PluginGF, Via: ViaREST, ID: "3", Title: "Quote", EntryCount: 3,
		Mapped: MappedForm{
			Fields: []form.FormField{
				{Name: "email", Label: "Email", Type: form.FieldTypeEmail},
				{Name: "cv", Label: "CV", Type: form.FieldTypeFile, Validation: &form.FieldValidation{Accept: []string{"pdf"}}},
			},
			FieldNames: map[string]string{"1": "email", "2": "cv", "9": "gone"},
		},
		LoadEntries: load,
	}
}

func testEntries() []MappedEntry {
	return []MappedEntry{
		{SourceID: "10", CreatedAt: time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC), Status: "active", Data: map[string]any{"1": entrySecret, "2": "cv.pdf", "9": "x", "77": "unknown"}},
		{SourceID: "11", CreatedAt: time.Date(2024, 2, 2, 3, 4, 5, 0, time.UTC), Status: "spam", Data: map[string]any{"1": "spam@x.example"}},
		{SourceID: "12", Status: "trash", Data: map[string]any{"1": "trash@x.example"}},
	}
}

func TestFormEntriesOffCreatesNothing(t *testing.T) {
	r, repo := formTestRunner()
	called := false
	r.dump.Forms = []SourceForm{entryForm(func(context.Context) ([]MappedEntry, error) { called = true; return testEntries(), nil })}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if called || len(repo.subs) != 0 || r.res.Forms.EntriesCreated != 0 {
		t.Errorf("called=%v subs=%d", called, len(repo.subs))
	}
}

func TestFormEntriesImportKeepsTimeAndIsIdempotent(t *testing.T) {
	r, repo := formTestRunner()
	r.opts.FormEntries = true
	r.dump.Forms = []SourceForm{entryForm(func(context.Context) ([]MappedEntry, error) { return testEntries(), nil })}
	ctx := context.Background()
	if err := r.importForms(ctx); err != nil {
		t.Fatal(err)
	}
	if len(repo.subs) != 2 || r.res.Forms.EntriesCreated != 2 || r.res.Forms.Forms[0].Entries != 2 {
		t.Fatalf("subs=%d result=%+v", len(repo.subs), r.res.Forms)
	}
	first := repo.subs[0]
	if !first.CreatedAt.Equal(time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)) || first.Status != form.SubmissionStatusRead {
		t.Errorf("first = %+v", first)
	}
	if len(first.Data) != 1 || first.Data["email"] != entrySecret {
		t.Errorf("data = %v (renamed, unknown and file values dropped)", first.Data)
	}
	if repo.subs[1].Status != form.SubmissionStatusSpam {
		t.Errorf("second status = %q", repo.subs[1].Status)
	}
	if !strings.Contains(r.res.Forms.Forms[0].Note, "1 uploaded files") {
		t.Errorf("note = %q", r.res.Forms.Forms[0].Note)
	}
	if n := len(r.memMap(KindFormEntry)); n != 2 || r.memMap(KindFormEntry)["gf:3:10"].String() == "" {
		t.Errorf("entry id map = %v", r.memMap(KindFormEntry))
	}

	r.res = &Result{}
	if err := r.importForms(ctx); err != nil {
		t.Fatal(err)
	}
	if len(repo.subs) != 2 || r.res.Forms.EntriesCreated != 0 || r.res.Forms.AlreadyImported != 1 {
		t.Errorf("second run: subs=%d result=%+v", len(repo.subs), r.res.Forms)
	}
}

func TestFormEntriesNeverReachStoredState(t *testing.T) {
	r, _ := formTestRunner()
	r.opts.FormEntries = true
	r.dump.Forms = []SourceForm{entryForm(func(context.Context) ([]MappedEntry, error) { return testEntries(), nil })}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{"dump": r.dump, "result": r.res} {
		b, err := jsonx.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), entrySecret) || strings.Contains(string(b), "cv.pdf") {
			t.Errorf("%s JSON holds entry data: %s", name, b)
		}
	}
}

func TestFormEntriesSkipsAndNotes(t *testing.T) {
	r, repo := formTestRunner()
	r.opts.FormEntries = true
	failing := entryForm(func(context.Context) ([]MappedEntry, error) { return nil, errors.New("HTTP 500: " + entrySecret) })
	ninja := SourceForm{Plugin: PluginNinja, Via: ViaREST, ID: "5", Title: "Ninja", Mapped: MappedForm{Fields: []form.FormField{{Name: "a", Type: form.FieldTypeText}}}}
	r.dump.Forms = []SourceForm{failing, ninja}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(repo.subs) != 0 {
		t.Errorf("subs = %d", len(repo.subs))
	}
	res := r.res.Forms
	if !strings.Contains(res.Forms[0].Note, "could not be read") || strings.Contains(res.Forms[0].Note, entrySecret) {
		t.Errorf("note = %q", res.Forms[0].Note)
	}
	if len(res.Notes) != 1 || !strings.Contains(res.Notes[0], "Ninja Forms") {
		t.Errorf("notes = %v", res.Notes)
	}
}

func TestFormEntriesSkippedWhenFormKeepsNothing(t *testing.T) {
	r, repo := formTestRunner()
	r.opts.FormEntries = true
	sf := entryForm(func(context.Context) ([]MappedEntry, error) { return testEntries(), nil })
	sf.Mapped.Settings.StoreOff = true
	r.dump.Forms = []SourceForm{sf}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(repo.subs) != 0 || !strings.Contains(r.res.Forms.Forms[0].Note, "does not keep submissions") {
		t.Errorf("subs=%d note=%q", len(repo.subs), r.res.Forms.Forms[0].Note)
	}
}

func TestMapEntryData(t *testing.T) {
	fields := []form.FormField{{Name: "email", Type: form.FieldTypeEmail}, {Name: "cv", Type: form.FieldTypeFile}}
	got, files := mapEntryData(MappedEntry{Data: map[string]any{"1": "a", "2": "f.pdf", "3": "z"}}, map[string]string{"1": "email", "2": "cv", "3": "none"}, fields)
	if len(got) != 1 || got["email"] != "a" || files != 1 {
		t.Errorf("got %v files %d", got, files)
	}
}

func TestEntryNotesCoverGFFromAnExport(t *testing.T) {
	r, _ := formTestRunner()
	r.res.Forms = &FormsResult{}
	r.entryNotes([]SourceForm{
		{Plugin: PluginGF, Via: ViaExport, ID: "1"},
		entryForm(func(context.Context) ([]MappedEntry, error) { return nil, nil }),
	})
	if n := r.res.Forms.Notes; len(n) != 1 || !strings.Contains(n[0], "Gravity Forms entries are only copied when") {
		t.Errorf("notes = %v", n)
	}
}

func TestEntryNotesAreDedupedAndWordedPerSource(t *testing.T) {
	r, _ := formTestRunner()
	r.res.Forms = &FormsResult{}
	r.entryNotes([]SourceForm{
		{Plugin: PluginCF7, Via: ViaWXR, ID: "1"},
		{Plugin: PluginCF7, Via: ViaPage, ID: "2"},
		{Plugin: PluginGF, Via: ViaPage, ID: "3"},
	})
	n := r.res.Forms.Notes
	if len(n) != 2 || strings.Contains(strings.Join(n, "|"), "export file") {
		t.Errorf("notes = %v", n)
	}
}
