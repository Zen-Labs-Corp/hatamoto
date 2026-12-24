package server

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/render"
)

// listFormRepo adds ListForms to fakeFormRepo, whose embedded form.Repository
// is nil.
type listFormRepo struct{ *fakeFormRepo }

func (r listFormRepo) ListForms(_ context.Context, status string) ([]*form.Form, error) {
	var out []*form.Form
	for _, f := range r.forms {
		if status == "" || f.Status == status {
			out = append(out, f)
		}
	}
	return out, nil
}

type listCountRepo struct {
	listFormRepo
	calls *int
}

func (r listCountRepo) ListForms(ctx context.Context, status string) ([]*form.Form, error) {
	*r.calls++
	return r.listFormRepo.ListForms(ctx, status)
}

func TestEntityFormsSkippedWhenLayoutIgnoresForms(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, tc := range []struct {
		name, layout, section string
		wantCalls             int
	}{
		{"unused", `{{define "content"}}plain{{end}}`, "", 0},
		{"used", `{{define "content"}}{{with index .Forms "x"}}{{.Name}}{{end}}{{end}}`, "", 1},
		{"section", `{{define "content"}}plain{{end}}`,
			`{{define "section-signup"}}{{with index .Page.Forms "x"}}{{.Name}}{{end}}{{end}}`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			repo := listCountRepo{listFormRepo{&fakeFormRepo{forms: map[string]*form.Form{
				"x": {ID: uuid.New(), Slug: "x", Name: "X", Status: form.StatusActive},
			}}}, &calls}
			layer := fstest.MapFS{
				"theme.json":                   {Data: []byte(`{"name":"ef","version":"1"}`)},
				"layouts/single-property.html": {Data: []byte(tc.layout)},
			}
			if tc.section != "" {
				layer["sections/signup.html"] = &fstest.MapFile{Data: []byte(tc.section)}
			}
			engine, err := render.New(render.Options{Layers: []fs.FS{layer}})
			if err != nil {
				t.Fatal(err)
			}
			srv := &Server{cfg: &config.Config{}, logger: logger, renderEngine: engine, formService: form.NewService(repo, logger)}
			srv.entityForms(context.Background(), &render.PageView{EntityID: "e1", SchemaSlug: "property"})
			if calls != tc.wantCalls {
				t.Errorf("ListForms calls = %d, want %d", calls, tc.wantCalls)
			}
		})
	}
}

func TestEntityLayoutReadsFormsBySlug(t *testing.T) {
	t.Parallel()
	repo := listFormRepo{&fakeFormRepo{forms: map[string]*form.Form{
		"listing-enquiry": {ID: uuid.New(), Slug: "listing-enquiry", Name: "Request a viewing", Status: form.StatusActive,
			Fields: []form.FormField{{ID: "n", Type: form.FieldTypeText, Name: "name", Label: "Your name"}}},
		"valuation": {ID: uuid.New(), Slug: "valuation", Name: "Valuation", Status: form.StatusInactive},
	}}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := &Server{cfg: &config.Config{}, logger: logger, formService: form.NewService(repo, logger)}

	v := &render.PageView{BaseURL: "https://x.io", Path: "/property/mill-house",
		EntityID: "e1", SchemaSlug: "property", Kind: render.KindSingle}
	srv.entityForms(context.Background(), v)
	if _, ok := v.Forms["valuation"]; ok {
		t.Error("inactive form exposed on entity view")
	}

	layer := fstest.MapFS{
		"theme.json": {Data: []byte(`{"name":"ef","version":"1"}`)},
		"layouts/single-property.html": {Data: []byte(`{{define "content"}}{{with index .Forms "listing-enquiry"}}` +
			`<div id="enq" data-slug="{{.Slug}}">{{.Name}}|{{range .Fields}}{{.Label}}{{end}}</div>{{end}}{{end}}`)},
	}
	engine, err := render.New(render.Options{Layers: []fs.FS{layer}})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := engine.RenderPage(&buf, v); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{`data-slug="listing-enquiry"`, "Request a viewing", "Your name"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}

	nv := &render.PageView{BaseURL: "https://x.io", Path: "/"}
	srv.entityForms(context.Background(), nv)
	if len(nv.Forms) != 0 {
		t.Errorf("non-entity view got forms: %v", nv.Forms)
	}

	kept := render.FormView{Slug: "listing-enquiry", Name: "From section"}
	sv := &render.PageView{EntityID: "e1", Forms: map[string]render.FormView{"listing-enquiry": kept}}
	srv.entityForms(context.Background(), sv)
	if sv.Forms["listing-enquiry"].Name != "From section" {
		t.Error("form loaded by a section was overwritten")
	}
}
