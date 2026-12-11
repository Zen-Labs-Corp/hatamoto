package pluginhost

import (
	"context"
	"testing"

	"hatamoto.dev/sdk"
)

func fallbackOwner(m *sdk.Manifest) {
	m.SDK = "^0.32"
	m.PagePathPrefixes = []string{"/item/"}
	m.PagePathFallback = true
}

func applyFallback(r *capaRig, in sdk.PageContext) sdk.PageContext {
	return NewPageFilter(r.rt, r.engine).Apply(context.Background(), in)
}

func fallbackIn(path string) sdk.PageContext {
	return sdk.PageContext{Path: path, BasePath: "/item/", Blocks: pathsBlocks()}
}

func TestPageFallbackPrefix(t *testing.T) {
	r := newCapaRig(t)
	r.loadAs(t, "capa", fallbackOwner)
	pf := NewPageFilter(r.rt, r.engine)
	for path, want := range map[string]bool{"/item/ada": true, "/item": false, "/item/": false, "/items/x": false, "/fr/item/ada": false} {
		got, ok := pf.FallbackPrefix(path)
		if ok != want || (ok && got != "/item/") {
			t.Errorf("FallbackPrefix(%q) = %q, %v, want ok=%v", path, got, ok, want)
		}
	}
	var nilPF *PageFilter
	if _, ok := nilPF.FallbackPrefix("/item/ada"); ok {
		t.Error("nil filter has a fallback")
	}
	if _, ok := NewPageFilter(nil, r.engine).FallbackPrefix("/item/ada"); ok {
		t.Error("runtime-less filter has a fallback")
	}
	r.rt.Unload(context.Background(), "capa")
	if _, ok := pf.FallbackPrefix("/item/ada"); ok {
		t.Error("fallback after unload")
	}
}

func TestPageFallbackPrefixNeedsFlag(t *testing.T) {
	r := newCapaRig(t)
	r.loadAs(t, "capa", func(m *sdk.Manifest) { m.PagePathPrefixes = []string{"/item/"} })
	if _, ok := NewPageFilter(r.rt, r.engine).FallbackPrefix("/item/ada"); ok {
		t.Error("a prefix without page_path_fallback is a fallback")
	}
}

func TestPageFallbackPrefixNestedLongestWins(t *testing.T) {
	r := newCapaRig(t)
	r.loadAs(t, "capa", fallbackOwner)
	r.loadAs(t, "capa2", func(m *sdk.Manifest) {
		fallbackOwner(m)
		m.PagePathPrefixes = []string{"/item/sub/"}
	})
	pf := NewPageFilter(r.rt, r.engine)
	if got, ok := pf.FallbackPrefix("/item/sub/x"); !ok || got != "/item/sub/" {
		t.Errorf("FallbackPrefix(/item/sub/x) = %q, %v", got, ok)
	}
	if got, ok := pf.FallbackPrefix("/item/x"); !ok || got != "/item/" {
		t.Errorf("FallbackPrefix(/item/x) = %q, %v", got, ok)
	}
}

func TestPageFallbackClaim(t *testing.T) {
	r := newCapaRig(t)
	r.loadAs(t, "capa", fallbackOwner)
	out := applyFallback(r, fallbackIn("/item/ada"))
	if !out.PathFound || out.Title != "Ada Lovelace" || len(out.Blocks) != 1 || out.Blocks[0].ID != "profile" {
		t.Fatalf("claim = found %v title %q blocks %+v", out.PathFound, out.Title, out.Blocks)
	}
	if out.BasePath != "/item/" {
		t.Errorf("BasePath = %q, host-set value lost", out.BasePath)
	}
}

func TestPageFallbackNoClaim(t *testing.T) {
	r := newCapaRig(t)
	r.loadAs(t, "capa", fallbackOwner)
	for _, name := range []string{"nobody", "err", "badtitle", "longtitle"} {
		out := applyFallback(r, fallbackIn("/item/"+name))
		if out.PathFound || out.Title != "" {
			t.Errorf("/item/%s: found=%v title=%q", name, out.PathFound, out.Title)
		}
	}
}

func TestPageFallbackInputZeroed(t *testing.T) {
	r := newCapaRig(t)
	r.loadAs(t, "capa", fallbackOwner)
	in := fallbackIn("/item/nobody")
	in.PathFound, in.Title = true, "x"
	// The chain value is the host's; the plugin's input never carries them, so
	// the owner's echo (which keeps what it was given) cannot claim.
	if out := applyFallback(r, in); out.PathFound {
		t.Errorf("a pre-set path_found survived: %+v", out)
	}
}

func TestPageFallbackNonOwnerIgnored(t *testing.T) {
	r := newCapaRig(t)
	r.loadAs(t, "capa", fallbackOwner)
	r.loadAs(t, "capa2", nil) // site-wide, not the owner
	out := applyFallback(r, fallbackIn("/item/forged"))
	if out.PathFound || out.Title == "forged" {
		t.Fatalf("non-owner claim counted: found=%v title=%q", out.PathFound, out.Title)
	}
	var seen bool
	for _, b := range out.Blocks {
		if b.ID == "seen" {
			seen = true
			if b.Title != "base:" {
				t.Errorf("non-owner saw base_path: %q", b.Title)
			}
		}
	}
	if !seen {
		t.Errorf("non-owner plugin did not run: %+v", out.Blocks)
	}
}
