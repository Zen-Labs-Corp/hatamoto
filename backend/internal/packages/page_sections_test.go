package packages

import (
	"context"
	"strings"
	"testing"
)

// sectionsPack is a plugin package declaring render_page.sections: ["promo"].
func sectionsPack(sdkRange string) map[string][]byte {
	files := widgetPack("sect", map[string][4]string{"banner": {wSchema, wHTML, "", ""}})
	files[PluginManifest] = []byte(`{"name":"sect","version":"1.0.0","sdk":"` + sdkRange + `","permissions":["builder.island"],"page_paths":["/x"],"render_page":{"sections":["promo"]}}`)
	return files
}

func installSections(t *testing.T, files map[string][]byte) error {
	t.Helper()
	raw, err := PackFiles(files, nil)
	if err != nil {
		return err
	}
	m := &Manager{Options: Options{AllowDev: true}}
	_, err = m.Install(context.Background(), raw, InstallRequest{Source: SourceDev})
	return err
}

func TestInstallRefusesUnshippedPageSection(t *testing.T) {
	err := installSections(t, sectionsPack("^0.32"))
	if err == nil || !strings.Contains(err.Error(), `"promo"`) {
		t.Fatalf("err = %v, want a refusal naming promo", err)
	}
}

func TestInstallPageSectionsSDKRange(t *testing.T) {
	files := sectionsPack("^0.31")
	files["sections/promo.html"] = []byte("<p>x</p>")
	err := installSections(t, files)
	if err == nil || !strings.Contains(err.Error(), "^0.32") {
		t.Fatalf("err = %v, want a refusal naming ^0.32", err)
	}
}

func TestInstallShippedPageSectionPassesRefusal(t *testing.T) {
	files := sectionsPack("^0.32")
	files["sections/promo.html"] = []byte("<p>x</p>")
	if err := installSections(t, files); err != nil && strings.Contains(err.Error(), "render_page") {
		t.Fatalf("a shipped section was refused: %v", err)
	}
}
