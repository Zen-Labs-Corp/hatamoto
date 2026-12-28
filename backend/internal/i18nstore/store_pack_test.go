package i18nstore

import (
	"context"
	"errors"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func packFile(tag, hello string) *i18n.PackFile {
	return &i18n.PackFile{Format: i18n.FileFormat, Scope: i18n.ScopePublic, Locale: tag,
		Entries: []i18n.PackEntry{{ID: "core.test.hello", Text: hello}}}
}

// packStore serves overrides from an empty table and packs from the returned
// counter-backed source.
func packStore(src func() ([]*i18n.PackFile, error)) (*Store, *int) {
	s := seamStore(func(context.Context) (i18n.Overrides, error) { return nil, nil })
	calls := new(int)
	s.SetPacks(func(context.Context) ([]*i18n.PackFile, error) {
		*calls++
		return src()
	}, nil)
	return s, calls
}

func TestPacksLoadedOnceAcrossOverrideRefreshes(t *testing.T) {
	s, calls := packStore(func() ([]*i18n.PackFile, error) {
		return []*i18n.PackFile{packFile("fr", "[fr] Hello")}, nil
	})
	ctx := context.Background()
	if got := s.Get(ctx).For("fr").T("core.test.hello"); got != "[fr] Hello" {
		t.Fatalf("got %q", got)
	}
	s.Invalidate() // expires the override TTL only
	if got := s.Get(ctx).For("fr").T("core.test.hello"); got != "[fr] Hello" {
		t.Fatalf("after refresh got %q", got)
	}
	if *calls != 1 {
		t.Fatalf("pack loads = %d, want 1", *calls)
	}
}

func TestInvalidatePacksReloads(t *testing.T) {
	text := "[v1] Hello"
	s, calls := packStore(func() ([]*i18n.PackFile, error) {
		return []*i18n.PackFile{packFile("fr", text)}, nil
	})
	ctx := context.Background()
	s.Get(ctx)
	text = "[v2] Hello"
	s.InvalidatePacks()
	if got := s.Get(ctx).For("fr").T("core.test.hello"); got != "[v2] Hello" {
		t.Errorf("got %q", got)
	}
	if *calls != 2 {
		t.Errorf("pack loads = %d, want 2", *calls)
	}
}

func TestPackLoadErrorKeepsPreviousAndRetries(t *testing.T) {
	fail := false
	s, calls := packStore(func() ([]*i18n.PackFile, error) {
		if fail {
			return nil, errors.New("boom")
		}
		return []*i18n.PackFile{packFile("fr", "[fr] Hello")}, nil
	})
	ctx := context.Background()
	s.Get(ctx)
	fail = true
	s.InvalidatePacks()
	if got := s.Get(ctx).For("fr").T("core.test.hello"); got != "[fr] Hello" {
		t.Fatalf("previous packs lost: %q", got)
	}
	fail = false
	s.Invalidate() // next refresh retries without another signal
	s.Get(ctx)
	if *calls != 3 {
		t.Errorf("pack loads = %d, want 3 (load, failed reload, retry)", *calls)
	}
}

func TestPackOnlySnapshotIsMemoised(t *testing.T) {
	s, _ := packStore(func() ([]*i18n.PackFile, error) {
		return []*i18n.PackFile{packFile("fr", "[fr] Hello")}, nil
	})
	sn := s.Get(context.Background())
	if !sn.Localized() || sn.HasOverrides() {
		t.Fatalf("Localized %v HasOverrides %v", sn.Localized(), sn.HasOverrides())
	}
	sn.For("fr-CA")
	if n := testing.AllocsPerRun(100, func() { _ = sn.For("fr-CA") }); n != 0 {
		t.Errorf("warm For allocates %v", n)
	}
}

func TestStaticPacks(t *testing.T) {
	p := i18n.CompilePacks(testCat, nil, []*i18n.PackFile{packFile("fr", "[fr] Hello")})
	sn := NewStaticPacks(testCat, nil, p).Get(context.Background())
	if got := sn.For("fr").T("core.test.hello"); got != "[fr] Hello" {
		t.Errorf("got %q", got)
	}
}
