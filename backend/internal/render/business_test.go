package render

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/seo"
)

// graphNodes marshals the site graph the way the head does and returns the
// nodes of its @graph.
func graphNodes(t *testing.T, v *PageView) []map[string]any {
	t.Helper()
	b, err := jsonx.Marshal(siteGraphLD(v))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Graph []map[string]any `json:"@graph"`
	}
	if err := jsonx.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Graph
}

func nodeTypes(nodes []map[string]any) []string {
	var out []string
	for _, n := range nodes {
		out = append(out, n["@type"].(string))
	}
	return out
}

func businessPage(b *BusinessView) *PageView {
	return &PageView{
		BaseURL: "https://example.test/",
		Site: SiteView{
			Name: "Example Site", Phone: "site-phone", Hours: "site hours",
			Address: Address{Street: "Site Street", City: "Site City"},
		},
		Business: b,
	}
}

func TestSiteGraph_NoBusinessKeepsTwoNodes(t *testing.T) {
	nodes := graphNodes(t, businessPage(nil))
	if got := nodeTypes(nodes); !reflect.DeepEqual(got, []string{"Organization", "WebSite"}) {
		t.Fatalf("types = %v, want Organization, WebSite", got)
	}
}

func TestSiteGraph_LocalBusinessNode(t *testing.T) {
	v := businessPage(&BusinessView{
		ID:      "xx",
		Phone:   "own-phone",
		Address: Address{Street: "Example Street 1", City: "Sample City", PostalCode: "1000", Country: "EX"},
		POBox:   "Box 7", Lat: "-12.5", Lng: "33.25",
		MapURL: "https://example.test/map", GBPURL: "https://example.test/profile",
		OpeningHours: []HoursView{{Days: []string{"Monday", "Tuesday"}, Opens: "09:00", Closes: "17:00"}, {Opens: "01:00"}},
		SpecialHours: []SpecialHoursView{
			{From: "2030-12-24", To: "2030-12-26", Closed: true},
			{From: "2030-01-01", Opens: "10:00", Closes: "12:00"},
		},
		AreaServed: []string{"Sample Region"}, Currency: "USD", PriceRange: "$$",
		TaxID:         "T1",
		SameAs:        []string{"https://example.test/a", "https://example.test/profile"},
		ContactPoints: []ContactPointView{{Type: "sales", Phone: "555"}, {Type: "empty"}},
		Rating:        Rating{Value: "4.5", Count: "12"},
	})
	nodes := graphNodes(t, v)
	if got := nodeTypes(nodes); !reflect.DeepEqual(got, []string{"Organization", "LocalBusiness", "WebSite"}) {
		t.Fatalf("types = %v", got)
	}
	lb := nodes[1]
	if lb["@id"] != "https://example.test#localbusiness-xx" {
		t.Errorf("@id = %v", lb["@id"])
	}
	if p, _ := lb["parentOrganization"].(map[string]any); p["@id"] != "https://example.test#organization" {
		t.Errorf("parentOrganization = %v", lb["parentOrganization"])
	}
	if lb["name"] != "Example Site" {
		t.Errorf("name = %v, want the site name", lb["name"])
	}
	if lb["telephone"] != "own-phone" || lb["taxID"] != "T1" || lb["priceRange"] != "$$" || lb["currenciesAccepted"] != "USD" || lb["hasMap"] != "https://example.test/map" {
		t.Errorf("scalar fields = %v", lb)
	}
	addr, _ := lb["address"].(map[string]any)
	want := map[string]any{
		"@type": "PostalAddress", "streetAddress": "Example Street 1", "addressLocality": "Sample City",
		"postalCode": "1000", "addressCountry": "EX", "postOfficeBoxNumber": "Box 7",
	}
	if !reflect.DeepEqual(addr, want) {
		t.Errorf("address = %v, want %v", addr, want)
	}
	// Pinned deliberately: coordinates are JSON numbers, one regular block is an
	// object, and special hours have their own key.
	if geo, _ := lb["geo"].(map[string]any); geo["latitude"] != -12.5 || geo["longitude"] != 33.25 || geo["@type"] != "GeoCoordinates" {
		t.Errorf("geo = %v", lb["geo"])
	}
	reg, _ := lb["openingHoursSpecification"].(map[string]any)
	if !reflect.DeepEqual(reg["dayOfWeek"], []any{"Monday", "Tuesday"}) || reg["opens"] != "09:00" || reg["closes"] != "17:00" {
		t.Errorf("regular hours = %v (the block without days is skipped)", lb["openingHoursSpecification"])
	}
	specials, _ := lb["specialOpeningHoursSpecification"].([]any)
	if len(specials) != 2 {
		t.Fatalf("specialOpeningHoursSpecification = %v, want 2", specials)
	}
	closed := specials[0].(map[string]any)
	if closed["validFrom"] != "2030-12-24" || closed["validThrough"] != "2030-12-26" || closed["opens"] != "00:00" || closed["closes"] != "00:00" {
		t.Errorf("closed special hours = %v", closed)
	}
	day := specials[1].(map[string]any)
	if day["validThrough"] != "2030-01-01" || day["opens"] != "10:00" {
		t.Errorf("single day special hours = %v", day)
	}
	if !reflect.DeepEqual(lb["sameAs"], []any{"https://example.test/a", "https://example.test/profile"}) {
		t.Errorf("sameAs = %v (the profile URL must not repeat)", lb["sameAs"])
	}
	if cps, _ := lb["contactPoint"].([]any); len(cps) != 1 {
		t.Errorf("contactPoint = %v, want the empty point dropped", lb["contactPoint"])
	}
	if r, _ := lb["aggregateRating"].(map[string]any); r["ratingValue"] != "4.5" || r["ratingCount"] != "12" {
		t.Errorf("aggregateRating = %v", lb["aggregateRating"])
	}
}

func TestSiteGraph_LocalBusinessTypeAndNameOverride(t *testing.T) {
	v := businessPage(&BusinessView{ID: "xx", Type: "Restaurant", Name: "Branch", Address: Address{City: "Sample City"}})
	lb := graphNodes(t, v)[1]
	if lb["@type"] != "Restaurant" || lb["name"] != "Branch" {
		t.Errorf("type/name = %v / %v", lb["@type"], lb["name"])
	}
	if org := graphNodes(t, v)[0]; org["name"] != "Example Site" {
		t.Errorf("the Organization name must stay the site name, got %v", org["name"])
	}
}

// The site-wide address, phone and hours feed the Organization only; the
// LocalBusiness prints exactly what its view holds.
func TestSiteGraph_LocalBusinessNeverReadsSiteContact(t *testing.T) {
	v := businessPage(&BusinessView{ID: "xx", Address: Address{City: "Sample City"}})
	lb := graphNodes(t, v)[1]
	raw, _ := jsonx.Marshal(lb)
	for _, leak := range []string{"Site Street", "Site City", "site-phone", "site hours"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("LocalBusiness carries site-wide %q: %s", leak, raw)
		}
	}
	if _, ok := lb["telephone"]; ok {
		t.Errorf("telephone must be absent when the view has none")
	}
}

func TestSiteGraph_OrganizationPOBox(t *testing.T) {
	v := businessPage(nil)
	v.Site.Org = OrgView{POBox: "PO 12"}
	addr, _ := graphNodes(t, v)[0]["address"].(map[string]any)
	if addr["@type"] != "PostalAddress" || addr["postOfficeBoxNumber"] != "PO 12" {
		t.Errorf("address = %v, want a PostalAddress with the PO box", addr)
	}
	v.Site.Address = Address{City: "Sample City"}
	addr, _ = graphNodes(t, v)[0]["address"].(map[string]any)
	if addr["postOfficeBoxNumber"] != "PO 12" || addr["addressLocality"] != "Sample City" {
		t.Errorf("address = %v, want the PO box beside the city", addr)
	}
}

func TestSiteGraph_OrganizationExtrasOnlyWhenSet(t *testing.T) {
	bare := graphNodes(t, businessPage(nil))[0]
	for _, k := range []string{"legalName", "taxID", "faxNumber", "email", "aggregateRating", "sameAs"} {
		if _, ok := bare[k]; ok {
			t.Errorf("bare Organization has %q", k)
		}
	}

	v := businessPage(nil)
	v.Site.SocialLinks = []Link{{Label: "A", URL: "https://example.test/a"}}
	v.Site.Org = OrgView{
		LegalName: "Example Legal", TaxID: "T9", Fax: "fax", Email: "hello@example.test",
		SameAs: []string{"https://example.test/a", "https://example.test/b"},
		Rating: Rating{Value: "4", Count: "3"},
	}
	org := graphNodes(t, v)[0]
	if org["legalName"] != "Example Legal" || org["taxID"] != "T9" || org["faxNumber"] != "fax" || org["email"] != "hello@example.test" {
		t.Errorf("org = %v", org)
	}
	if !reflect.DeepEqual(org["sameAs"], []any{"https://example.test/a", "https://example.test/b"}) {
		t.Errorf("sameAs = %v, want social link first and no repeat", org["sameAs"])
	}
	if r, _ := org["aggregateRating"].(map[string]any); r["ratingValue"] != "4" {
		t.Errorf("aggregateRating = %v", org["aggregateRating"])
	}
}

func TestHeadGeoRegionMeta(t *testing.T) {
	v := businessPage(nil)
	v.GeoRegion = "ZZ-Q"
	out := renderHead(t, buildHeadView(context.Background(), v, nil))
	if !strings.Contains(out, `<meta name="geo.region" content="ZZ-Q">`) {
		t.Errorf("geo.region missing:\n%s", out)
	}

	for name, page := range map[string]*PageView{
		"no region value": businessPage(&BusinessView{ID: "xx", Address: Address{City: "Sample City"}}),
	} {
		out := renderHead(t, buildHeadView(context.Background(), page, nil))
		if strings.Contains(out, "geo.region") {
			t.Errorf("%s: geo.region must not print:\n%s", name, out)
		}
	}
}

func TestLocalBusinessOpeningHoursOmitEmptyTimes(t *testing.T) {
	v := businessPage(&BusinessView{
		ID: "xx", Address: Address{City: "Sample City"},
		OpeningHours: []HoursView{{Days: []string{"Monday"}}},
		SpecialHours: []SpecialHoursView{{From: "2030-01-01"}},
	})
	// Pinned deliberately: a special row with a date but no times and not
	// closed prints nothing, so only the regular block remains.
	lb := graphNodes(t, v)[1]
	reg, _ := lb["openingHoursSpecification"].(map[string]any)
	if reg == nil || reg["dayOfWeek"] == nil {
		t.Fatalf("regular block = %v", lb["openingHoursSpecification"])
	}
	for _, k := range []string{"opens", "closes"} {
		if _, ok := reg[k]; ok {
			t.Errorf("%v has an empty %q key", reg, k)
		}
	}
	if _, ok := lb["specialOpeningHoursSpecification"]; ok {
		t.Errorf("a special row without times printed: %v", lb["specialOpeningHoursSpecification"])
	}
}

// multiPage is a page of locale xx on a site with locales xx, yy and zz, where
// xx and zz have an office.
func multiPage(mode string) *PageView {
	v := businessPage(&BusinessView{
		ID: "xx", Phone: "xx-phone", VATID: "V-XX",
		Address: Address{Street: "Example Street 1", City: "Sample City"}, POBox: "Box 7",
	})
	v.Locale = "en-XX"
	v.Site.OrgAddress = mode
	v.Site.Language = "en-XX"
	v.Locales = []LocaleSummary{
		{Tag: "en-XX", CountryName: "Xland", Phone: "xx-phone", Language: "English", PriceRange: "$$", Currency: "XXD", HasOffice: true},
		{Tag: "en-YY", CountryName: "Yland", Language: "English"},
		{Tag: "fr-ZZ", CountryName: "Zland", Phone: "zz-phone", Language: "French",
			ContactPoints: []ContactPointView{{Name: "Sales", AreaServed: "Europe", AvailableLanguage: "Franglais"}}, HasOffice: true},
	}
	return v
}

func orgOf(t *testing.T, v *PageView) map[string]any {
	t.Helper()
	return graphNodes(t, v)[0]
}

func TestOrgNode_AddressSetting(t *testing.T) {
	tests := []struct {
		mode, locale  string
		office        bool
		wantStreet    string
		wantTelephone string
	}{
		{"", "xx", true, "Site Street", "site-phone"},
		{"locale", "xx", true, "Example Street 1", "xx-phone"},
		{"locale", "yy", false, "", ""},
		{"locale_or_site", "xx", true, "Example Street 1", "xx-phone"},
		{"locale_or_site", "yy", false, "Site Street", "site-phone"},
	}
	for _, tt := range tests {
		v := multiPage(tt.mode)
		if !tt.office {
			v.Business = nil
		}
		org := orgOf(t, v)
		addr, _ := org["address"].(map[string]any)
		street, _ := addr["streetAddress"].(string)
		tel, _ := org["telephone"].(string)
		if street != tt.wantStreet || tel != tt.wantTelephone {
			t.Errorf("mode %q office %v: street %q phone %q, want %q %q", tt.mode, tt.office, street, tel, tt.wantStreet, tt.wantTelephone)
		}
	}
	// A shared page and a single-locale page always print the site address.
	shared := multiPage("locale")
	shared.Shared, shared.Business = true, nil
	if addr, _ := orgOf(t, shared)["address"].(map[string]any); addr["streetAddress"] != "Site Street" {
		t.Errorf("shared page address = %v", addr)
	}
	single := multiPage("locale")
	single.Locales = nil
	if addr, _ := orgOf(t, single)["address"].(map[string]any); addr["streetAddress"] != "Site Street" {
		t.Errorf("single-locale address = %v", addr)
	}
}

func TestOrgNode_AreaServedAndContactPoints(t *testing.T) {
	org := orgOf(t, multiPage(""))
	wantArea := []any{
		map[string]any{"@type": "Country", "name": "Xland", "identifier": "XX"},
		map[string]any{"@type": "Country", "name": "Yland", "identifier": "YY"},
		map[string]any{"@type": "Country", "name": "Zland", "identifier": "ZZ"},
	}
	if !reflect.DeepEqual(org["areaServed"], wantArea) {
		t.Errorf("areaServed = %v", org["areaServed"])
	}
	points, _ := org["contactPoint"].([]any)
	if len(points) != 3 {
		t.Fatalf("contactPoint = %v, want 2 locale points and the site point", org["contactPoint"])
	}
	xx, zz, site := points[0].(map[string]any), points[1].(map[string]any), points[2].(map[string]any)
	if xx["telephone"] != "xx-phone" || xx["areaServed"] != "Xland" || xx["availableLanguage"] != "English" {
		t.Errorf("xx point = %v", xx)
	}
	if _, named := zz["name"]; named || zz["areaServed"] != "Zland" || zz["availableLanguage"] != "French" {
		t.Errorf("zz point = %v", zz)
	}
	if site["telephone"] != "site-phone" || site["availableLanguage"] != "en-XX" {
		t.Errorf("site point = %v", site)
	}
	if org["priceRange"] != "$$" || org["currenciesAccepted"] != "XXD" {
		t.Errorf("locale values: %v", org)
	}

	// One point only: an object, as on a single-locale site.
	v := multiPage("")
	v.Locales[0].Phone, v.Locales[2].Phone = "", ""
	if _, ok := orgOf(t, v)["contactPoint"].(map[string]any); !ok {
		t.Errorf("a single point must be an object: %v", orgOf(t, v)["contactPoint"])
	}

	// A shared page and a single-locale site print none of it.
	for name, page := range map[string]*PageView{"shared": multiPage(""), "single": multiPage("")} {
		if name == "shared" {
			page.Shared, page.Business = true, nil
		} else {
			page.Locales = nil
		}
		org := orgOf(t, page)
		for _, k := range []string{"areaServed", "image", "priceRange", "currenciesAccepted"} {
			if _, ok := org[k]; ok {
				t.Errorf("%s page prints %q", name, k)
			}
		}
		if _, ok := org["contactPoint"].(map[string]any); !ok {
			t.Errorf("%s page contactPoint = %v, want the site object", name, org["contactPoint"])
		}
	}
}

func TestOrgNode_ExtraFields(t *testing.T) {
	v := businessPage(nil)
	v.Site.LogoURL = "/media/logo.png"
	v.Site.Tagline = "Tagline"
	v.Site.Org = OrgView{
		Description: "About", AlternateName: "Alt", Slogan: "Slo", FoundingDate: "2009", VATID: "V9",
		EmployeesMin: 10, EmployeesMax: 50, LogoObject: true,
	}
	org := orgOf(t, v)
	if org["description"] != "About" || org["alternateName"] != "Alt" || org["slogan"] != "Slo" || org["foundingDate"] != "2009" || org["vatID"] != "V9" {
		t.Errorf("org = %v", org)
	}
	if n, _ := org["numberOfEmployees"].(map[string]any); n["@type"] != "QuantitativeValue" || n["minValue"] != float64(10) || n["maxValue"] != float64(50) {
		t.Errorf("numberOfEmployees = %v", org["numberOfEmployees"])
	}
	if org["logo"] != "https://example.test/media/logo.png" {
		t.Errorf("logo without dimensions must stay a string, got %v", org["logo"])
	}
	v.Site.LogoWidth, v.Site.LogoHeight = 640, 200
	logo, _ := orgOf(t, v)["logo"].(map[string]any)
	if logo["@type"] != "ImageObject" || logo["url"] != "https://example.test/media/logo.png" || logo["width"] != float64(640) || logo["height"] != float64(200) {
		t.Errorf("logo = %v", logo)
	}
	v.Site.Org.LogoObject = false
	if _, ok := orgOf(t, v)["logo"].(string); !ok {
		t.Errorf("logo with the setting off must be a string")
	}
	v.Site.Org.Description = ""
	if orgOf(t, v)["description"] != "Tagline" {
		t.Errorf("description must fall back to the tagline")
	}
}

func TestRatingLD(t *testing.T) {
	if got := ratingLD(Rating{Value: "4", Count: "12"}); !reflect.DeepEqual(got, map[string]any{"@type": "AggregateRating", "ratingValue": "4", "ratingCount": "12"}) {
		t.Errorf("default = %v", got)
	}
	got := ratingLD(Rating{Value: "4", Count: "12", Best: "5", Worst: "1", CountType: "reviews"})
	want := map[string]any{"@type": "AggregateRating", "ratingValue": "4", "bestRating": "5", "worstRating": "1", "reviewCount": float64(12)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reviews = %v", got)
	}
	if b, _ := jsonx.Marshal(got["reviewCount"]); string(b) != "12" {
		t.Errorf("reviewCount JSON = %s, want 12", b)
	}
	if got := ratingLD(Rating{Value: "4", Count: "0x10", CountType: "reviews"}); got["reviewCount"] != nil || got["ratingCount"] != nil {
		t.Errorf("bad review count printed: %v", got)
	}
}

func TestLocalBusinessNode_LocaleDetails(t *testing.T) {
	v := multiPage("")
	v.Segment = "xx"
	v.Site.LogoURL = "/media/logo.png"
	v.Site.Tagline = "Tagline"
	v.Business.Name = "Branch"
	v.Business.Lat, v.Business.Lng = "1.5", "2"
	v.Business.CountryName = "Xland"
	v.Business.ContactPoints = []ContactPointView{{Type: "sales", Phone: "1", Name: "Sales", AreaServed: "EU"}}
	v.Locales[0].Home = "https://example.test/xx/"
	lb := graphNodes(t, v)[1]
	if lb["url"] != "https://example.test/xx/" || lb["legalName"] != "Branch" || lb["vatID"] != "V-XX" {
		t.Errorf("lb = %v", lb)
	}
	if lb["image"] != "https://example.test/media/logo.png" || lb["description"] != "Tagline" {
		t.Errorf("image/description fall back to the site: %v", lb)
	}
	if want := map[string]any{"@type": "Country", "name": "Xland", "identifier": "XX"}; !reflect.DeepEqual(lb["areaServed"], want) {
		t.Errorf("areaServed = %v", lb["areaServed"])
	}
	cps, _ := lb["contactPoint"].([]any)
	cp, _ := cps[0].(map[string]any)
	if cp["name"] != "Sales" || cp["areaServed"] != "EU" || cp["availableLanguage"] != "English" {
		t.Errorf("contact point = %v", cp)
	}
	v.Business.Image, v.Business.Description = "/media/office.png", "Local"
	v.Business.AreaServed = []string{"Region"}
	lb = graphNodes(t, v)[1]
	if lb["image"] != "https://example.test/media/office.png" || lb["description"] != "Local" || !reflect.DeepEqual(lb["areaServed"], []any{"Region"}) {
		t.Errorf("own values win: %v", lb)
	}
	v.Locales = nil
	if got := graphNodes(t, v)[1]["url"]; got != "https://example.test/xx" {
		t.Errorf("url fallback = %v", got)
	}
}

func TestLocalBusinessNode_GeoAndHoursShapes(t *testing.T) {
	v := businessPage(&BusinessView{ID: "xx", Address: Address{City: "Sample City"}})
	for _, c := range []struct{ lat, lng string }{{"1", ""}, {"", "1"}, {"0x1p3", "2"}, {"NaN", "2"}, {"Inf", "2"}} {
		v.Business.Lat, v.Business.Lng = c.lat, c.lng
		if _, ok := graphNodes(t, v)[1]["geo"]; ok {
			t.Errorf("geo printed for %q, %q", c.lat, c.lng)
		}
	}
	v.Business.OpeningHours = []HoursView{{Days: []string{"Monday"}, Opens: "09:00"}, {Days: []string{"Friday"}, Opens: "10:00"}}
	v.Business.SpecialHours = []SpecialHoursView{{From: "2030-01-01", Closed: true}}
	lb := graphNodes(t, v)[1]
	if list, _ := lb["openingHoursSpecification"].([]any); len(list) != 2 {
		t.Errorf("several regular blocks must be a list: %v", lb["openingHoursSpecification"])
	}
	if _, ok := lb["specialOpeningHoursSpecification"].(map[string]any); !ok {
		t.Errorf("one special row must be an object: %v", lb["specialOpeningHoursSpecification"])
	}
}

func TestOrgNode_NoRepeatedContactPhone(t *testing.T) {
	v := multiPage("locale")
	points, _ := orgOf(t, v)["contactPoint"].([]any)
	seen := map[any]bool{}
	for _, p := range points {
		tel := p.(map[string]any)["telephone"]
		if seen[tel] {
			t.Errorf("telephone %v appears twice: %v", tel, points)
		}
		seen[tel] = true
	}
}

func TestOrgNode_LocaleVATOnlyWithAnAddressSetting(t *testing.T) {
	v := multiPage("")
	v.Site.Org.VATID = "V-SITE"
	if got := orgOf(t, v)["vatID"]; got != "V-SITE" {
		t.Errorf("default setting: vatID = %v, want the site value", got)
	}
	v = multiPage("locale")
	v.Site.Org.VATID = "V-SITE"
	if got := orgOf(t, v)["vatID"]; got != "V-XX" {
		t.Errorf("locale setting: vatID = %v, want the locale value", got)
	}
}

func TestLocalBusiness_GeoKeepsHandTypedNumbers(t *testing.T) {
	for _, c := range []struct {
		lat, lng string
		want     [2]float64
	}{{"+51.5", ".5", [2]float64{51.5, 0.5}}, {"5.", "1e1", [2]float64{5, 10}}} {
		v := businessPage(&BusinessView{ID: "xx", Address: Address{City: "Sample City"}, Lat: c.lat, Lng: c.lng})
		geo, _ := graphNodes(t, v)[1]["geo"].(map[string]any)
		if geo["latitude"] != c.want[0] || geo["longitude"] != c.want[1] {
			t.Errorf("%s,%s: geo = %v, want %v", c.lat, c.lng, geo, c.want)
		}
	}
}

// With an address setting the effective phone is the locale's, but the site
// phone still prints as a point when no locale point carries it.
func TestOrgNode_SitePhonePointWithAddressSetting(t *testing.T) {
	for _, mode := range []string{"locale", "locale_or_site"} {
		points, _ := orgOf(t, multiPage(mode))["contactPoint"].([]any)
		var tels []any
		for _, p := range points {
			tels = append(tels, p.(map[string]any)["telephone"])
		}
		if want := []any{"xx-phone", "zz-phone", "site-phone"}; !reflect.DeepEqual(tels, want) {
			t.Errorf("%s: contact point phones = %v, want %v", mode, tels, want)
		}
	}
}

// extendedDetails is a fully filled BusinessDetails with neutral sample data.
func extendedDetails() BusinessDetails {
	return BusinessDetails{
		Naics: "541511", Isic: "6201", Duns: "123456789", Lei: "ABCDEFGHIJ0123456789", Gln: "1234567890123",
		Founders:    []PersonView{{Name: "Alex Sample", URL: "https://example.test/alex"}, {}},
		ParentOrg:   PersonView{Name: "Parent Co", URL: "https://parent.example.test"},
		Brands:      []string{"Brand A"},
		Memberships: []PersonView{{Name: "Guild"}},
		KnowsAbout:  []string{"Topic"}, Awards: []string{"Award"},
		PaymentMethods: []string{"Cash", "Visa"},
		BookingURL:     "https://example.test/book", OrderURL: "https://example.test/order",
		Services: []ServiceView{{Name: "Repair", Description: "Fix", URL: "https://example.test/repair", Price: "12.5"}, {Description: "nameless"}},
	}
}

func TestOrgNode_ExtendedDetails(t *testing.T) {
	v := businessPage(nil)
	if got := orgOf(t, v); got["naics"] != nil || got["founder"] != nil || got["hasOfferCatalog"] != nil || got["paymentAccepted"] != nil {
		t.Fatalf("empty details must print nothing: %v", got)
	}
	v.Site.Org.BusinessDetails = extendedDetails()
	v.Site.Org.Currency = "XXD"
	org := orgOf(t, v)
	for k, want := range map[string]any{
		"naics": "541511", "isicV4": "6201", "duns": "123456789", "leiCode": "ABCDEFGHIJ0123456789",
		"globalLocationNumber": "1234567890123",
		"knowsAbout":           []any{"Topic"}, "award": []any{"Award"},
		"founder":            map[string]any{"@type": "Person", "name": "Alex Sample", "url": "https://example.test/alex"},
		"parentOrganization": map[string]any{"@type": "Organization", "name": "Parent Co", "url": "https://parent.example.test"},
		"brand":              map[string]any{"@type": "Brand", "name": "Brand A"},
		"memberOf":           map[string]any{"@type": "Organization", "name": "Guild"},
	} {
		if !reflect.DeepEqual(org[k], want) {
			t.Errorf("%s = %v, want %v", k, org[k], want)
		}
	}
	if _, ok := org["paymentAccepted"]; ok {
		t.Error("paymentAccepted is a LocalBusiness property, not an Organization one")
	}
	cat, _ := org["hasOfferCatalog"].(map[string]any)
	offers, _ := cat["itemListElement"].([]any)
	if len(offers) != 1 {
		t.Fatalf("offers = %v", cat)
	}
	offer := offers[0].(map[string]any)
	if offer["price"] != 12.5 || offer["priceCurrency"] != "XXD" || offer["itemOffered"].(map[string]any)["name"] != "Repair" {
		t.Errorf("offer = %v", offer)
	}
	acts, _ := org["potentialAction"].([]any)
	if len(acts) != 2 || acts[0].(map[string]any)["@type"] != "ReserveAction" || acts[1].(map[string]any)["@type"] != "OrderAction" {
		t.Errorf("potentialAction = %v", org["potentialAction"])
	}
	if _, ok := org["@id"]; !ok || org["parentOrganization"].(map[string]any)["@id"] != nil {
		t.Errorf("parent organisation must be external, without @id: %v", org["parentOrganization"])
	}
}

func TestLocalBusinessNode_ExtendedDetails(t *testing.T) {
	yes, no := true, false
	empty := graphNodes(t, businessPage(&BusinessView{ID: "xx"}))[1]
	for _, k := range []string{"naics", "founder", "brand", "hasOfferCatalog", "potentialAction", "paymentAccepted", "acceptsReservations", "hasMenu", "publicAccess", "isAccessibleForFree", "amenityFeature"} {
		if _, ok := empty[k]; ok {
			t.Errorf("%s printed for an empty business", k)
		}
	}
	b := &BusinessView{
		ID: "xx", Type: "Restaurant", Lat: "1.5", Lng: "2", ServiceRadiusKm: "10", AreaServed: []string{"Region"},
		BusinessDetails: extendedDetails(), Currency: "XXD", MenuURL: "https://example.test/menu",
		AcceptsReservations: &no, PublicAccess: &yes, FreeEntry: &no,
		Amenities: []AmenityView{{Name: "Wifi", Value: true}, {Name: "Parking", Value: false}},
	}
	lb := graphNodes(t, businessPage(b))[1]
	for k, want := range map[string]any{
		"naics": "541511", "isicV4": "6201", "paymentAccepted": "Cash, Visa", "hasMenu": "https://example.test/menu",
		"acceptsReservations": false, "publicAccess": true, "isAccessibleForFree": false,
		"parentOrganization": map[string]any{"@id": "https://example.test#organization"},
	} {
		if !reflect.DeepEqual(lb[k], want) {
			t.Errorf("%s = %v, want %v", k, lb[k], want)
		}
	}
	feats, _ := lb["amenityFeature"].([]any)
	if len(feats) != 2 || feats[1].(map[string]any)["value"] != false {
		t.Errorf("amenityFeature = %v", lb["amenityFeature"])
	}
	served, _ := lb["areaServed"].([]any)
	if len(served) != 2 || served[0] != "Region" {
		t.Fatalf("areaServed = %v", lb["areaServed"])
	}
	circle := served[1].(map[string]any)
	if circle["@type"] != "GeoCircle" || circle["geoRadius"] != float64(10000) ||
		!reflect.DeepEqual(circle["geoMidpoint"], map[string]any{"@type": "GeoCoordinates", "latitude": 1.5, "longitude": float64(2)}) {
		t.Errorf("circle = %v", circle)
	}
	b.AreaServed, b.CountryName = nil, ""
	if c, _ := graphNodes(t, businessPage(b))[1]["areaServed"].(map[string]any); c["@type"] != "GeoCircle" {
		t.Errorf("lone circle must be an object: %v", c)
	}
	b.Lat = ""
	if _, ok := graphNodes(t, businessPage(b))[1]["areaServed"]; ok {
		t.Error("radius without coordinates must print nothing")
	}
}

// The LocalBusiness prices its services in ServicesCurrency, not in the
// locale's own currency.
func TestLocalBusinessOffersUseServicesCurrency(t *testing.T) {
	b := &BusinessView{ID: "xx", Currency: "EUR", ServicesCurrency: "AUD", BusinessDetails: extendedDetails()}
	lb := graphNodes(t, businessPage(b))[1]
	cat, _ := lb["hasOfferCatalog"].(map[string]any)
	offers, _ := cat["itemListElement"].([]any)
	if len(offers) != 1 || offers[0].(map[string]any)["priceCurrency"] != "AUD" {
		t.Errorf("offers = %v, want priceCurrency AUD", cat)
	}
}

// acceptsReservations and hasMenu are FoodEstablishment properties: a Dentist
// prints neither.
func TestLocalBusinessFoodOnlyProperties(t *testing.T) {
	yes := true
	for typ, want := range map[string]bool{"Restaurant": true, "BarOrPub": true, "Bakery": true, "CafeOrCoffeeShop": true,
		"Winery": true, "Brewery": true, "Distillery": true, "IceCreamShop": true, "FastFoodRestaurant": true, "Dentist": false, "": false} {
		b := &BusinessView{ID: "xx", Type: typ, AcceptsReservations: &yes, MenuURL: "https://example.test/menu"}
		lb := graphNodes(t, businessPage(b))[1]
		_, res := lb["acceptsReservations"]
		_, menu := lb["hasMenu"]
		if res != want || menu != want {
			t.Errorf("type %q: acceptsReservations=%v hasMenu=%v, want %v", typ, res, menu, want)
		}
	}
}

// Place types keep their address, hours and map but drop the keys schema.org
// defines for businesses only; medical types are businesses and keep them.
func TestLocalBusinessPlaceTypesSkipBusinessOnlyKeys(t *testing.T) {
	for typ, place := range map[string]bool{
		"Museum": true, "PlaceOfWorship": true, "Church": true, "CatholicChurch": true, "Mosque": true, "Park": true,
		"MedicalClinic": false, "Physiotherapy": false,
	} {
		b := &BusinessView{
			ID: "xx", Type: typ, PriceRange: "$$", Currency: "EUR", PaymentMethods: []string{"Cash"},
			Address:      Address{Street: "Example Street 1", City: "Sample City"},
			OpeningHours: []HoursView{{Days: []string{"Monday"}, Opens: "09:00", Closes: "17:00"}},
			Lat:          "-12.5", Lng: "33.25",
		}
		lb := graphNodes(t, businessPage(b))[1]
		if lb["@type"] != typ {
			t.Errorf("%s: @type = %v", typ, lb["@type"])
		}
		for _, k := range []string{"address", "openingHoursSpecification", "geo"} {
			if _, ok := lb[k]; !ok {
				t.Errorf("%s: %s missing", typ, k)
			}
		}
		for _, k := range []string{"priceRange", "currenciesAccepted", "paymentAccepted"} {
			if _, ok := lb[k]; ok == place {
				t.Errorf("%s: %s present = %v, want %v", typ, k, ok, !place)
			}
		}
	}
}

func TestOrgNodeType(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  *seo.Settings
		want string
	}{
		{"chosen", &seo.Settings{OrgType: "MusicGroup"}, "MusicGroup"},
		{"empty", &seo.Settings{}, "Organization"},
		{"unknown", &seo.Settings{OrgType: "Band"}, "Organization"},
		{"nil settings", nil, "Organization"},
	} {
		v := businessPage(nil)
		v.SEO = tc.set
		if got := graphNodes(t, v)[0]["@type"]; got != tc.want {
			t.Errorf("%s: @type = %v, want %s", tc.name, got, tc.want)
		}
	}
}

func TestSiteGraph_WebSiteAlternateName(t *testing.T) {
	v := businessPage(nil)
	if site := graphNodes(t, v)[1]; site["@type"] != "WebSite" || site["alternateName"] != nil {
		t.Fatalf("without an alternate name the WebSite node has none: %v", site)
	}
	v.Site.Org.AlternateName = "Acme CMS"
	if site := graphNodes(t, v)[1]; site["alternateName"] != "Acme CMS" {
		t.Errorf("WebSite alternateName = %v, want Acme CMS", site["alternateName"])
	}
}
