package entity

import (
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// TestAnchorIDPattern pins that the memory-saving form of anchorIDRE accepts
// exactly what the plain bounded pattern does, at the length limit and with
// non-Latin letters.
func TestAnchorIDPattern(t *testing.T) {
	plain := regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{M}\p{N}_.:-]{0,127}$`)
	cases := []string{
		"", "a", "1", "-a", "a-", "a b", "a_b.c:d-e", "Überschrift", "日本語", "a\u0301",
		strings.Repeat("a", 127), strings.Repeat("a", 128), strings.Repeat("a", 129),
		"é" + strings.Repeat("é", 127), "é" + strings.Repeat("é", 128),
		strings.Repeat("a", 127) + "-", strings.Repeat("a", 127) + " ",
	}
	for _, c := range cases {
		if got, want := AnchorID(c), plain.MatchString(c); got != want {
			t.Errorf("AnchorID(%.20q len %d) = %v, want %v", c, len(c), got, want)
		}
	}
}

// TestAnchorIDPatternSize pins that the compiled pattern stays small: a
// one-pass program for the Unicode class held about 3 MiB in every site's
// process.
func TestAnchorIDPatternSize(t *testing.T) {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	re := regexp.MustCompile(anchorIDRE().String())
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(re)
	if held := int64(after.HeapAlloc) - int64(before.HeapAlloc); held > 512<<10 {
		t.Fatalf("anchor id pattern holds %d bytes, want under 512 KiB", held)
	}
}
