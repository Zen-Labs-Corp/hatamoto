package i18ntest

import (
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

func TestPseudoPackChecksComplete(t *testing.T) {
	cat := i18n.Public()
	for tag, text := range map[string]func(string) string{PseudoTag: Pseudo, MirroredTag: Mirrored} {
		pf := PackFile(cat, i18n.ScopePublic, tag, text)
		b, err := jsonx.Indent(pf)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := i18n.ParsePackFile(b)
		if err != nil {
			t.Fatalf("%s: ParsePackFile: %v", tag, err)
		}
		r := cat.CheckPack(parsed)
		if r.Percent() != 100 || len(r.Missing) != 0 || len(r.Outdated) != 0 || len(r.Extra) != 0 {
			t.Errorf("%s: %d%%, missing %v, outdated %v, extra %v", tag, r.Percent(), r.Missing, r.Outdated, r.Extra)
		}
	}
	if Pseudo("a {n}") == Mirrored("a {n}") {
		t.Error("pseudo and mirrored text are the same")
	}
}

func TestMirroredTagIsRTL(t *testing.T) {
	if !i18n.IsRTL(MirroredTag) || i18n.IsRTL(PseudoTag) {
		t.Fatalf("IsRTL(%s) = %v, IsRTL(%s) = %v", MirroredTag, i18n.IsRTL(MirroredTag), PseudoTag, i18n.IsRTL(PseudoTag))
	}
}

func TestFilesHoldManifestAndCatalog(t *testing.T) {
	pf := PackFile(i18n.Public(), i18n.ScopePublic, PseudoTag, Pseudo)
	files, err := Files(PseudoTag, "1.0.0", i18n.FormatMax, &pf, nil)
	if err != nil || len(files) != 2 || files["language-pack.json"] == nil || files["catalog/public.json"] == nil {
		t.Fatalf("Files = %v, %v", files, err)
	}
}
