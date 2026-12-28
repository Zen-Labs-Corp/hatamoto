package server

import (
	"context"
	"errors"
	"testing"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/spam"
)

func formTestLocalizer() i18n.Localizer {
	return i18n.NewResolver(i18n.Public(), i18n.Overrides{"nl": {
		"core.form.required":     "[nl] {label} is required",
		"core.form.not_accepted": "[nl] refused",
		"core.form.file_size":    "[nl] {label} max {n} MB",
	}}).For("nl")
}

// submitMessages returns the field message of an empty name and the refusal
// message of a spam-refused submission, both for visitor locale l.
func submitMessages(t *testing.T, l i18n.Localizer) (field, refused string) {
	t.Helper()
	srv, _ := newFormPostServer(t)
	formObj := srv.mustForm(t, "contact")
	_, err := srv.storeFormSubmission(context.Background(), formObj, "contact", map[string]any{}, nil, spamControl{}, submitMeta{Text: l})
	var se *submitError
	if !errors.As(err, &se) {
		t.Fatalf("validation error = %v", err)
	}
	field = se.fields["name"]

	set := spam.Defaults()
	set.BlockedWords = []string{"Crypto"}
	set.Action = spam.ActionRefuse
	srv, _ = newSpamServer(t, set, nil)
	formObj = srv.mustForm(t, "contact")
	_, err = srv.storeFormSubmission(context.Background(), formObj, "contact", map[string]any{"name": "Buy CRYPTO now"}, nil, spamControl{}, submitMeta{Text: l})
	if !errors.As(err, &se) || se.code != "refused" {
		t.Fatalf("refusal = %v", err)
	}
	return field, se.msg
}

func (s *Server) mustForm(t *testing.T, slug string) *form.Form {
	t.Helper()
	f, err := s.activeFormBySlug(context.Background(), slug)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestFormSubmitMessagesLocalized(t *testing.T) {
	t.Parallel()
	l := formTestLocalizer()
	field, refused := submitMessages(t, l)
	if field != "[nl] Name is required" || refused != "[nl] refused" {
		t.Errorf("field %q, refused %q", field, refused)
	}
	fld := &form.FormField{Label: "Upload"}
	if got := fileMessage(l, fld, idFileSize, i18n.N(2)); got != "[nl] Upload max 2 MB" {
		t.Errorf("file size: %q", got)
	}
	msg := "Own text"
	fld.Validation = &form.FieldValidation{Message: &msg}
	if got := fileMessage(l, fld, idFileSize, i18n.N(2)); got != "Own text" {
		t.Errorf("editor message: %q", got)
	}
}

func TestFormSubmitMessagesEnglishUnchanged(t *testing.T) {
	t.Parallel()
	field, refused := submitMessages(t, i18n.Localizer{})
	if field != "Name is required" || refused != "Your message could not be accepted." {
		t.Errorf("field %q, refused %q", field, refused)
	}
	fld := &form.FormField{Label: "Upload"}
	for got, want := range map[string]string{
		fileMessage(i18n.Localizer{}, fld, idFileSize, i18n.N(2)):                   "Upload must be smaller than 2 MB.",
		fileMessage(i18n.Localizer{}, fld, idFileType, i18n.A("types", "pdf, png")): "Upload is not an accepted file type. Allowed: pdf, png.",
		fileMessage(i18n.Localizer{}, fld, idFileBusy):                              "Upload can't be accepted right now. Try again later.",
		fileMessage(i18n.Localizer{}, fld, idFileKind, i18n.A("kind", "PDF")):       "Upload does not look like a PDF file.",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestFormSubmitMessagesFromPack(t *testing.T) {
	t.Parallel()
	f := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)
	packs := i18n.CompilePacks(i18n.Public(), nil, []*i18n.PackFile{&f})
	l := i18n.NewPackResolver(i18n.Public(), nil, packs).For(i18ntest.PseudoTag)

	field, refused := submitMessages(t, l)
	wantField := l.T("core.form.required", i18n.A("label", "Name"))
	wantRefused := i18ntest.Pseudo("Your message could not be accepted.")
	if field != wantField || field == "Name is required" {
		t.Errorf("field %q, want %q", field, wantField)
	}
	if refused != wantRefused {
		t.Errorf("refused %q, want %q", refused, wantRefused)
	}
}
