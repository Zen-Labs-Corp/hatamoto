package sdk

import (
	jsonv2 "encoding/json/v2"
	"slices"
	"strings"
	"testing"
)

func TestSealNames(t *testing.T) {
	if PermDataSeal != "data.seal" || !ValidPermission(PermDataSeal) || !ValidGrant(PermDataSeal) {
		t.Errorf("PermDataSeal = %q, want a valid grant named data.seal", PermDataSeal)
	}
	if FnDataSeal != "data.seal" || FnDataOpen != "data.open" {
		t.Errorf("function names = %q, %q", FnDataSeal, FnDataOpen)
	}
	if MaxSealPlaintextBytes != 65536 || MaxSealContextBytes != 128 {
		t.Errorf("limits = %d, %d", MaxSealPlaintextBytes, MaxSealContextBytes)
	}
}

func sealKeys(t *testing.T, v any) string {
	t.Helper()
	raw, err := jsonv2.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := jsonv2.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return strings.Join(keys, ",")
}

func TestSealArgKeys(t *testing.T) {
	for _, c := range []struct {
		name string
		v    any
		want string
	}{
		{"seal args", DataSealArgs{Plaintext: "p", Context: "c"}, "context,plaintext"},
		{"seal result", DataSealResult{Sealed: "s"}, "sealed"},
		{"open args", DataOpenArgs{Sealed: "s", Context: "c"}, "context,sealed"},
		{"open result", DataOpenResult{Plaintext: "p"}, "plaintext"},
	} {
		if got := sealKeys(t, c.v); got != c.want {
			t.Errorf("%s: keys = %s, want %s", c.name, got, c.want)
		}
	}
	in := DataSealArgs{Plaintext: "p", Context: "c"}
	raw, _ := jsonv2.Marshal(in)
	var out DataSealArgs
	if err := jsonv2.Unmarshal(raw, &out); err != nil || out != in {
		t.Errorf("round trip = %+v, %v", out, err)
	}
	in2 := DataOpenArgs{Sealed: "s", Context: "c"}
	raw, _ = jsonv2.Marshal(in2)
	var out2 DataOpenArgs
	if err := jsonv2.Unmarshal(raw, &out2); err != nil || out2 != in2 {
		t.Errorf("round trip = %+v, %v", out2, err)
	}
}

func TestValidSealContext(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want bool
	}{
		{"empty", "", false},
		{"one byte", "a", true},
		{"128 bytes", strings.Repeat("a", 128), true},
		{"129 bytes", strings.Repeat("a", 129), false},
		{"newline", "a\nb", false},
		{"invalid utf-8", "\xff", false},
	} {
		if got := ValidSealContext(c.in); got != c.want {
			t.Errorf("%s: ValidSealContext = %v, want %v", c.name, got, c.want)
		}
	}
}
