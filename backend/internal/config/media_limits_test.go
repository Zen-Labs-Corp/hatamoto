package config

import (
	"strings"
	"testing"
)

func TestMediaMaxAVMBDefaultAndEnv(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x@localhost/x")
	t.Setenv("HATAMOTO_SECRET", strings.Repeat("s", 32))
	for _, tc := range []struct {
		env  string
		want int
	}{{"", 300}, {"50", 50}} {
		t.Setenv("MEDIA_MAX_AV_MB", tc.env)
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.Server.MediaMaxAVMB; got != tc.want {
			t.Errorf("%q: MediaMaxAVMB = %d, want %d", tc.env, got, tc.want)
		}
	}
}
