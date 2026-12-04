package wpimport

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/form"
)

// memFormRepo is a form repository that keeps forms in memory; it implements
// only what creating a form needs.
type memFormRepo struct {
	form.Repository
	byID map[uuid.UUID]*form.Form
	subs []*form.CreateSubmissionInput
}

func (m *memFormRepo) CreateSubmission(_ context.Context, formID uuid.UUID, in *form.CreateSubmissionInput) (*form.FormSubmission, error) {
	m.subs = append(m.subs, in)
	return &form.FormSubmission{ID: uuid.New(), FormID: formID, Data: in.Data}, nil
}

func (m *memFormRepo) CreateForm(_ context.Context, in *form.CreateFormInput) (*form.Form, error) {
	for _, f := range m.byID {
		if f.Slug == in.Slug {
			return nil, form.ErrSlugAlreadyExists
		}
	}
	f := &form.Form{ID: uuid.New(), Name: in.Name, Slug: in.Slug, Fields: in.Fields, Settings: in.Settings, Status: in.Status}
	m.byID[f.ID] = f
	return f, nil
}

func (m *memFormRepo) GetFormByID(_ context.Context, id uuid.UUID) (*form.Form, error) {
	if f, ok := m.byID[id]; ok {
		return f, nil
	}
	return nil, form.ErrFormNotFound
}

func formTestRunner() (*Runner, *memFormRepo) {
	repo := &memFormRepo{byID: map[uuid.UUID]*form.Form{}}
	svc := form.NewService(repo, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return &Runner{d: &Deps{Forms: svc}, res: &Result{}, dump: &Dump{}}, repo
}

func TestFormsImportWithoutServiceWarns(t *testing.T) {
	r := &Runner{d: &Deps{}, res: &Result{}, dump: &Dump{CF7: []CF7Form{{ID: "7", Title: "Contact"}, {ID: "8"}}}}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r.res.Forms == nil || r.res.Forms.Found != 2 || r.res.Forms.Created != 0 {
		t.Errorf("forms result = %+v", r.res.Forms)
	}
	if len(r.res.Warnings) != 1 || !strings.Contains(r.res.Warnings[0], "no form service") {
		t.Errorf("warnings = %v", r.res.Warnings)
	}
	if r.formSlugs != nil {
		t.Error("no slugs without forms")
	}
}

func TestFormsImportNothingToDo(t *testing.T) {
	r := &Runner{d: &Deps{}, res: &Result{}, dump: &Dump{}}
	if err := r.importForms(context.Background()); err != nil || r.res.Forms != nil || len(r.res.Warnings) != 0 {
		t.Errorf("err %v, forms %v, warnings %v", err, r.res.Forms, r.res.Warnings)
	}
}

func TestFormsCreateRetriesTakenSlug(t *testing.T) {
	r, repo := formTestRunner()
	f := CF7Form{ID: "7", Hash: "abc1234", Slug: "contact", Title: "Contact", Template: `<p>[text* your-name] [submit "Send"]</p>`}
	first, err := r.createForm(context.Background(), cf7SourceForm(f, ViaWXR))
	if err != nil || first.Slug != "contact" || first.Status != form.StatusActive {
		t.Fatalf("first = %+v, %v", first, err)
	}
	second, err := r.createForm(context.Background(), cf7SourceForm(f, ViaWXR))
	if err != nil || second.Slug != "contact-2" {
		t.Fatalf("second = %+v, %v", second, err)
	}
	if len(repo.byID) != 2 || len(second.Fields) != 1 {
		t.Errorf("forms %d, fields %d", len(repo.byID), len(second.Fields))
	}
	slugs := map[string]string{}
	addSourceFormSlug(slugs, cf7SourceForm(f, ViaWXR), second.Slug)
	if len(slugs) != 4 || slugs["7"] != "contact-2" || slugs["abc1234"] != "contact-2" || slugs["cf7:7"] != "contact-2" || slugs["cf7:abc1234"] != "contact-2" {
		t.Errorf("slugs = %v", slugs)
	}
}

func TestFormsCreateGivesUpAfterManyTries(t *testing.T) {
	r, repo := formTestRunner()
	for i := 1; i <= maxFormSlugTries; i++ {
		slug := "contact"
		if i > 1 {
			slug = fmt.Sprintf("contact-%d", i)
		}
		id := uuid.New()
		repo.byID[id] = &form.Form{ID: id, Slug: slug}
	}
	f := CF7Form{ID: "7", Slug: "contact", Title: "Contact", Template: `[text name]`}
	if _, err := r.createForm(context.Background(), cf7SourceForm(f, ViaWXR)); err == nil {
		t.Error("expected an error once every slug is taken")
	}
}

const formRunnerTemplate = `<p>[text* your-name] [email* your-email] [submit "Send"]</p>`

func TestFormsRESTWinsOverWXRForTheSameKey(t *testing.T) {
	r, repo := formTestRunner()
	rest := cf7SourceForm(CF7Form{ID: "7", Slug: "contact", Title: "From REST", Template: formRunnerTemplate}, ViaREST)
	r.dump.Forms = []SourceForm{rest}
	r.dump.CF7 = []CF7Form{{ID: "7", Slug: "contact", Title: "From WXR", Template: formRunnerTemplate}, {ID: "8", Slug: "other", Title: "Other", Template: formRunnerTemplate}}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(repo.byID) != 2 || r.res.Forms.Found != 2 || r.res.Forms.Created != 2 {
		t.Fatalf("forms=%d result=%+v", len(repo.byID), r.res.Forms)
	}
	first := r.res.Forms.Forms[0]
	if first.Title != "From REST" || first.Via != ViaREST || first.Plugin != PluginCF7 {
		t.Errorf("first = %+v", first)
	}
	if r.formSlugs["cf7:7"] != "contact" || r.formSlugs["7"] != "contact" || r.formSlugs["cf7:8"] != "other" {
		t.Errorf("slugs = %v", r.formSlugs)
	}
}

func TestFormsLegacyCF7KeyIsAlreadyImported(t *testing.T) {
	r, repo := formTestRunner()
	existing := &form.Form{ID: uuid.New(), Slug: "contact-old", Fields: []form.FormField{{Name: "a"}}}
	repo.byID[existing.ID] = existing
	r.memMap(KindForm)["7"] = existing.ID // key of an import before form keys existed
	r.dump.CF7 = []CF7Form{{ID: "7", Hash: "abc1234", Slug: "contact", Title: "Contact", Template: formRunnerTemplate}}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	res := r.res.Forms
	if res.Created != 0 || res.AlreadyImported != 1 || len(repo.byID) != 1 || res.Forms[0].Status != "already" {
		t.Fatalf("result = %+v", res)
	}
	if r.formSlugs["cf7:7"] != "contact-old" || r.formSlugs["7"] != "contact-old" {
		t.Errorf("slugs = %v", r.formSlugs)
	}
}

func TestFormsKeyedImportIsAlreadyAndDeletedIsRecreated(t *testing.T) {
	r, repo := formTestRunner()
	r.dump.Forms = []SourceForm{{Plugin: PluginGF, Via: ViaREST, ID: "3", Title: "Quote", Mapped: MappedForm{
		Fields: []form.FormField{{Name: "name", Label: "Name", Type: form.FieldTypeText}}, Submit: "Go",
	}}}
	ctx := context.Background()
	if err := r.importForms(ctx); err != nil || r.res.Forms.Created != 1 {
		t.Fatalf("first: %v %+v", err, r.res.Forms)
	}
	got := r.memMap(KindForm)["gf:3"]
	if got == uuid.Nil || repo.byID[got].Settings.SubmitButtonText != "Go" {
		t.Fatalf("id map gf:3 = %v, form = %+v", got, repo.byID[got])
	}
	r.res = &Result{}
	if err := r.importForms(ctx); err != nil || r.res.Forms.Created != 0 || r.res.Forms.AlreadyImported != 1 || len(repo.byID) != 1 {
		t.Fatalf("second: %v %+v forms=%d", err, r.res.Forms, len(repo.byID))
	}
	for id := range repo.byID {
		delete(repo.byID, id)
	}
	r.res = &Result{}
	if err := r.importForms(ctx); err != nil || r.res.Forms.Created != 1 || len(repo.byID) != 1 {
		t.Fatalf("third: %v %+v", err, r.res.Forms)
	}
}

func TestFormsCreatedWithSettingsAndExportFile(t *testing.T) {
	r, repo := formTestRunner()
	dir := t.TempDir()
	good := filepath.Join(dir, "1.json")
	bad := filepath.Join(dir, "2.json")
	data, err := os.ReadFile("testdata/forms/gf-export.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(good, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("<html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.opts.FormFiles = []string{bad, good}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	res := r.res.Forms
	if res.Created == 0 || len(res.Notes) != 1 || !strings.Contains(res.Notes[0], "2.json") || len(r.res.Errors) != 1 {
		t.Fatalf("result = %+v errors=%v", res, r.res.Errors)
	}
	line := res.Forms[0]
	if line.Plugin != PluginGF || line.Via != ViaExport || line.Notify == "" {
		t.Errorf("line = %+v", line)
	}
	want := false
	for _, f := range repo.byID {
		if f.Slug != "" && len(f.Fields) > 0 {
			want = true
		}
	}
	if !want {
		t.Error("no form with fields was created")
	}
}

func TestFormsNoFormsOption(t *testing.T) {
	r, repo := formTestRunner()
	r.opts.NoForms = true
	r.dump.CF7 = []CF7Form{{ID: "7", Template: formRunnerTemplate}}
	if err := r.importForms(context.Background()); err != nil || r.res.Forms != nil || len(repo.byID) != 0 {
		t.Errorf("err %v forms %v", err, r.res.Forms)
	}
}

func TestCountFormRefsCountsShortcodesAndPages(t *testing.T) {
	r := &Runner{res: &Result{Forms: &FormsResult{}}}
	r.countFormRefs(Converted{FormRefs: []string{"cf7:7", "gf:3"}})
	r.countFormRefs(Converted{})
	r.countFormRefs(Converted{FormRefs: []string{"cf7:7"}})
	if f := r.res.Forms; f.ShortcodesReplaced != 3 || f.PagesWithShortcodes != 2 {
		t.Errorf("forms = %+v, want 3 shortcodes in 2 pages", f)
	}
	(&Runner{res: &Result{}}).countFormRefs(Converted{FormRefs: []string{"cf7:7"}})
}

func ninjaFileRunner(t *testing.T, body string) (*Runner, *memFormRepo) {
	t.Helper()
	r, repo := formTestRunner()
	data, err := os.ReadFile("testdata/forms/ninja-export.nff")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "1.nff")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	r.opts.FormFiles = []string{path}
	r.dump.Items = []Item{{Content: body}}
	return r, repo
}

func TestFormsNinjaExportWithoutIDBindsTheOnlyShortcode(t *testing.T) {
	r, _ := ninjaFileRunner(t, `<p>[ninja_form id=5]</p>`)
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r.formSlugs["ninja:5"] == "" {
		t.Fatalf("ninja:5 has no slug: %v", r.formSlugs)
	}
	for _, f := range r.res.Forms.Forms {
		if f.Status == "skipped" {
			t.Errorf("contradictory skipped line: %+v", f)
		}
	}
	if n := r.res.Forms.Notes; len(n) != 1 || !strings.Contains(n[0], "matched to [ninja_form id=5]") {
		t.Errorf("notes = %v", n)
	}
}

func TestFormsNinjaExportWithoutIDAmbiguousIsReported(t *testing.T) {
	r, _ := ninjaFileRunner(t, `<p>[ninja_form id=5] [ninja_form id=6]</p>`)
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r.formSlugs["ninja:5"] != "" {
		t.Errorf("guessed a binding: %v", r.formSlugs)
	}
	if n := r.res.Forms.Notes; len(n) != 1 || !strings.Contains(n[0], "id 5, 6") {
		t.Errorf("notes = %v", n)
	}
}
