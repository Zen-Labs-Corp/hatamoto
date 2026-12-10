package sdk

import (
	"strconv"
	"testing"
)

func sectionsManifest(sdk string, paths, prefixes []string, types ...string) Manifest {
	return Manifest{
		Name: "pager", Version: "0.1.0", SDK: sdk,
		PagePaths: paths, PagePathPrefixes: prefixes,
		RenderPage: &PageOptions{Sections: types},
	}
}

func TestPageSectionsValid(t *testing.T) {
	var eight []string
	for i := range MaxPageSections {
		eight = append(eight, "t"+strconv.Itoa(i))
	}
	for _, types := range [][]string{{"text"}, eight} {
		if err := sectionsManifest("^0.32", []string{"/x"}, nil, types...).Validate(); err != nil {
			t.Errorf("Validate(%d types) = %v", len(types), err)
		}
	}
}

func TestPageSectionsTooMany(t *testing.T) {
	var nine []string
	for i := range MaxPageSections + 1 {
		nine = append(nine, "t"+strconv.Itoa(i))
	}
	if err := sectionsManifest("^0.32", []string{"/x"}, nil, nine...).Validate(); err == nil {
		t.Error("nine types accepted")
	}
}

func TestPageSectionsEmptyType(t *testing.T) {
	if err := sectionsManifest("^0.32", []string{"/x"}, nil, "text", "").Validate(); err == nil {
		t.Error("empty type accepted")
	}
}

func TestPageSectionsDuplicate(t *testing.T) {
	if err := sectionsManifest("^0.32", []string{"/x"}, nil, "text", "text").Validate(); err == nil {
		t.Error("duplicate type accepted")
	}
}

func TestPageSectionsPathScopeOptional(t *testing.T) {
	if err := sectionsManifest("^0.32", nil, nil, "text").Validate(); err != nil {
		t.Errorf("sections alone refused: %v", err)
	}
	if err := sectionsManifest("^0.31", nil, nil, "text").Validate(); err == nil {
		t.Error("sections alone admitted SDK 0.31")
	}
	if err := sectionsManifest("^0.32", nil, []string{"/docs/"}, "text").Validate(); err != nil {
		t.Errorf("prefixes alone refused: %v", err)
	}
}

func TestPageSectionsSDKRange(t *testing.T) {
	for _, tc := range []struct {
		sdk string
		ok  bool
	}{{"^0.31", false}, {">=0.5 <1", false}, {"^0.32", true}} {
		err := sectionsManifest(tc.sdk, []string{"/x"}, nil, "text").Validate()
		if (err == nil) != tc.ok {
			t.Errorf("sdk %q: Validate() = %v, want ok=%v", tc.sdk, err, tc.ok)
		}
	}
}

func TestPageSectionsAccessor(t *testing.T) {
	if got := (Manifest{}).PageSections(); got != nil {
		t.Errorf("PageSections() = %v, want nil", got)
	}
	if got := sectionsManifest("^0.32", nil, nil, "text").PageSections(); len(got) != 1 || got[0] != "text" {
		t.Errorf("PageSections() = %v", got)
	}
}
