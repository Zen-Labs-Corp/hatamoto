package pluginkey

import (
	"testing"

	"github.com/google/uuid"
)

func TestCommenterKeyPinned(t *testing.T) {
	d := New("test-secret")
	id := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	for plugin, want := range map[string]string{
		"plugin-a": "YbImxQ55xbM-bwQrFm5Z61w-K60_HEd-Uhx7ytt7ML0",
		"plugin-b": "EKKbBPWObivTPGQgGnQK2_6PBXbB0lH7CX-NRETUU_8",
	} {
		if got := d.Commenter(plugin, id); got != want {
			t.Errorf("%s: key = %q, want %q", plugin, got, want)
		}
	}
}

func TestCommenterKeyEmpty(t *testing.T) {
	id := uuid.New()
	if d := New(""); d != nil || d.Commenter("p", id) != "" {
		t.Error("an empty secret must derive nothing")
	}
	d := New("s")
	if d.Commenter("", id) != "" || d.Commenter("p", uuid.Nil) != "" {
		t.Error("empty plugin or nil id must derive nothing")
	}
}

func TestAccessSubject(t *testing.T) {
	d := New("test-secret")
	base := d.AccessSubject("members", "plugin-a", "u-1")
	if base == "" || base == "u-1" {
		t.Fatalf("subject = %q", base)
	}
	if again := d.AccessSubject("members", "plugin-a", "u-1"); again != base {
		t.Errorf("same inputs gave %q and %q", base, again)
	}
	for name, got := range map[string]string{
		"other plugin":   d.AccessSubject("members", "plugin-b", "u-1"),
		"other provider": d.AccessSubject("testprovider", "plugin-a", "u-1"),
		"other subject":  d.AccessSubject("members", "plugin-a", "u-2"),
		"other secret":   New("other-secret").AccessSubject("members", "plugin-a", "u-1"),
	} {
		if got == "" || got == base {
			t.Errorf("%s: %q must differ from %q", name, got, base)
		}
	}
}

func TestAccessSubjectEmpty(t *testing.T) {
	var nilDeriver *Deriver
	if nilDeriver.AccessSubject("m", "p", "s") != "" || New("").AccessSubject("m", "p", "s") != "" {
		t.Error("no secret must derive nothing")
	}
	d := New("s")
	if d.AccessSubject("", "p", "s") != "" || d.AccessSubject("m", "", "s") != "" || d.AccessSubject("m", "p", "") != "" {
		t.Error("an empty input must derive nothing")
	}
}

// The subject key is its own domain: it never equals a commenter key.
func TestAccessSubjectDomainSeparation(t *testing.T) {
	d := New("test-secret")
	id := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	if d.AccessSubject("members", "plugin-a", id.String()) == d.Commenter("plugin-a", id) {
		t.Error("subject and commenter keys share a domain")
	}
}
