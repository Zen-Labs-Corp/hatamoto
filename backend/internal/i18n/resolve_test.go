package i18n

import (
	"math"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestNewCatalogRefuses(t *testing.T) {
	cases := map[string]Entry{
		"bad id":          {ID: "Core", Text: "x"},
		"html":            {ID: "core.a", Text: "a<b"},
		"unknown form":    {ID: "core.a", Text: "{n} a", Plural: map[string]string{"several": "{n} as"}},
		"unknown holder":  {ID: "core.a", Text: "{n} a", Plural: map[string]string{"one": "{x} a"}},
		"empty text":      {ID: "core.a"},
		"bad plural text": {ID: "core.a", Text: "{n} a", Plural: map[string]string{"one": "a&b"}},
	}
	for name, e := range cases {
		if _, err := NewCatalog(e); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := NewCatalog(Entry{ID: "core.a", Text: "a"}, Entry{ID: "core.a", Text: "b"}); err == nil {
		t.Error("duplicate accepted")
	}
}

func TestCatalogAccessors(t *testing.T) {
	plural := map[string]string{"one": "{n} comment"}
	c := MustCatalog(
		Entry{ID: "core.b", Text: "B"},
		Entry{ID: "core.a", Text: "{n} comments", Plural: plural},
	)
	if got := c.IDs(); !slices.Equal(got, []string{"core.a", "core.b"}) || c.Len() != 2 {
		t.Errorf("IDs = %v, Len = %d", got, c.Len())
	}
	plural["one"] = "changed"
	if e, _ := c.Lookup("core.a"); e.Plural["one"] != "{n} comment" {
		t.Error("catalog shares the caller's plural map")
	}
	if _, ok := c.Lookup("core.zz"); ok {
		t.Error("unknown id found")
	}
	var nilCat *Catalog
	if _, ok := nilCat.Lookup("core.a"); ok || nilCat.IDs() != nil || nilCat.Len() != 0 {
		t.Error("nil catalog not empty")
	}
}

func TestKeyRoundTrip(t *testing.T) {
	for _, form := range []string{"other", "one", "few"} {
		id, f := SplitKey(Key("core.a.b", form))
		if id != "core.a.b" || f != form {
			t.Errorf("round trip %q -> %q %q", form, id, f)
		}
	}
	if Key("core.a", "") != "core.a" {
		t.Error("empty form is other")
	}
}

func TestCheckOverride(t *testing.T) {
	c := MustCatalog(
		Entry{ID: "core.x", Text: "Hello"},
		Entry{ID: "core.form.required", Text: "{label} is required"},
		Entry{ID: "core.count", Text: "{n} items", Plural: map[string]string{"one": "{n} item"}},
	)
	cases := []struct {
		key, text string
		ok        bool
	}{
		{"core.unknown", "[fr] {label}", false},
		{"core.x:few", "[fr] {label}", false},
		{"core.form.required", "[fr] required", false},
		{"core.form.required", "[fr] {label} {other}", false},
		{"core.x", "a&b", false},
		{"core.count:several", "[fr] {label}", false},
		{"core.form.required", "[fr] {label} is required", true},
		{"core.count:few", "[fr] few items", true},
		{"core.count", "[fr] items", false},
		{"core.count:one", "[fr] {n} item", true},
		{"core.count:other", "[fr] {n} items", false},
		{"core.x:other", "[fr] {label}", false},
		{"core.count", "[fr] {n} items", true},
	}
	for _, tc := range cases {
		if err := c.CheckOverride(tc.key, tc.text); (err == nil) != tc.ok {
			t.Errorf("CheckOverride(%q,%q) = %v, want ok=%v", tc.key, tc.text, err, tc.ok)
		}
	}
}

func testResolver(ov Overrides) *Resolver {
	cat := MustCatalog(
		Entry{ID: "core.consent.accept", Text: "Accept all"},
		Entry{ID: "core.form.required", Text: "{label} is required"},
		Entry{ID: "core.gallery.image_of", Text: "Image {n} of {m}"},
		Entry{ID: "core.comment.count", Text: "{n} comments", Plural: map[string]string{"one": "{n} comment"}},
	)
	return NewResolver(cat, ov)
}

func TestResolverOrder(t *testing.T) {
	id := "core.consent.accept"
	both := testResolver(Overrides{"fr-CA": {id: "[fr-CA] Accept"}, "fr": {id: "[fr] Accept"}})
	if got := both.For("fr-CA").T(id); got != "[fr-CA] Accept" {
		t.Errorf("exact: %q", got)
	}
	if got := both.For("fr").T(id); got != "[fr] Accept" {
		t.Errorf("base: %q", got)
	}
	baseOnly := testResolver(Overrides{"fr": {id: "[fr] Accept"}})
	if got := baseOnly.For("fr-CA").T(id); got != "[fr] Accept" {
		t.Errorf("fr-CA falls to fr: %q", got)
	}
	if got := baseOnly.For("pl").T(id); got != "Accept all" {
		t.Errorf("english: %q", got)
	}
	other := testResolver(Overrides{"fr-CA": {"core.form.required": "[fr-CA] {label}!"}, "fr": {id: "[fr] Accept"}})
	if got := other.For("fr-CA").T(id); got != "[fr] Accept" {
		t.Errorf("per id fall through: %q", got)
	}
	if got := other.For("fr-CA").T("core.nope.id"); got != "core.nope.id" {
		t.Errorf("unknown id: %q", got)
	}
	norm := testResolver(Overrides{"FR_ca": {id: "[fr-CA] Accept"}})
	if got := norm.For("fr-CA").T(id); got != "[fr-CA] Accept" {
		t.Errorf("normalized key: %q", got)
	}
	if got := norm.For("fr_CA").Locale(); got != "fr_CA" {
		t.Errorf("Locale = %q", got)
	}
	var zero Localizer
	if got := zero.T(id); got != id {
		t.Errorf("zero localizer: %q", got)
	}
}

func TestResolverBaseFallbackSameScriptOnly(t *testing.T) {
	id := "core.consent.accept"
	cases := []struct{ locale, base, want string }{
		{"fr-CA", "fr", "[fr] Accept"},
		{"zh-Hant-TW", "zh", "Accept all"},
		{"zh-TW", "zh", "Accept all"},
		{"zh-CN", "zh", "[zh] Accept"},
		{"sr-Latn", "sr", "Accept all"},
		{"az-Arab", "az", "Accept all"},
	}
	for _, tc := range cases {
		r := testResolver(Overrides{tc.base: {id: "[" + tc.base + "] Accept"}})
		if got := r.For(tc.locale).T(id); got != tc.want {
			t.Errorf("%s with only %s: %q, want %q", tc.locale, tc.base, got, tc.want)
		}
	}
}

func TestResolverCanonicalKeyWins(t *testing.T) {
	id := "core.consent.accept"
	for i := 0; i < 50; i++ { // map order is random: a missing two-pass fails with p~1-2^-50
		r := testResolver(Overrides{"fr_FR": {id: "[raw]"}, "fr-FR": {id: "[canonical]"}})
		if got := r.For("fr-FR").T(id); got != "[canonical]" {
			t.Fatalf("run %d: got %q", i, got)
		}
	}
}

func TestResolverDropsInvalidOverrides(t *testing.T) {
	r := testResolver(Overrides{"fr": {
		"core.consent.accept": "a<b",
		"core.unknown.id":     "[fr] {label}",
		"core.form.required":  "[fr] {other}",
	}, "!!": {"core.consent.accept": "[x]"}})
	l := r.For("fr")
	if got := l.T("core.consent.accept"); got != "Accept all" {
		t.Errorf("html: %q", got)
	}
	if got := l.T("core.form.required", A("label", "Name")); got != "Name is required" {
		t.Errorf("placeholder: %q", got)
	}
	if got := l.T("core.unknown.id"); got != "core.unknown.id" {
		t.Errorf("unknown: %q", got)
	}
}

func TestResolverDoesNotAliasCallerMaps(t *testing.T) {
	m := map[string]string{"core.consent.accept": "[fr] Accept"}
	r := testResolver(Overrides{"fr": m})
	m["core.consent.accept"] = "[fr] changed"
	if got := r.For("fr").T("core.consent.accept"); got != "[fr] Accept" {
		t.Errorf("got %q", got)
	}
}

func TestLocalizerNamedArgs(t *testing.T) {
	l := testResolver(nil).For("en")
	if got := l.T("core.form.required", A("label", "Name")); got != "Name is required" {
		t.Errorf("got %q", got)
	}
	if got := l.T("core.gallery.image_of", N(2), A("m", "9")); got != "Image 2 of 9" {
		t.Errorf("got %q", got)
	}
}

func TestLocalizerPluralBaseLanguage(t *testing.T) {
	id := "core.comment.count"
	r := testResolver(Overrides{
		"fr":    {id: "[fr] other {n}", Key(id, "one"): "[fr] one {n}"},
		"fr-CA": {Key(id, "one"): "[fr-CA] one {n}"},
	})
	l := r.For("fr-CA")
	if got := l.Plural(id, 1); got != "[fr-CA] one 1" {
		t.Errorf("exact category: %q", got)
	}
	if got := l.Plural(id, 5); got != "[fr] other 5" {
		t.Errorf("base other: %q", got)
	}
	baseOnly := testResolver(Overrides{"fr": {Key(id, "one"): "[fr] one {n}", id: "[fr] other {n}"}})
	if got := baseOnly.For("fr-CA").Plural(id, 0); got != "[fr] one 0" {
		t.Errorf("base category: %q", got)
	}
}

func TestAbsIntMinInt(t *testing.T) {
	if got := absInt(math.MinInt); got != math.MaxInt {
		t.Errorf("absInt(MinInt) = %d", got)
	}
	if got := absInt(-3); got != 3 {
		t.Errorf("absInt(-3) = %d", got)
	}
	if got := PluralForm("pl", math.MinInt); got == "" {
		t.Error("empty form")
	}
}

func TestLocalizerPlural(t *testing.T) {
	id := "core.comment.count"
	ar := testResolver(Overrides{"ar": {
		Key(id, "few"): "[ar] few {n}", id: "[ar] other {n}",
	}})
	l := ar.For("ar")
	if got := l.Plural(id, 3); got != "[ar] few 3" {
		t.Errorf("few: %q", got)
	}
	if got := l.Plural(id, 100); got != "[ar] other 100" {
		t.Errorf("other: %q", got)
	}
	if got := l.Plural(id, 1); got != "[ar] other 1" {
		t.Errorf("one falls to other: %q", got)
	}
	pl := testResolver(Overrides{"pl": {
		id: "[pl] other {n}", Key(id, "one"): "[pl] one {n}",
		Key(id, "few"): "[pl] few {n}", Key(id, "many"): "[pl] many {n}",
	}}).For("pl")
	for _, tc := range []struct {
		n    int
		want string
	}{{1, "[pl] one 1"}, {2, "[pl] few 2"}, {5, "[pl] many 5"}, {22, "[pl] few 22"}} {
		if got := pl.Plural(id, tc.n); got != tc.want {
			t.Errorf("pl %d: %q, want %q", tc.n, got, tc.want)
		}
	}
	// English fallback uses English rules, not the locale's: fr treats 0 as
	// "one" ("0 comment"), English as "other".
	fr := testResolver(Overrides{"fr": {"core.consent.accept": "[fr] Accept"}}).For("fr")
	if got := fr.Plural(id, 0); got != "0 comments" {
		t.Errorf("english rules on fallback: %q", got)
	}
	if got := fr.Plural(id, 1); got != "1 comment" {
		t.Errorf("english one: %q", got)
	}
	if got := fr.Plural(id, math.MinInt); !strings.HasSuffix(got, " comments") {
		t.Errorf("MinInt: %q", got)
	}
	if got := pl.Plural("core.nope.id", 5); got != "core.nope.id" {
		t.Errorf("unknown: %q", got)
	}
}

func TestEnglishFastPathAllocs(t *testing.T) {
	r := testResolver(nil)
	for _, loc := range []string{"en", "fr"} {
		if a := testing.AllocsPerRun(100, func() { l := r.For(loc); _ = l.T("core.consent.accept") }); a != 0 {
			t.Errorf("For(%q).T allocs = %v", loc, a)
		}
	}
}

func TestLeafDeps(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, dep := range strings.Fields(string(out)) {
		if !strings.Contains(dep, "hatamoto.dev/core/internal/") {
			continue
		}
		if !strings.HasSuffix(dep, "/internal/i18n") && !strings.HasSuffix(dep, "/internal/themestrings") && !strings.HasSuffix(dep, "/internal/jsonx") {
			t.Errorf("i18n imports internal package %s", dep)
		}
	}
}

func TestResolverDuplicateKeysDeterministic(t *testing.T) {
	id := "core.consent.accept"
	for i := 0; i < 50; i++ { // map order is random: unsorted iteration fails with p~1-2^-50
		r := testResolver(Overrides{"FR_fr": {id: "a"}, "fr_FR": {id: "b"}})
		if got := r.For("fr-FR").T(id); got != "b" {
			t.Fatalf("run %d: got %q", i, got)
		}
	}
}

func TestHasOverridesAndIsZero(t *testing.T) {
	id := "core.consent.accept"
	var nilRes *Resolver
	if nilRes.HasOverrides() || testResolver(nil).HasOverrides() {
		t.Error("empty resolver reports overrides")
	}
	if testResolver(Overrides{"fr": {"core.zz": "x"}, "x y": {id: "x"}}).HasOverrides() {
		t.Error("invalid overrides counted")
	}
	r := testResolver(Overrides{"fr": {id: "[fr] Accept"}})
	if !r.HasOverrides() {
		t.Error("valid override not counted")
	}
	if !(Localizer{}).IsZero() || r.For("en").IsZero() {
		t.Error("IsZero wrong")
	}
}

func TestLocalizerOverride(t *testing.T) {
	const id = "core.form.required"
	r := testResolver(Overrides{"fr": {id: "[fr] {label} needed"}})
	for _, tc := range []struct {
		name, locale, id, want string
		ok                     bool
	}{
		{"exact", "fr", id, "[fr] {label} needed", true},
		{"base language", "fr-CA", id, "[fr] {label} needed", true},
		{"english", "en", id, "", false},
		{"unknown id", "fr", "core.nope", "", false},
	} {
		got, ok := r.For(tc.locale).Override(tc.id)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: Override = (%q, %v), want (%q, %v)", tc.name, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := (Localizer{}).Override(id); ok {
		t.Error("zero Localizer reported an override")
	}
	en, zero := r.For("en"), Localizer{}
	if n := testing.AllocsPerRun(100, func() { en.Override(id) }); n != 0 {
		t.Errorf("english Override allocs = %v", n)
	}
	if n := testing.AllocsPerRun(100, func() { zero.Override(id) }); n != 0 {
		t.Errorf("zero Override allocs = %v", n)
	}
}

func TestEnglishHelpers(t *testing.T) {
	en := English()
	if en.IsZero() || en.HasOverrides() {
		t.Fatal("English must be a plain non-zero localizer")
	}
	e, _ := Public().Lookup("core.form.required")
	if got := en.T("core.form.required"); got != e.Text {
		t.Errorf("English().T = %q, want %q", got, e.Text)
	}
	if l := (Localizer{}).OrEnglish(); l.IsZero() {
		t.Error("OrEnglish of zero is zero")
	}
	r := testResolver(Overrides{"nl": {"core.form.required": "[nl] {label}"}, "fr": {"core.form.required": "[fr] {label}"}})
	if l := r.For("nl"); l.OrEnglish().Locale() != "nl" || !l.HasOverrides() {
		t.Error("nl: OrEnglish must keep l, HasOverrides true")
	}
	if r.For("es-MX").HasOverrides() {
		t.Error("es-MX has no overrides")
	}
	if !r.For("fr-FR").HasOverrides() {
		t.Error("fr-FR must see the fr base layer")
	}
	if a := testing.AllocsPerRun(100, func() { _ = Localizer{}.OrEnglish() }); a != 0 {
		t.Errorf("OrEnglish allocs = %v", a)
	}
}
