package media

import "testing"

func TestClampListLimit(t *testing.T) {
	for in, want := range map[int]int{-1: DefaultListLimit, 0: DefaultListLimit, 1: 1, 100: 100, 101: 101, MaxListLimit: MaxListLimit, MaxListLimit + 1: MaxListLimit} {
		if got := ClampListLimit(in); got != want {
			t.Errorf("ClampListLimit(%d) = %d, want %d", in, got, want)
		}
	}
}
