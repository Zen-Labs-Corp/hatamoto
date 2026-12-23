package kit

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/packages"
)

const (
	acmeSlotsDoc  = `{"v":2,"nodes":[{"id":"s1","t":"container","p":{"tag":"section","v1":true},"c":[{"id":"k1","t":"component","p":{"type":"acme_slots","content":{"n":1}}}]}]}`
	acmeWidgetDoc = `{"v":2,"nodes":[{"id":"w1","t":"acme_book-time","p":{}}]}`
)

// withPageDoc adds two entries of the kit content type story, each with a
// page_doc.
func withPageDoc(k *packages.Kit) {
	k.Requires = append(k.Requires, "kit.page-doc")
	k.Pages = append(k.Pages,
		packages.KitPage{Slug: "event-one", Name: "Event one", Schema: "story", PageDoc: jsontext.Value(acmeSlotsDoc)},
		packages.KitPage{Slug: "event-two", Name: "Event two", Schema: "story", PageDoc: jsontext.Value(acmeWidgetDoc)},
	)
}

// storedDoc parses the page_doc attribute of the page stored under key.
func storedDoc(t *testing.T, f *fake, key string) *builder.Doc {
	t.Helper()
	e := f.pages[key]
	if e == nil {
		t.Fatalf("page %q was not created", key)
	}
	var attrs struct {
		PageDoc jsontext.Value `json:"page_doc"`
	}
	if err := jsonx.Unmarshal(e.Attributes, &attrs); err != nil {
		t.Fatal(err)
	}
	d, err := builder.Parse(attrs.PageDoc)
	if err != nil {
		t.Fatalf("stored page_doc: %v", err)
	}
	return d
}

func TestApplyStoresKitPageDoc(t *testing.T) {
	f := newFake(t).withRegistry(t)
	if _, err := apply(t, f, kitPackage(t, withPageDoc), Accepts{}, &enabler{}); err != nil {
		t.Fatal(err)
	}
	secs, ok := builder.ToSections(storedDoc(t, f, "story/event-one"))
	if !ok || len(secs) != 1 || secs[0].Type != "acme_slots" {
		t.Fatalf("event-one sections = %+v (v1=%v)", secs, ok)
	}
	if n := storedDoc(t, f, "story/event-two").Nodes; len(n) != 1 || n[0].T != "acme_book-time" {
		t.Fatalf("event-two nodes = %+v", n)
	}
}

func TestApplyPageDocTwiceCreatesNothing(t *testing.T) {
	f := newFake(t).withRegistry(t)
	if _, err := apply(t, f, kitPackage(t, withPageDoc), Accepts{}, &enabler{}); err != nil {
		t.Fatal(err)
	}
	before := len(f.writes)
	res, err := apply(t, f, kitPackage(t, withPageDoc), Accepts{}, &enabler{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total() != 0 || len(f.writes) != before || !slices.Contains(res.Kept, "page 'event-one'") {
		t.Errorf("second apply: created=%v kept=%v new writes=%v", res.Created, res.Kept, f.writes[before:])
	}
}

func TestApplyKeepsOwnerEditedPageDoc(t *testing.T) {
	f := newFake(t).withRegistry(t)
	if _, err := apply(t, f, kitPackage(t, withPageDoc), Accepts{}, &enabler{}); err != nil {
		t.Fatal(err)
	}
	mine := f.pages["story/event-one"]
	if mine == nil {
		t.Fatal("event-one was not created")
	}
	mine.Name, mine.Attributes = "Mine", jsontext.Value(`{"page_doc":{"v":2,"nodes":[]}}`)
	attrs := string(mine.Attributes)

	res, err := apply(t, f, kitPackage(t, withPageDoc), Accepts{}, &enabler{})
	if err != nil {
		t.Fatal(err)
	}
	if f.pages["story/event-one"] != mine || string(mine.Attributes) != attrs || mine.Name != "Mine" {
		t.Error("the owner's page was replaced")
	}
	if !slices.Contains(res.Kept, "page 'event-one'") {
		t.Errorf("kept = %v", res.Kept)
	}
}

func homePageDoc(k *packages.Kit) {
	k.Requires = append(k.Requires, "kit.page-doc")
	k.Pages[0].Slug, k.Switches.Homepage = "home", "home"
	k.Pages[0].Blocks, k.Pages[0].PageDoc = nil, jsontext.Value(acmeSlotsDoc)
}

func TestApplyPageDocHomepageCreated(t *testing.T) {
	f := newFake(t).withRegistry(t)
	if _, err := apply(t, f, kitPackage(t, homePageDoc), Accepts{Homepage: true}, &enabler{}); err != nil {
		t.Fatal(err)
	}
	if secs, ok := builder.ToSections(storedDoc(t, f, "page/home")); !ok || len(secs) != 1 || secs[0].Type != "acme_slots" {
		t.Errorf("home sections = %+v (v1=%v)", secs, ok)
	}
	if h, _ := f.Homepage(context.Background()); h == nil || f.wrote("set homepage") != 1 {
		t.Errorf("homepage %+v writes %v", h, f.writes)
	}
}

func TestApplyPageDocReplacesStarterHome(t *testing.T) {
	f := newFake(t).withRegistry(t)
	f.pages["page/home"] = f.home
	if _, err := apply(t, f, kitPackage(t, homePageDoc), Accepts{}, &enabler{}); err != nil {
		t.Fatal(err)
	}
	h, _ := f.Homepage(context.Background())
	if h == nil || f.wrote("replace page home") != 1 || strings.Contains(string(h.Attributes), "Hello world") || !strings.Contains(string(h.Attributes), "acme_slots") {
		t.Errorf("homepage %+v writes %v", h, f.writes)
	}
}
