package wasmhost

import (
	"testing"

	"hatamoto.dev/sdk"
)

func TestCallBackstop(t *testing.T) {
	tests := []struct {
		name string
		m    sdk.Manifest
		want uint64
	}{
		{"rewrite provider", sdk.Manifest{RewriteProvider: true}, 45000},
		{"plain plugin", sdk.Manifest{}, 10000},
		{"access provider", sdk.Manifest{AccessProvider: true}, 10000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := callBackstopMS(tc.m); got != tc.want {
				t.Errorf("callBackstopMS = %d, want %d", got, tc.want)
			}
		})
	}
}
