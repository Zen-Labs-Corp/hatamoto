//go:build integration

package kit

import (
	"context"
	"encoding/hex"
	"encoding/json/jsontext"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/siteconfig"
)

// kitRig is a migrated scratch database with the real services and a package
// manager that reads a signed registry served over httptest.
type kitRig struct {
	t     *testing.T
	db    *database.DB
	d     Deps
	mgr   *packages.Manager
	ents  *entity.Service
	mnus  *menu.Service
	forms *form.Service
	key   packages.Key
	idx   packages.Index
	blob  map[string][]byte
}

func newKitRig(t *testing.T) *kitRig {
	t.Helper()
	pool, _ := scratchDB(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := database.NewWithConfig(ctx, pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name, language) VALUES ('Example', 'en') ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatal(err)
	}

	r := &kitRig{t: t, db: db, blob: map[string][]byte{}}
	if r.key, err = packages.GenerateKey(); err != nil {
		t.Fatal(err)
	}
	pub, err := r.key.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	trust := packages.TrustSet{}
	trust.Add(pub)

	sites := siteconfig.NewStore(db, log)
	r.ents = entity.NewService(entity.NewPostgresSchemaRepository(db), entity.NewPostgresEntityRepository(db), log)
	r.ents.URLRegistry().SetLocales(sites.LocaleSource())
	r.mnus = menu.NewService(menu.NewPostgresRepository(db), log)
	r.forms = form.NewService(form.NewPostgresRepository(db), log)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/registry.json" {
			b, err := jsonx.Marshal(r.idx)
			if err != nil {
				t.Error(err)
			}
			doc, err := packages.SignIndex(b, r.key)
			if err != nil {
				t.Error(err)
			}
			_, _ = w.Write(doc)
			return
		}
		if b, ok := r.blob[req.URL.Path]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, req)
	}))
	t.Cleanup(srv.Close)
	r.mgr = packages.NewManager(packages.Options{
		Pool: pool, Trust: trust, MenuSeeder: r.mnus, Logger: log,
		Registry: &packages.Registry{URL: srv.URL + "/registry.json", Client: srv.Client(), Trust: trust, AllowInsecure: true},
	})
	r.d = Wire(Services{
		Manager: r.mgr, Entities: r.ents, Menus: r.mnus, Forms: r.forms, Site: sites, Comments: comment.New(db, "test-secret", log),
		Pool: pool, Address: func(context.Context) string { return "https://example.test" }, Log: log,
	})
	return r
}

// publish signs files into a package and lists it.
func (r *kitRig) publish(kind packages.Kind, name, version string, files map[string][]byte) {
	r.t.Helper()
	raw, err := packages.PackFiles(files, &r.key)
	if err != nil {
		r.t.Fatal(err)
	}
	p, err := packages.Parse(raw, packages.DefaultLimits)
	if err != nil {
		r.t.Fatal(err)
	}
	sum := p.SHA256()
	path := "/" + string(kind) + "-" + name + ".hmp"
	r.blob[path] = raw
	r.idx.Packages = slices.DeleteFunc(r.idx.Packages, func(e packages.Entry) bool { return e.Kind == kind && e.Name == name })
	r.idx.Packages = append(r.idx.Packages, packages.Entry{Kind: kind, Name: name, Version: version, URL: path, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(raw))})
	now := time.Now().UTC()
	r.idx.Version = 1
	r.idx.IssuedAt = now.Add(-time.Minute).Format(time.RFC3339)
	r.idx.ExpiresAt = now.Add(30 * 24 * time.Hour).Format(time.RFC3339)
}

// publishFixture lists the community plugin and theme (the theme declares the
// menu location "rail" when menus is not empty) and the kit itself.
func (r *kitRig) publishFixture(menus string, edit func(*packages.Kit)) {
	r.t.Helper()
	r.publish(packages.KindPlugin, "community-plug", "1.2.0", map[string][]byte{
		"plugin.json": []byte(`{"name":"community-plug","version":"1.2.0","sdk":"^0.27","permissions":["db","settings","site.scripts"]}`),
		"plugin.wasm": []byte("\x00asm\x01\x00\x00\x00"),
	})
	theme := `{"name":"community-look","version":"1.0.0"` + menus + `}`
	r.publish(packages.KindTheme, "community-look", "1.0.0", map[string][]byte{"theme.json": []byte(theme)})
	b, err := os.ReadFile("testdata/community/kit.json")
	if err != nil {
		r.t.Fatal(err)
	}
	if edit != nil {
		var k packages.Kit
		if err := jsonx.Unmarshal(b, &k); err != nil {
			r.t.Fatal(err)
		}
		edit(&k)
		if b, err = jsonx.Marshal(k); err != nil {
			r.t.Fatal(err)
		}
	}
	r.publish(packages.KindKit, "community", "1.0.0", map[string][]byte{"kit.json": b})
}

// apply reads the kit from the registry, verifies it like the callers do, plans and applies.
func (r *kitRig) apply(a Accepts) (*Plan, *Result) {
	r.t.Helper()
	ctx := context.Background()
	raw, err := r.d.Packages.Fetch(ctx, packages.KindKit, "community", "")
	if err != nil {
		r.t.Fatal(err)
	}
	p, origin, err := r.mgr.VerifyKit(ctx, raw, packages.SourceRegistry)
	if err != nil {
		r.t.Fatal(err)
	}
	pl, err := BuildPlan(ctx, r.d, p, Options{Origin: origin})
	if err != nil {
		r.t.Fatal(err)
	}
	res, err := Apply(ctx, r.d, pl, a, ApplyOptions{Actor: "owner"})
	if err != nil {
		r.t.Fatalf("apply: %v (plan refusals %v)", err, pl.Refusals)
	}
	return pl, res
}

func (r *kitRig) page(slug string) *entity.Entity {
	r.t.Helper()
	e, err := r.d.Pages.GetPage(context.Background(), nil, "page", slug)
	if err != nil {
		r.t.Fatal(err)
	}
	return e
}

func TestApplyOnRealServices(t *testing.T) {
	r := newKitRig(t)
	ctx := context.Background()
	r.publishFixture("", nil)

	avail, err := Available(ctx, r.d)
	if err != nil || len(avail) != 1 || avail[0].Name != "community" {
		t.Fatalf("available: %v %+v", err, avail)
	}

	pl, res := r.apply(Accepts{})
	if len(pl.Refusals) != 0 {
		t.Fatalf("refusals: %v", pl.Refusals)
	}
	want := map[string]int{"plugins": 1, "themes": 1, "schemas": 1, "pages": 4, "menus": 1}
	for k, n := range want {
		if res.Created[k] != n {
			t.Errorf("created[%s] = %d, want %d", k, res.Created[k], n)
		}
	}

	sc, err := r.ents.GetSchemaBySlug(ctx, "story")
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		URLPattern string `json:"url_pattern"`
		Comments   struct {
			Policy struct {
				Enabled bool `json:"enabled"`
			} `json:"policy"`
		} `json:"comments"`
	}
	if err := jsonx.Unmarshal(sc.Settings, &st); err != nil || st.URLPattern != "/item/{slug}" || st.Comments.Policy.Enabled {
		t.Fatalf("story settings %s (%v)", sc.Settings, err)
	}
	for _, slug := range []string{"latest", "newest", "submit", "guidelines"} {
		if e := r.page(slug); e == nil || e.Status != entity.StatusPublished {
			t.Errorf("page %s: %+v", slug, e)
		}
	}
	header, err := r.d.Menus.GetMenuByLocation(ctx, "header")
	if err != nil {
		t.Fatal(err)
	}
	if full, err := r.mnus.GetMenuWithItems(ctx, header.ID); err != nil || len(full.Items) != 3 {
		t.Fatalf("header items: %v %+v", err, full)
	}
	if v, ok, err := r.d.Packages.Installed(ctx, packages.KindPlugin, "community-plug"); err != nil || !ok || v != "1.2.0" {
		t.Errorf("plugin installed: %q %v %v", v, ok, err)
	}
	row, err := r.d.Applied.Get(ctx, "community")
	if err != nil || row.Version != "1.0.0" || row.AppliedBy != "owner" {
		t.Fatalf("applied row: %+v %v", row, err)
	}

	// Again: nothing is created and the row is untouched.
	_, res = r.apply(Accepts{})
	if res.Total() != 0 || res.Recorded {
		t.Errorf("second apply: %v recorded=%v", res.Created, res.Recorded)
	}
	again, err := r.d.Applied.Get(ctx, "community")
	if err != nil || !again.AppliedAt.Equal(row.AppliedAt) {
		t.Errorf("row changed: %+v -> %+v (%v)", row, again, err)
	}

	// The owner edits a page: re-applying keeps the edit.
	edited := "Latest, my way"
	home := r.page("latest")
	if _, err := r.ents.UpdateEntity(ctx, home.ID, nil, &entity.UpdateEntityInput{Name: &edited}); err != nil {
		t.Fatal(err)
	}
	r.apply(Accepts{})
	if got := r.page("latest"); got.Name != edited {
		t.Errorf("owner edit lost: %q", got.Name)
	}
}

func TestApplyKeepsAHeldMenuLocation(t *testing.T) {
	r := newKitRig(t)
	ctx := context.Background()
	r.publishFixture("", nil)
	loc := "header"
	if _, err := r.mnus.CreateMenu(ctx, &menu.CreateMenuInput{Name: "Mine", Slug: "mine", Location: &loc}); err != nil {
		t.Fatal(err)
	}
	_, res := r.apply(Accepts{})
	if res.Created["menus"] != 0 || !slices.Contains(res.Kept, "menu 'Header'") {
		t.Fatalf("created=%v kept=%v", res.Created, res.Kept)
	}
	if m, err := r.d.Menus.GetMenuByLocation(ctx, "header"); err != nil || m.Name != "Mine" {
		t.Errorf("held menu replaced: %+v %v", m, err)
	}
}

// The Header the new-site seed made (one Blog link) is not the owner's yet: the
// kit's menu replaces it. Relabelled, it is the owner's and is kept.
func TestApplyReplacesTheNewSiteHeader(t *testing.T) {
	for _, label := range []string{"Blog", "Weblog"} {
		t.Run(label, func(t *testing.T) {
			r := newKitRig(t)
			ctx := context.Background()
			r.publishFixture("", nil)
			loc, post := "header", "post"
			m, err := r.mnus.CreateMenu(ctx, &menu.CreateMenuInput{Name: "Header", Slug: "header", Location: &loc})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.mnus.CreateMenuItem(ctx, m.ID, &menu.CreateMenuItemInput{Label: label, LinkType: menu.LinkTypeArchive, SchemaSlug: &post}); err != nil {
				t.Fatal(err)
			}
			seeded := label == "Blog"
			pl, res := r.apply(Accepts{})
			if pl.Menus[0].Action != map[bool]Action{true: ActionCreate, false: ActionKeep}[seeded] {
				t.Fatalf("plan: %+v", pl.Menus)
			}
			full, err := r.mnus.GetMenuWithItems(ctx, m.ID)
			if err != nil {
				t.Fatal(err)
			}
			if seeded {
				if res.Created["menus"] != 1 || len(full.Items) != 3 || full.Items[0].Label == "Blog" {
					t.Fatalf("created=%v items=%+v", res.Created, full.Items)
				}
				// Applied again, the kit's own menu is kept.
				if _, res := r.apply(Accepts{}); res.Created["menus"] != 0 || !slices.Contains(res.Kept, "menu 'Header'") {
					t.Fatalf("second apply: created=%v kept=%v", res.Created, res.Kept)
				}
				return
			}
			if res.Created["menus"] != 0 || len(full.Items) != 1 || full.Items[0].Label != "Weblog" {
				t.Fatalf("owner menu changed: created=%v items=%+v", res.Created, full.Items)
			}
		})
	}
}

// A kit menu at a location the kit's own theme declares: the kit's menus are
// written before the theme is activated, so the kit's menu holds the location
// and the theme's default menu is not seeded over it.
func TestApplyKitMenuAtAThemeLocationWinsOverThemeDefault(t *testing.T) {
	r := newKitRig(t)
	ctx := context.Background()
	r.publishFixture(`,"menus":{"rail":{"title":"Rail","default":[{"label":"Home","url":"/"}]}}`, func(k *packages.Kit) {
		k.Menus[0].Location, k.Menus[0].Name = "rail", "Rail"
	})
	pl, res := r.apply(Accepts{ActivateTheme: true})
	if len(pl.Refusals) != 0 || pl.Menus[0].Action != ActionCreate {
		t.Fatalf("the plan offers the theme's location: %+v %v", pl.Menus, pl.Refusals)
	}
	if res.Created["menus"] != 1 || slices.Contains(res.Kept, "menu 'Rail'") {
		t.Fatalf("created=%v kept=%v", res.Created, res.Kept)
	}
	m, err := r.d.Menus.GetMenuByLocation(ctx, "rail")
	if err != nil {
		t.Fatal(err)
	}
	full, err := r.mnus.GetMenuWithItems(ctx, m.ID)
	if err != nil || len(full.Items) != 3 || full.Items[0].Label != "Latest" || full.Items[1].Label != "Newest" || full.Items[2].Label != "Submit" {
		t.Errorf("the kit's items hold the location: %+v %v", full, err)
	}
	if name, err := r.d.Packages.ActiveTheme(ctx); err != nil || name != "community-look" {
		t.Errorf("active theme %q %v", name, err)
	}
}

// On a fresh site the kit's header menu wins over the theme's default header
// menu, while the theme still seeds the footer the kit has no menu for.
func TestApplyKitMenusWinOverThemeDefaultsOnAFreshSite(t *testing.T) {
	r := newKitRig(t)
	ctx := context.Background()
	r.publishFixture(`,"menus":{"header":{"title":"Header","default":[{"label":"Home","url":"/"}]},"footer":{"title":"Footer","default":[{"label":"About","url":"/about"}]}}`, nil)
	_, res := r.apply(Accepts{ActivateTheme: true})
	if res.Created["menus"] != 1 || slices.Contains(res.Kept, "menu 'Header'") {
		t.Fatalf("created=%v kept=%v", res.Created, res.Kept)
	}
	items := func(loc string) []*menu.MenuItem {
		t.Helper()
		m, err := r.d.Menus.GetMenuByLocation(ctx, loc)
		if err != nil {
			t.Fatalf("%s: %v", loc, err)
		}
		full, err := r.mnus.GetMenuWithItems(ctx, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		return full.Items
	}
	if h := items("header"); len(h) != 3 || h[0].Label != "Latest" {
		t.Errorf("header holds the kit's items: %+v", h)
	}
	if f := items("footer"); len(f) != 1 || f[0].Label != "About" {
		t.Errorf("footer is the theme's seeded menu: %+v", f)
	}
}

// The untouched first-boot home is rewritten in place by the kit's homepage.
func TestApplyReplacesTheStarterHomeOnRealServices(t *testing.T) {
	r := newKitRig(t)
	ctx := context.Background()
	r.publishFixture("", func(k *packages.Kit) { k.Pages[0].Slug, k.Switches.Homepage = "home", "home" })
	sc, err := r.ents.GetSchemaBySlug(ctx, "page")
	if err != nil {
		t.Fatal(err)
	}
	old, err := r.d.Pages.CreatePublished(ctx, &entity.CreateEntityInput{SchemaID: sc.ID, Name: "Example", Slug: "home", Attributes: seedAttrs(t, "Example")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, res := r.apply(Accepts{Homepage: true, ActivateTheme: true})
	got := r.page("home")
	if got.ID != old.ID || got.Name != "Latest" || !strings.Contains(string(got.Attributes), "rich-text") {
		t.Fatalf("page not replaced in place: %+v", got)
	}
	if res.Created["pages"] != 4 {
		t.Errorf("created=%v", res.Created)
	}
	if h, err := r.d.Site.Homepage(ctx); err != nil || h == nil || h.ID != old.ID {
		t.Errorf("homepage %v %v", h, err)
	}
}

// A fresh site has no explicit homepage: "/" serves its first-boot "home" page.
// The plan must still count it as fresh, so the theme and homepage ticks start on.
func TestPlanFreshSiteWithoutExplicitHomepage(t *testing.T) {
	r := newKitRig(t)
	ctx := context.Background()
	r.publishFixture("", nil)
	sc, err := r.ents.GetSchemaBySlug(ctx, "page")
	if err != nil {
		t.Fatal(err)
	}
	seed := `{"page_doc":{"v":2,"nodes":[{"t":"container","id":"c-welcome","p":{"v1":true,"tag":"section"},"c":[{"t":"component","id":"welcome","p":{"type":"hero","content":{"headline":"Example"}}}]}]}}`
	if _, err := r.d.Pages.CreatePublished(ctx, &entity.CreateEntityInput{SchemaID: sc.ID, Name: "Example", Slug: "home", Attributes: []byte(seed)}, nil); err != nil {
		t.Fatal(err)
	}
	plan := func() *Plan {
		raw, err := r.d.Packages.Fetch(ctx, packages.KindKit, "community", "")
		if err != nil {
			t.Fatal(err)
		}
		p, origin, err := r.mgr.VerifyKit(ctx, raw, packages.SourceRegistry)
		if err != nil {
			t.Fatal(err)
		}
		pl, err := BuildPlan(ctx, r.d, p, Options{Origin: origin})
		if err != nil {
			t.Fatal(err)
		}
		return pl
	}
	if !plan().Fresh {
		t.Fatal("seed home page without an explicit homepage: plan not fresh")
	}
	home := r.page("home")
	edited := jsontext.Value(strings.Replace(seed, `"id":"welcome"`, `"id":"mine"`, 1))
	if _, err := r.ents.UpdateEntity(ctx, home.ID, nil, &entity.UpdateEntityInput{Attributes: &edited}); err != nil {
		t.Fatal(err)
	}
	if plan().Fresh {
		t.Fatal("edited home page: plan still fresh")
	}
}

func TestApplyCreatesNestedChildPage(t *testing.T) {
	r := newKitRig(t)
	ctx := context.Background()
	r.publishFixture("", func(k *packages.Kit) {
		withNestedPages(k)
		// The real validator wants a described field.
		k.Schemas[len(k.Schemas)-1].Schema = jsontext.Value(`{"type":"object","properties":{"summary":{"type":"string"}}}`)
	})

	pl, res := r.apply(Accepts{})
	if len(pl.Refusals) != 0 {
		t.Fatalf("refusals: %v", pl.Refusals)
	}
	if res.Created["pages"] != 6 {
		t.Fatalf("created = %v", res.Created)
	}

	shop, err := r.d.Pages.GetPage(ctx, nil, "nested", "shop")
	if err != nil || shop == nil {
		t.Fatalf("shop: %+v %v", shop, err)
	}
	child, err := r.d.Pages.GetPage(ctx, &shop.ID, "nested", "details")
	if err != nil || child == nil {
		t.Fatalf("child: %+v %v", child, err)
	}
	if child.ParentID == nil || *child.ParentID != shop.ID {
		t.Fatalf("child parent = %v, want %s", child.ParentID, shop.ID)
	}

	snap, err := r.ents.URLRegistry().Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pub := entity.NewPostgresPublicRepository(r.db)
	for _, c := range []struct {
		segs []string
		want string
		id   uuid.UUID
	}{
		{[]string{"shop"}, "/shop", shop.ID},
		{[]string{"shop", "details"}, "/shop/details", child.ID},
	} {
		e, err := pub.GetPublishedByPath(ctx, c.segs, []string{"nested"})
		if err != nil {
			t.Fatalf("%v: %v", c.segs, err)
		}
		if e.ID != c.id {
			t.Errorf("%v resolves to %s, want %s", c.segs, e.ID, c.id)
		}
		if got := snap.EntityPath(e, c.segs[:len(c.segs)-1]); got != c.want {
			t.Errorf("path = %q, want %q", got, c.want)
		}
	}

	pl, res = r.apply(Accepts{})
	if res.Total() != 0 || !slices.Contains(pl.Kept, "page 'details'") {
		t.Errorf("second apply: created=%v kept=%v", res.Created, pl.Kept)
	}
}

// A ticked kit form is created through the form service with its ids, logic
// and settings as written; applying again keeps it, and a taken slug is kept.
func TestKitApplyCreatesForms(t *testing.T) {
	ctx := context.Background()
	r := newKitRig(t)
	mine, err := r.forms.CreateForm(ctx, &form.CreateFormInput{Name: "Mine", Slug: "contact", Fields: []form.FormField{{ID: "x1", Type: form.FieldTypeText, Name: "x", Label: "X"}}})
	if err != nil {
		t.Fatal(err)
	}
	want := []form.FormField{
		{ID: "f1", Type: form.FieldTypeText, Name: "full_name", Label: "Name"},
		{ID: "f2", Type: form.FieldTypeEmail, Name: "email", Label: "Email"},
		{ID: "f3", Type: form.FieldTypeText, Name: "details", Label: "Details", Logic: &form.FieldLogic{FieldID: "f1", Op: "filled"}},
		{ID: "f4", Type: form.FieldTypeConsent, Name: "consent", Label: "I agree", Link: "/privacy"},
	}
	r.publishFixture("", func(k *packages.Kit) {
		k.Requires = append(k.Requires, "kit.forms")
		k.Forms = []packages.KitForm{
			{Slug: "enquiry", Name: "Enquiry", Fields: slices.Clone(want), Settings: form.FormSettings{RetentionDays: 365, SuccessRedirectURL: "/thanks", NoIP: true}},
			{Slug: "contact", Name: "Contact", Fields: slices.Clone(want)},
		}
	})

	pl, res := r.apply(Accepts{Forms: []string{"enquiry", "contact"}})
	if got := formActions(pl); !slices.Equal(got, []Action{ActionCreate, ActionKeep}) {
		t.Fatalf("plan actions = %v", got)
	}
	if res.Created["forms"] != 1 || !hasText(res.Kept, "form 'contact'") {
		t.Fatalf("created=%v kept=%v", res.Created, res.Kept)
	}
	got, err := r.forms.GetFormBySlug(ctx, "enquiry")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != form.StatusActive || got.Name != "Enquiry" {
		t.Errorf("status=%q name=%q", got.Status, got.Name)
	}
	if len(got.Fields) != len(want) {
		t.Fatalf("fields = %+v", got.Fields)
	}
	for i, w := range want {
		g := got.Fields[i]
		if g.ID != w.ID || g.Type != w.Type || g.Name != w.Name || g.Label != w.Label || g.Link != w.Link || !reflect.DeepEqual(g.Logic, w.Logic) {
			t.Errorf("field %d = %+v, want %+v", i, g, w)
		}
	}
	if s := got.Settings; s.RetentionDays != 365 || !s.NoIP || s.SuccessRedirectURL != "/thanks" || s.NotifyEmail != nil {
		t.Errorf("settings = %+v", s)
	}

	again, err := r.forms.GetFormBySlug(ctx, "contact")
	if err != nil {
		t.Fatal(err)
	}
	if again.Name != "Mine" || again.ID != mine.ID || len(again.Fields) != 1 {
		t.Errorf("a taken slug was changed: %+v", again)
	}

	pl, res = r.apply(Accepts{Forms: []string{"enquiry", "contact"}})
	if got := formActions(pl); !slices.Equal(got, []Action{ActionKeep, ActionKeep}) {
		t.Fatalf("second plan actions = %v", got)
	}
	if res.Created["forms"] != 0 || !hasText(res.Kept, "form 'enquiry'") {
		t.Errorf("second apply: created=%v kept=%v", res.Created, res.Kept)
	}
	if after, _ := r.forms.GetFormBySlug(ctx, "enquiry"); after == nil || !after.UpdatedAt.Equal(got.UpdatedAt) {
		t.Errorf("the kept form was updated")
	}
}
