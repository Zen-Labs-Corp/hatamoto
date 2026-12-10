package media

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func withMaxPart(t *testing.T, n int64) {
	t.Helper()
	old := MaxPartBytes
	MaxPartBytes = n
	t.Cleanup(func() { MaxPartBytes = old })
}

func ent(name string, size int64) BundleEntry {
	return BundleEntry{ID: uuid.New(), Key: "k/" + name, Name: name, Size: size}
}

func TestPlanPartsArchiveSize(t *testing.T) {
	// One entry "a.txt" of 10 bytes: local header 50+5, data 10, descriptor 24,
	// central record 74+5, plus the 98 bytes of end records.
	parts, err := PlanParts([]BundleEntry{ent("a.txt", 10)})
	if err != nil || len(parts) != 1 {
		t.Fatalf("parts = %+v %v", parts, err)
	}
	if want := int64(55 + 10 + 24 + 79 + 98); parts[0].Bytes != want {
		t.Fatalf("Bytes = %d, want %d", parts[0].Bytes, want)
	}
}

func TestPlanPartsPacksGreedilyInOrder(t *testing.T) {
	one := zipEntrySize("x", 100)
	withMaxPart(t, zipArchiveFixed+2*one) // room for two entries
	var in []BundleEntry
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		in = append(in, ent(n, 100))
	}
	parts, err := PlanParts(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 3 || len(parts[0].Entries) != 2 || len(parts[1].Entries) != 2 || len(parts[2].Entries) != 1 {
		t.Fatalf("parts = %+v", parts)
	}
	var order string
	for _, p := range parts {
		if p.Bytes > MaxPartBytes {
			t.Errorf("part of %d bytes exceeds %d", p.Bytes, MaxPartBytes)
		}
		for _, e := range p.Entries {
			order += e.Name
		}
	}
	if order != "abcde" {
		t.Fatalf("order = %q", order)
	}
	again, _ := PlanParts(in)
	if len(again) != len(parts) || again[1].Bytes != parts[1].Bytes {
		t.Fatal("planning is not deterministic")
	}
}

func TestPlanPartsSmallEntriesAfterBigOneStillPack(t *testing.T) {
	withMaxPart(t, zipArchiveFixed+zipEntrySize("x", 1000)+zipEntrySize("x", 10))
	parts, err := PlanParts([]BundleEntry{ent("a", 1000), ent("b", 10), ent("c", 10)})
	if err != nil || len(parts) != 2 || len(parts[0].Entries) != 2 || len(parts[1].Entries) != 1 {
		t.Fatalf("parts = %+v %v", parts, err)
	}
}

func TestPlanPartsTooLargeEntry(t *testing.T) {
	withMaxPart(t, 1000)
	big := ent("big", 5000)
	_, err := PlanParts([]BundleEntry{ent("a", 1), big})
	var tl *TooLargeError
	if !errors.As(err, &tl) || tl.ID != big.ID {
		t.Fatalf("err = %v", err)
	}
	// An entry that fills the part exactly is fine.
	withMaxPart(t, zipArchiveFixed+zipEntrySize("x", 500))
	if parts, err := PlanParts([]BundleEntry{ent("a", 500)}); err != nil || len(parts) != 1 {
		t.Fatalf("exact fit: %+v %v", parts, err)
	}
	if parts, err := PlanParts(nil); err != nil || len(parts) != 0 {
		t.Fatalf("empty: %+v %v", parts, err)
	}
}

func TestEntryNamesAreSafeAndUnique(t *testing.T) {
	mk := func(name string) *Media { return &Media{ID: uuid.New(), OriginalFilename: name, Filename: "f.jpg"} }
	items := []*Media{
		mk("x.jpg"), mk("x.jpg"), mk("X.JPG"), mk("../etc/passwd"), mk(`a\b"c.png`),
		mk("tab\tname.png"), mk(".."), mk(""), mk(strings.Repeat("é", 300) + ".jpg"),
	}
	got := EntryNames(items, "original")
	want := []string{"x.jpg", "x (2).jpg", "X (3).JPG", ".._etc_passwd", "a_b_c.png", "tab_name.png", "f.jpg", "f (2).jpg"}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("name %d = %q, want %q", i, got[i], w)
		}
	}
	if n := len([]rune(got[8])); n != MaxBundleNameLen || !strings.HasSuffix(got[8], ".jpg") {
		t.Errorf("long name has %d characters: %q", n, got[8])
	}
	seen := map[string]bool{}
	for _, n := range got {
		if seen[strings.ToLower(n)] {
			t.Errorf("duplicate name %q", n)
		}
		seen[strings.ToLower(n)] = true
	}
}

func TestEntryNamesUseTheArchivedCopyExtension(t *testing.T) {
	m := &Media{ID: uuid.New(), OriginalFilename: "photo.JPEG", StoragePath: "d/o.jpg",
		Variants: []ImageVariant{{Size: "medium", Path: "d/o_medium.jpg"}}}
	if got := EntryNames([]*Media{m}, "medium")[0]; got != "photo.jpg" {
		t.Errorf("medium name = %q", got)
	}
	if got := EntryNames([]*Media{m}, "original")[0]; got != "photo.JPEG" {
		t.Errorf("original name = %q", got)
	}
}

func TestBundleEntriesSizes(t *testing.T) {
	svc, _, _, _, m := privateImage(t)
	bg := context.Background()
	es, err := svc.BundleEntries(bg, []*Media{m}, "original")
	if err != nil || len(es) != 1 || es[0].Size != m.FileSize || es[0].Key != m.StoragePath || es[0].Name != "a.png" {
		t.Fatalf("original = %+v %v", es, err)
	}
	es, err = svc.BundleEntries(bg, []*Media{m}, "thumbnail")
	if err != nil || len(es) != 1 || es[0].Size <= 0 || es[0].Size == m.FileSize {
		t.Fatalf("thumbnail = %+v %v", es, err)
	}
	want, _ := svc.PrivateStore().(Stater).Stat(bg, es[0].Key)
	if es[0].Size != want.Size {
		t.Fatalf("thumbnail size %d, store says %d", es[0].Size, want.Size)
	}
	pub := &Media{ID: uuid.New(), MimeType: "image/png", StoragePath: "d/pub.png"}
	if _, err := svc.BundleEntries(bg, []*Media{pub}, "original"); !errors.Is(err, ErrNotPrivate) {
		t.Fatalf("public item: %v", err)
	}
}
