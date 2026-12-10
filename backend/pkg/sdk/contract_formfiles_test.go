package sdk

import (
	jsonv2 "encoding/json/v2"
	"slices"
	"testing"
)

func jsonKeys(t *testing.T, v any) []string {
	t.Helper()
	b, err := jsonv2.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := jsonv2.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// TestContractFormFilesNames pins the names, limits and JSON keys of the
// forms.file_link contract.
func TestContractFormFilesNames(t *testing.T) {
	if PermFormsFilesLink != "forms.files.link" || FnFormsFileLink != "forms.file_link" {
		t.Errorf("names = %q, %q", PermFormsFilesLink, FnFormsFileLink)
	}
	if MinFormFileLinkTTL != 60 || MaxFormFileLinkTTL != 604800 {
		t.Errorf("ttl limits = %d, %d", MinFormFileLinkTTL, MaxFormFileLinkTTL)
	}
	if !ValidPermission(PermFormsFilesLink) {
		t.Error("forms.files.link is not a valid permission")
	}
	if got := jsonKeys(t, FormsFileLinkArgs{}); !slices.Equal(got, []string{"field", "submission_id", "ttl_s"}) {
		t.Errorf("args keys = %v", got)
	}
	if got := jsonKeys(t, FormsFileLink{}); !slices.Equal(got, []string{"expires_at", "url"}) {
		t.Errorf("result keys = %v", got)
	}
}
