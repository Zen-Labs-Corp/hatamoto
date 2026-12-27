package render

import "testing"

func TestTrCountTypes(t *testing.T) {
	for _, v := range []any{int8(3), int16(3), uint(3), uint8(3), uint16(3), uint32(3), uint64(3), float32(3), float64(3)} {
		if n, ok := trCount(v); !ok || n != 3 {
			t.Errorf("trCount(%T) = %d, %v", v, n, ok)
		}
	}
	for _, v := range []any{2.5, float32(0.5), "3", nil} {
		if _, ok := trCount(v); ok {
			t.Errorf("trCount(%#v) accepted", v)
		}
	}
}
