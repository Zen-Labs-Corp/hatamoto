package admin

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// jsonEq reports whether got encodes to the JSON text want.
func jsonEq(got any, want string) bool {
	b, _ := json.Marshal(got)
	return string(b) == want
}

var fakeAccessOptions = AccessOptions{Options: []AccessOption{
	{Level: "members", Label: "Members"},
	{Level: "paid", Label: "Paid"},
	{Level: "tiers", Tier: "pro", Label: "Pro"},
	{Level: "tiers", Tier: "founding", Label: "Founding"},
}}

func (r *blogRig) withAccessOptions(opts AccessOptions, ok bool) {
	r.a.deps.Content.AccessOptions = func(context.Context) (AccessOptions, bool) { return opts, ok }
}

// accessForm is the editor form with the card's fields set; marker false leaves
// the card out like a page that showed no options.
func (r *blogRig) accessForm(t *testing.T, marker bool, level string, tiers ...string) url.Values {
	t.Helper()
	f := r.form(t)
	f.Del("access_level")
	f.Del("access_tiers")
	f.Del("_access")
	if marker {
		f.Set("_access", "1")
	}
	if level != "" {
		f.Set("access_level", level)
	}
	for _, s := range tiers {
		f.Add("access_tiers", s)
	}
	f.Set("_op", "save")
	return f
}

func TestBlogAccessCardPublicOnly(t *testing.T) {
	t.Parallel()

	r := newBlogRig(t)
	body := r.get(t, "owner-token", r.path(), "")
	has(t, body, `Who can read this`, `name="access_level" value="public" checked`)
	lacks(t, body, `name="_access"`, `value="members"`, `access_tiers`)
	r.withAccessOptions(AccessOptions{}, false)
	body = r.get(t, "owner-token", r.path(), "")
	has(t, body, `name="access_level" value="public" checked`)
	lacks(t, body, `name="_access"`, `value="members"`)
}

func TestBlogAccessCardOptions(t *testing.T) {
	t.Parallel()

	r := newBlogRig(t)
	r.withAccessOptions(fakeAccessOptions, true)
	body := r.get(t, "owner-token", r.path(), "")
	has(t, body, `name="_access" value="1"`, `name="access_level" value="public" checked`)
	order := []string{`value="public"`, `value="members"`, `value="paid"`, `value="tiers"`, `name="access_tiers" value="pro"`, `name="access_tiers" value="founding"`}
	last := -1
	for _, w := range order {
		at := strings.Index(body, w)
		if at <= last {
			t.Fatalf("%s is missing or out of order (at %d, after %d)", w, at, last)
		}
		last = at
	}
	has(t, body, `<span>Members</span>`, `<span>Paid</span>`, `<span>Specific tiers</span>`, `<span>Pro</span>`, `<span>Founding</span>`)
	lacks(t, body, "ewsletter", "ubscriber")
}

func TestBlogAccessSave(t *testing.T) {
	t.Parallel()

	r := newBlogRig(t)
	r.withAccessOptions(fakeAccessOptions, true)

	if rec := r.post(r.path(), r.accessForm(t, true, "paid")); rec.Code != 303 {
		t.Fatalf("paid: %d %s", rec.Code, rec.Body.String())
	}
	if got := r.attrs()["access"]; !jsonEq(got, `{"level":"paid"}`) {
		t.Fatalf("access = %v", got)
	}
	if r.attrs()["keep_me"] == nil {
		t.Error("an attribute the schema does not declare was dropped")
	}

	f := r.accessForm(t, true, "tiers", "pro", "founding")
	f.Set("version", strconv.Itoa(r.stored().Version))
	if rec := r.post(r.path(), f); rec.Code != 303 {
		t.Fatalf("tiers: %d %s", rec.Code, rec.Body.String())
	}
	if got := r.attrs()["access"]; !jsonEq(got, `{"level":"tiers","tiers":["pro","founding"]}`) {
		t.Fatalf("access = %v", got)
	}
	if a := entity.AccessOf(r.stored().Attributes); a.Level != entity.LevelTiers || len(a.Tiers) != 2 {
		t.Fatalf("stored access = %+v", a)
	}

	// no marker: the stored access stays, even with options that show nothing selected
	f = r.accessForm(t, false, "")
	f.Set("version", strconv.Itoa(r.stored().Version))
	if rec := r.post(r.path(), f); rec.Code != 303 {
		t.Fatalf("no marker: %d %s", rec.Code, rec.Body.String())
	}
	if got := r.attrs()["access"]; !jsonEq(got, `{"level":"tiers","tiers":["pro","founding"]}`) {
		t.Fatalf("access changed without the marker: %v", got)
	}

	// public removes the attribute
	f = r.accessForm(t, true, "public")
	f.Set("version", strconv.Itoa(r.stored().Version))
	if rec := r.post(r.path(), f); rec.Code != 303 {
		t.Fatalf("public: %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := r.attrs()["access"]; ok {
		t.Errorf("public left access: %v", r.attrs()["access"])
	}
}

func TestBlogAccessUnavailableKeepsStored(t *testing.T) {
	t.Parallel()

	r := newBlogRig(t)
	e := r.ents.ents[r.ent.ID]
	m := attrsMap(e.Attributes)
	m["access"] = map[string]any{"level": "paid"}
	e.Attributes, _ = jsonx.Marshal(m)
	r.withAccessOptions(AccessOptions{}, false)
	body := r.get(t, "owner-token", r.path(), "")
	has(t, body, `The access provider did not answer; this entry stays paid.`)
	lacks(t, body, `name="_access"`, `name="access_level"`)
	f := parseForm(t, body)
	f.Set("_op", "save")
	if rec := r.post(r.path(), f); rec.Code != 303 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if got := r.attrs()["access"]; !jsonEq(got, `{"level":"paid"}`) {
		t.Fatalf("access = %v", got)
	}
}

func TestBlogAccessRefusals(t *testing.T) {
	t.Parallel()

	r := newBlogRig(t)
	r.withAccessOptions(fakeAccessOptions, true)

	rec := r.post(r.path(), r.accessForm(t, true, "tiers", "Pro"))
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), `href="#access"`) {
		t.Fatalf("tier slug Pro: %d", rec.Code)
	}
	rec = r.post(r.path(), r.accessForm(t, true, "tiers"))
	if rec.Code != 422 {
		t.Fatalf("tiers without a tier: %d", rec.Code)
	}

	f := r.accessForm(t, true, "members")
	f.Set("content", `<p>a</p><hr class="hm-cut"><p>b</p><hr class="hm-cut"><p>c</p>`)
	rec = r.post(r.path(), f)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), `href="#access"`) || !strings.Contains(rec.Body.String(), "more than one cut") {
		t.Fatalf("two cuts: %d", rec.Code)
	}
	if _, ok := r.attrs()["access"]; ok {
		t.Error("a refused save stored access")
	}

	f = r.accessForm(t, true, "members")
	f.Set("content", `<p>a</p><hr class="hm-cut"><p>b</p>`)
	if rec = r.post(r.path(), f); rec.Code != 303 {
		t.Fatalf("one cut: %d %s", rec.Code, rec.Body.String())
	}
}
