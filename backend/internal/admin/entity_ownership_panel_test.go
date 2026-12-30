package admin

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/user"
)

var (
	trackedOwnership = &changeset.Ownership{State: changeset.OwnershipTracked, Plugin: "demo", SourceKey: "old.example.com, post 123", ChangesetID: 42, PublishedAt: ptr(t0)}
	yoursOwnership   = &changeset.Ownership{State: changeset.OwnershipYours, Plugin: "demo", SourceKey: "old.example.com, page 8", ChangesetID: 42, PublishedAt: ptr(t0)}
)

func ownershipPage(t *testing.T, own *changeset.Ownership, golden string) (string, *contentRig) {
	t.Helper()
	c, f := ownershipRig(t)
	f.own = own
	return c.get(t, "owner-token", "/admin/entities/"+fid(11).String(), golden), c
}

func TestEntityEditOwnershipTracked(t *testing.T) {
	t.Parallel()
	body, _ := ownershipPage(t, trackedOwnership, "entity-edit-imported")
	has(t, body,
		`Who owns this page`, `Imported, tracked by demo`, `hm-badge--warning`,
		`<code>old.example.com, post 123</code>`, `Changeset #42, 1 Mar 2026`,
		`/admin/plugins/demo/changesets/42`, `Things a plugin can never own`, `hm-callout--info`)
	// Nothing to hand back while the plugin tracks the page.
	lacks(t, body, `Let demo track this again`, `id="hm-ownform"`)
}

func TestEntityEditOwnershipYours(t *testing.T) {
	t.Parallel()
	body, _ := ownershipPage(t, yoursOwnership, "entity-edit-yours")
	has(t, body,
		`>Yours</span>`, `hm-badge--info`, `imports no longer change it.`, `<code>old.example.com, page 8</code>`,
		`<footer class="hm-card__foot">`, `<span>Let demo track this again</span>`, `form="hm-ownform"`,
		`<form method="post" action="/admin/entities/`+fid(11).String()+`/origin" id="hm-ownform">`, `Things a plugin can never own`)
	// The hand-back form sits after the editor's form: forms never nest.
	i, j := strings.Index(body, `id="hm-entityform"`), strings.Index(body, `id="hm-ownform"`)
	if end := strings.Index(body[i:], "</form>"); i < 0 || j < i+end {
		t.Errorf("hand-back form is inside the editor form (%d, %d)", i, j)
	}
}

func TestEntityEditOwnershipHidden(t *testing.T) {
	t.Parallel()
	for name, own := range map[string]*changeset.Ownership{"no state": nil, "none": {State: changeset.OwnershipNone}} {
		body, _ := ownershipPage(t, own, "")
		lacks(t, body, `Who owns this page`, `Things a plugin can never own`, `hm-ownform`)
		_ = name
	}
	// No reader wired: no card, no form.
	c := newContentRig(t)
	lacks(t, c.get(t, "owner-token", "/admin/entities/"+fid(11).String(), ""), `Who owns this page`, `hm-ownform`)
	// A failed lookup hides the card, not the editor.
	c, f := ownershipRig(t)
	f.getErr = errors.New("db down")
	body := c.get(t, "owner-token", "/admin/entities/"+fid(11).String(), "")
	has(t, body, `id="hm-entityform"`)
	lacks(t, body, `Who owns this page`)
}

func TestEntityEditOwnershipPluginLabel(t *testing.T) {
	t.Parallel()
	c, f := ownershipRig(t)
	f.own = yoursOwnership
	c.a.deps.Growth.Plugins = &fakePlugins{list: []PluginInfo{{Name: "demo", Runs: []RunDecl{{Name: "sync", Title: "Demo Import"}}}}}
	body := c.get(t, "owner-token", "/admin/entities/"+fid(11).String(), "")
	has(t, body, `Let Demo Import track this again`)
	lacks(t, body, `Let demo track this again`)
}

func TestEntityEditOwnershipYoursDate(t *testing.T) {
	t.Parallel()
	body, c := ownershipPage(t, yoursOwnership, "")
	want := fmtDate(c.ents.ents[fid(11)].UpdatedAt.In(time.UTC))
	has(t, body, "You edited this page on "+want)
}

func TestBlogEditorOwnership(t *testing.T) {
	t.Parallel()
	r := newBlogRig(t)
	f := &fakeOwnership{plugin: "demo", own: yoursOwnership}
	r.a.deps.Content.Ownership = f
	body := r.get(t, "owner-token", r.path(), "blogedit-yours")
	has(t, body, `id="be-own"`, `id="be-own-never"`, `>Yours</span>`, `<span>Let demo track this again</span>`, `form="hm-ownform"`,
		`action="/admin/entities/`+r.ent.ID.String()+`/origin" id="hm-ownform"`)
	// The card is in the post tab, before the SEO tab.
	if p, s := strings.Index(body, `id="be-own"`), strings.Index(body, `id="be-tabpanel-seo"`); p < 0 || p > s {
		t.Errorf("card at %d, SEO tab at %d", p, s)
	}
	f.own = trackedOwnership
	body = r.get(t, "owner-token", r.path(), "")
	has(t, body, `Imported, tracked by demo`)
	lacks(t, body, `hm-ownform`)
	f.own = nil
	lacks(t, r.get(t, "owner-token", r.path(), ""), `be-own`, `hm-ownform`)
}

// The hand-back button is shown only to the roles the route lets in.
func TestEntityEditOwnershipButtonFollowsRole(t *testing.T) {
	t.Parallel()
	for role, want := range map[string]bool{"owner": true, "editor": true, "viewer": false} {
		c, f := ownershipRig(t)
		f.own = yoursOwnership
		c.editor.Role = user.Role(role)
		rec := c.do("GET", "/admin/entities/"+fid(11).String(), "editor-token", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("%s: %d", role, rec.Code)
		}
		body := rec.Body.String()
		if want { // a user who cannot edit gets the read-only page, which has no ownership card
			has(t, body, `Who owns this page`)
		}
		if got := strings.Contains(body, `id="hm-ownform"`) && strings.Contains(body, `Let demo track this again`); got != want {
			t.Errorf("%s: hand-back button shown = %v, want %v", role, got, want)
		}
	}
}

func TestEntityOwnershipFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	plugin := i18n.A("plugin", "demo")

	t.Run("tracked", func(t *testing.T) {
		t.Parallel()
		c, f := ownershipRig(t)
		f.own = trackedOwnership
		pseudoDefault(t, c.rig)
		control := c.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
		body := c.do("GET", "/admin/entities/"+fid(11).String(), "owner-token", nil, nil).Body.String()
		wantOwn(t, body, control, "Who owns this page", "Came from", "Last import", "Things a plugin can never own",
			"Site settings, link structures, the home page, menu positions, the 404 page, robots and templates. Plugins can only suggest.",
			"A prepared page whose link would clash with one of your pages, a core address or a reserved path is refused before it is staged. Your pages always win.")
		for _, want := range []string{
			escaped("Imported, tracked by {plugin}", plugin),
			escaped("A later run of {plugin} can update this page. Editing its text, link, parent, template or SEO makes it yours.", plugin),
			escaped("Changeset #{n}, {date}", i18n.A("n", "42"), i18n.A("date", fmtDate(t0))),
		} {
			if !strings.Contains(body, want) {
				t.Errorf("missing %q", want)
			}
		}
	})

	t.Run("yours", func(t *testing.T) {
		t.Parallel()
		c, f := ownershipRig(t)
		f.own = &changeset.Ownership{State: changeset.OwnershipYours, Plugin: "demo", SourceKey: "k", ChangesetID: 42}
		pseudoDefault(t, c.rig)
		body := c.do("GET", "/admin/entities/"+fid(11).String(), "owner-token", nil, nil).Body.String()
		wantAt(t, body, `>`, "Yours", `</span>`)
		date := fmtDate(c.ents.ents[fid(11)].UpdatedAt.In(time.UTC))
		for _, want := range []string{
			escaped("Let {plugin} track this again", plugin),
			escaped("You edited this page on {date}, so imports no longer change it.", i18n.A("date", date)),
			escaped("Changeset #{n}", i18n.A("n", "42")),
		} {
			if !strings.Contains(body, want) {
				t.Errorf("missing %q", want)
			}
		}
	})

	t.Run("hand back", func(t *testing.T) {
		t.Parallel()
		c, f := ownershipRig(t)
		pseudoDefault(t, c.rig)
		if got, want := flashText(t, c.post(handBackPath(11), url.Values{})), i18n.Format(P("{plugin} will track this page again."), plugin); got != want {
			t.Errorf("success flash = %q, want %q", got, want)
		}
		f.err = changeset.ErrNotHandedOver
		if got, want := flashText(t, c.post(handBackPath(11), url.Values{})), P("A plugin already tracks this page."); got != want {
			t.Errorf("refusal flash = %q, want %q", got, want)
		}
		f.err = changeset.ErrNoMapping
		if got, want := flashText(t, c.post(handBackPath(11), url.Values{})), P("No plugin imported this page, so there is nothing to hand back."); got != want {
			t.Errorf("no mapping flash = %q, want %q", got, want)
		}
		f.err = errors.New("db down")
		rec := c.post(handBackPath(11), url.Values{})
		if rec.Code != 500 || !strings.Contains(rec.Body.String(), P("The page could not be handed back.")) {
			t.Errorf("failure = %d, want a 500 page in the pack", rec.Code)
		}
	})

	t.Run("blog editor", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		r.a.deps.Content.Ownership = &fakeOwnership{plugin: "demo", own: trackedOwnership}
		pseudoDefault(t, r.rig)
		body := r.do("GET", r.path(), "owner-token", nil, nil).Body.String()
		has(t, body, P("Who owns this page"), P("Came from"))
	})
}
