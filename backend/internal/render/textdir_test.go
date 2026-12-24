package render

import "testing"

func TestTextDir(t *testing.T) {
	for lang, want := range map[string]string{
		"ar": "rtl", "ar-EG": "rtl", "he_IL": "rtl", "fa": "rtl", "ur": "rtl", "ckb": "rtl", "az-Arab": "rtl",
		"en": "", "de-DE": "", "az": "", "ja": "", "": "", "not a tag": "",
	} {
		if got := textDir(lang); got != want {
			t.Errorf("%q: %q, want %q", lang, got, want)
		}
	}
}
