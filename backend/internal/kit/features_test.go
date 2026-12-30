package kit

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

func TestKnownFeaturesPinned(t *testing.T) {
	want := []string{"comment.identity", "comment.policy", "comment.rank", "comment.signin", "content.access", "forms.autocomplete", "forms.prefill", "kit.forms", "kit.page-doc", "kit.plugin-settings", "kit.theme-settings", "media.access", "media.private", "plugin.entity-write", "plugin.page-sections", "plugin.suggest-edits", "schema.feed", "site.age-confirm"}
	if !slices.Equal(KnownFeatures, want) {
		t.Fatalf("KnownFeatures = %v, want %v", KnownFeatures, want)
	}
}

func TestSuggestEditsFeaturePresent(t *testing.T) {
	if !slices.Contains(Features(), "plugin.suggest-edits") {
		t.Fatalf("Features() = %v, want plugin.suggest-edits", Features())
	}
}

func TestFeaturesSubsetOfKnown(t *testing.T) {
	for _, f := range Features() {
		if !slices.Contains(KnownFeatures, f) {
			t.Errorf("feature %q is not a known feature", f)
		}
	}
}

func TestMissing(t *testing.T) {
	if got := Missing([]string{"example.missing"}); !slices.Equal(got, []string{"example.missing"}) {
		t.Fatalf("Missing = %v", got)
	}
	if got := Missing(nil); len(got) != 0 {
		t.Fatalf("Missing(nil) = %v", got)
	}
}

func TestFeaturesReportCommentPolicy(t *testing.T) {
	if !slices.Contains(Features(), "comment.policy") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"comment.policy"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeaturesReportFormsPrefill(t *testing.T) {
	if !slices.Contains(Features(), "forms.prefill") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"forms.prefill"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeaturesReportFormsAutocomplete(t *testing.T) {
	if !slices.Contains(Features(), "forms.autocomplete") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"forms.autocomplete"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeaturesReportKitForms(t *testing.T) {
	if !slices.Contains(Features(), "kit.forms") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"kit.forms"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeaturesReportPluginEntityWrite(t *testing.T) {
	if !slices.Contains(Features(), "plugin.entity-write") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"plugin.entity-write"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeaturesReportSchemaFeed(t *testing.T) {
	if !slices.Contains(Features(), "schema.feed") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"schema.feed"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeaturesReportCommentRank(t *testing.T) {
	if !slices.Contains(Features(), "comment.rank") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"comment.rank"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeaturesHasCommentSignIn(t *testing.T) {
	if !slices.Contains(Features(), "comment.signin") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"comment.signin"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeaturesReportCommentIdentity(t *testing.T) {
	if !slices.Contains(Features(), "comment.identity") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"comment.identity"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeatureContentAccess(t *testing.T) {
	if !slices.Contains(Features(), "content.access") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"content.access"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

// The docs name the features, not how many there are: a count goes stale the
// moment a feature is added.
func TestKitsDocStatesNoFeatureCount(t *testing.T) {
	doc, err := os.ReadFile("../../../docs/KITS.md")
	if err != nil {
		t.Fatal(err)
	}
	if m := regexp.MustCompile(`(?i)has all (\w+)\.`).FindSubmatch(doc); m != nil && string(m[1]) != "of" {
		t.Errorf("docs/KITS.md states a feature count (%q)", m[0])
	}
}

func TestFeaturesReportPluginPageSections(t *testing.T) {
	if !slices.Contains(Features(), "plugin.page-sections") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"plugin.page-sections"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeaturesReportMediaAccess(t *testing.T) {
	if !slices.Contains(Features(), "media.access") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"media.access"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeaturesReportMediaPrivate(t *testing.T) {
	if !slices.Contains(Features(), "media.private") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"media.private"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeaturesReportSiteAgeConfirm(t *testing.T) {
	if !slices.Contains(Features(), "site.age-confirm") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"site.age-confirm"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeatureKitPluginSettings(t *testing.T) {
	if !slices.Contains(Features(), "kit.plugin-settings") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"kit.plugin-settings"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeatureKitThemeSettings(t *testing.T) {
	if !slices.Contains(Features(), "kit.theme-settings") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"kit.theme-settings"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

func TestFeatureKitPageDoc(t *testing.T) {
	if !slices.Contains(Features(), "kit.page-doc") {
		t.Fatalf("Features = %v", Features())
	}
	if got := Missing([]string{"kit.page-doc"}); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}
