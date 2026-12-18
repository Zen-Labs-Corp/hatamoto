package kit

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"hatamoto.dev/core/internal/firstboot"
	"hatamoto.dev/core/internal/jsonx"
)

// TestCurrentStarterDocIsPinned fails when the first-boot home page changes.
// Installs that booted on the old wording still store it, and a kit (or a
// WordPress import) only replaces an untouched starter home.
func TestCurrentStarterDocIsPinned(t *testing.T) {
	raw, err := jsonx.Marshal(firstboot.HomeDoc("Pinned Site"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	got := hex.EncodeToString(sum[:])
	const want = "71162c1bd00321d1e9da98c4e8741af6b809a07f04e8f57b96ad377ad63ac740"
	if got != want {
		t.Fatalf("firstboot.HomeDoc changed (sha256 %s). Before updating this pin, add the PREVIOUS version of the doc "+
			"to homeDocs in firstboot/home.go, so a kit or an import still replaces the unedited starter home of installs that booted on it.", got)
	}
}
