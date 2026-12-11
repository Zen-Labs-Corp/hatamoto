package sdk

import (
	jsonv2 "encoding/json/v2"
	"slices"
	"testing"
)

// TestContractPagePathFallback pins the page_path_fallback surface (SDK 0.32).
func TestContractPagePathFallback(t *testing.T) {
	var m Manifest
	if err := jsonv2.Unmarshal([]byte(`{"page_path_fallback":true}`), &m); err != nil {
		t.Fatal(err)
	}
	if !m.PagePathFallback {
		t.Error("page_path_fallback not decoded")
	}
	b, err := jsonv2.Marshal(PageContext{BasePath: "/item/", PathFound: true, Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := jsonv2.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"base_path", "path_found", "title"} {
		if _, ok := got[k]; !ok {
			t.Errorf("PageContext lacks key %q: %s", k, b)
		}
	}
	zero, err := jsonv2.Marshal(PageContext{})
	if err != nil {
		t.Fatal(err)
	}
	var z map[string]any
	if err := jsonv2.Unmarshal(zero, &z); err != nil {
		t.Fatal(err)
	}
	for k := range z {
		if slices.Contains([]string{"base_path", "path_found", "title"}, k) {
			t.Errorf("zero PageContext marshals %q: %s", k, zero)
		}
	}
}
