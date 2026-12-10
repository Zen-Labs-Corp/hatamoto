package kit

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/packages"
)

func kitForm(slug, name string) packages.KitForm {
	return packages.KitForm{Slug: slug, Name: name, Fields: []form.FormField{
		{ID: "f1", Type: form.FieldTypeText, Name: "full_name", Label: "Name"},
		{ID: "f2", Type: form.FieldTypeEmail, Name: "email", Label: "Email"},
	}}
}

// formsKit is the community fixture plus two forms, enquiry and contact.
func formsKit(t testing.TB) *packages.Package {
	return kitPackage(t, func(k *packages.Kit) {
		k.Requires = append(k.Requires, "kit.forms")
		k.Forms = []packages.KitForm{kitForm("enquiry", "Enquiry"), kitForm("contact", "Contact")}
	})
}

func formActions(pl *Plan) []Action {
	var out []Action
	for _, s := range pl.Forms {
		out = append(out, s.Action)
	}
	return out
}

func TestPlanFormsCreateAndKeep(t *testing.T) {
	f := newFake(t).withRegistry(t)
	f.forms["contact"] = &form.Form{Slug: "contact", Name: "Mine"}
	pl := mustPlan(t, f, formsKit(t))
	if got := formActions(pl); !slices.Equal(got, []Action{ActionCreate, ActionKeep}) {
		t.Fatalf("actions = %v", got)
	}
	if pl.Forms[1].Note == "" {
		t.Error("a kept form has no note")
	}
	if hasText(pl.Kept, "contact") {
		t.Errorf("kept form listed twice: %v", pl.Kept)
	}
}

func TestApplyFormsTickedOnly(t *testing.T) {
	f := newFake(t).withRegistry(t)
	res, err := apply(t, f, formsKit(t), Accepts{Forms: []string{"enquiry"}}, &enabler{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Created["forms"] != 1 || f.forms["enquiry"] == nil {
		t.Errorf("created = %v", res.Created)
	}
	if f.forms["contact"] != nil || !hasText(res.Skipped, "form 'contact' (not ticked)") {
		t.Errorf("contact: forms=%v skipped=%v", f.forms, res.Skipped)
	}
	if f.forms["enquiry"].Status != form.StatusActive {
		t.Errorf("status = %q", f.forms["enquiry"].Status)
	}
}

func TestApplyFormsKeepsExisting(t *testing.T) {
	f := newFake(t).withRegistry(t)
	mine := &form.Form{Slug: "enquiry", Name: "Mine"}
	f.forms["enquiry"] = mine
	res, err := apply(t, f, formsKit(t), Accepts{Forms: []string{"enquiry", "contact"}}, &enabler{})
	if err != nil {
		t.Fatal(err)
	}
	if f.forms["enquiry"] != mine || mine.Name != "Mine" || len(mine.Fields) != 0 {
		t.Errorf("existing form touched: %+v", mine)
	}
	if !hasText(res.Kept, "form 'enquiry'") || res.Created["forms"] != 1 {
		t.Errorf("kept=%v created=%v", res.Kept, res.Created)
	}
}

func TestApplyFormsRaceIsKept(t *testing.T) {
	f := newFake(t).withRegistry(t)
	pl := mustPlan(t, f, formsKit(t))
	f.forms["enquiry"] = &form.Form{Slug: "enquiry", Name: "Late"}
	res, err := Apply(context.Background(), f.deps(), pl, Accepts{Forms: []string{"enquiry", "contact"}}, ApplyOptions{Actor: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	if !hasText(res.Kept, "form 'enquiry'") || res.Created["forms"] != 1 {
		t.Errorf("kept=%v created=%v", res.Kept, res.Created)
	}
}

func TestApplyFormsBeforePages(t *testing.T) {
	f := newFake(t).withRegistry(t)
	if _, err := apply(t, f, formsKit(t), Accepts{Forms: []string{"enquiry"}}, &enabler{}); err != nil {
		t.Fatal(err)
	}
	formAt := slices.Index(f.writes, "create form enquiry")
	page := slices.IndexFunc(f.writes, func(w string) bool { return len(w) > 11 && w[:11] == "create page" })
	if formAt < 0 || page < 0 || formAt > page {
		t.Errorf("form at %d, first page at %d: %v", formAt, page, f.writes)
	}
}

func TestApplyFormsDoesNotMutateKit(t *testing.T) {
	f := newFake(t).withRegistry(t)
	pl := mustPlan(t, f, formsKit(t))
	want := slices.Clone(pl.Kit.Forms[0].Fields)
	if _, err := Apply(context.Background(), f.deps(), pl, Accepts{Forms: []string{"enquiry"}}, ApplyOptions{Actor: "owner"}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pl.Kit.Forms[0].Fields, want) {
		t.Errorf("kit fields changed: %+v", pl.Kit.Forms[0].Fields)
	}
}

func TestPlanFormsWithoutFormService(t *testing.T) {
	f := newFake(t).withRegistry(t)
	d := f.deps()
	d.Forms = nil
	pl, err := BuildPlan(context.Background(), d, formsKit(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasText(pl.Refusals, "cannot create forms") {
		t.Errorf("refusals = %v", pl.Refusals)
	}
}
