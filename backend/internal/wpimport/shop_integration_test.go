//go:build integration

package wpimport

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// The WooCommerce cart, checkout and account pages, brought back with
// Selection.WooPages, are drafts with the owner's own text kept: published they
// were frozen copies of an empty cart with prices and dead buttons. The shop
// page gives its address to the product archive, a menu item for it links the
// products, and menu items for the other shop pages are left out.
func TestWooCommercePagesImportAsDrafts_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	d := NewDeps(db, DepsConfig{MediaDir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(d.Close)
	pool := db.Pool()
	const host = "woo.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_menus WHERE slug = 'woo-test-main'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE schema_id IN (SELECT id FROM hatamoto_entity_schemas WHERE slug = 'product')`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entity_schemas WHERE slug = 'product'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	dump := shopDump()
	dump.Site.URL = "https://" + host
	for i := range dump.Items {
		dump.Items[i].Link = strings.Replace(dump.Items[i].Link, "shop.example", host, 1)
		dump.Items[i].Slug = "woo-" + dump.Items[i].Slug
		dump.Items[i].Link = strings.Replace(dump.Items[i].Link, "/"+strings.TrimPrefix(dump.Items[i].Slug, "woo-")+"/", "/"+dump.Items[i].Slug+"/", 1)
	}
	dump.Detect.CustomTypes[0].ArchiveSlug = "woo-shop"
	dump.Menus = []Menu{{ID: "900", Name: "Main", Slug: "woo-test-main", Items: []MenuItem{
		{ID: "901", Title: "", Type: "post_type", Object: "page", ObjectID: "35", URL: "https://" + host + "/woo-shop/", Order: 1},
		{ID: "902", Title: "Basket", Type: "post_type", Object: "page", ObjectID: "36", URL: "https://" + host + "/woo-cart/", Order: 2},
		{ID: "903", Title: "", Type: "post_type", Object: "page", ObjectID: "13", URL: "https://" + host + "/woo-about/", Order: 3},
	}}}
	markShop(dump, map[string]string{"38": shopRoleAccount})
	r, err := NewRunner(d, NewStore(pool, "https://"+host), dump, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if r.run, err = r.st.StartRun(ctx, RunRunning, nil); err != nil {
		t.Fatal(err)
	}
	r.state = &SiteState{Mode: ModeExisting}
	for _, step := range []func(context.Context) error{r.prepareSchemas, r.contentStep, r.linksStep, r.importMenus} {
		if err := step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.res.Errors) > 0 {
		t.Fatalf("errors: %+v", r.res.Errors)
	}
	status := map[string]entity.EntityStatus{}
	var cart *entity.Entity
	for id, info := range r.infos {
		if info.ent == nil {
			t.Fatalf("item %s not imported", id)
		}
		status[info.item.Slug] = info.ent.Status
		if info.item.ShopRole == shopRoleCart {
			cart = info.ent
		}
	}
	for slug, want := range map[string]entity.EntityStatus{"woo-shop": entity.StatusDraft, "woo-cart": entity.StatusDraft, "woo-checkout": entity.StatusDraft,
		"woo-my-account": entity.StatusDraft, "woo-about": entity.StatusPublished, "woo-road-105": entity.StatusPublished} {
		if status[slug] != want {
			t.Errorf("%s: %s, want %s", slug, status[slug], want)
		}
	}
	var attrs map[string]any
	if cart == nil || jsonx.Unmarshal(cart.Attributes, &attrs, jsonx.StoredLoose) != nil || !strings.Contains(attrs["content"].(string), "Free fitting.") {
		t.Errorf("the owner's text on the cart page was not kept: %v", attrs["content"])
	}

	sc, err := d.Entities.GetSchemaBySlug(ctx, "product")
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := jsonx.Unmarshal(sc.Settings, &settings, jsonx.StoredLoose); err != nil || settings["archive_path"] != "/woo-shop" {
		t.Errorf("product archive is not at the shop page's address: %s", sc.Settings)
	}

	m, err := d.Menus.GetMenuBySlug(ctx, "woo-test-main")
	if err != nil {
		t.Fatal(err)
	}
	full, err := d.Menus.GetMenuWithItems(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range full.Items {
		u := ""
		if it.URL != nil {
			u = *it.URL
		}
		got = append(got, it.Label+" "+it.LinkType+" "+u)
	}
	if len(got) != 2 || got[0] != "Shop custom /woo-shop" || !strings.HasPrefix(got[1], "About entity") {
		t.Errorf("menu items %q: want the shop linking the products and About, no Basket", got)
	}
	if !strings.Contains(strings.Join(r.res.Warnings, "\n"), `menu item "Basket" left out: it links the WooCommerce cart page, which is a draft here`) {
		t.Errorf("no warning for the left out menu item: %q", r.res.Warnings)
	}

	// WordPress showed the shop on the front page: a draft cannot be the
	// home page, so the site keeps its own and the report says why.
	d.Site.Invalidate()
	before, err := d.Site.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	r.dump.Site.ShowOnFront, r.dump.Site.FrontPageID = "page", 35
	r.state = &SiteState{Mode: ModeEmpty}
	if err := r.finish(ctx); err != nil {
		t.Fatal(err)
	}
	d.Site.Invalidate()
	after, err := d.Site.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.HomepageEntityID != before.HomepageEntityID {
		t.Errorf("the draft shop page became the home page")
	}
	if !strings.Contains(strings.Join(r.res.Warnings, "\n"), "home page kept: WordPress showed its WooCommerce shop page on the front page") {
		t.Errorf("no warning about the shop on the front page: %q", r.res.Warnings)
	}
}
