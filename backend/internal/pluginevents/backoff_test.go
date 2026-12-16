package pluginevents

import (
	"testing"
	"time"
)

func TestRetryDelay(t *testing.T) {
	want := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute}
	for i, w := range want {
		got, ok := RetryDelay(i + 1)
		if !ok || got != w {
			t.Errorf("RetryDelay(%d) = %v, %v; want %v", i+1, got, ok, w)
		}
	}
	for _, n := range []int{MaxTries, MaxTries + 1, 0, -1} {
		if d, ok := RetryDelay(n); ok || d != 0 {
			t.Errorf("RetryDelay(%d) = %v, %v; want dead", n, d, ok)
		}
	}
}
