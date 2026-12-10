package app

import (
	"bytes"
	"testing"
)

func TestLoggerFor(t *testing.T) {
	t.Setenv("ENVIRONMENT", "")
	for _, tc := range []struct {
		cmd        command
		wantStderr bool
	}{{cmdPackages, true}, {cmdOps, false}, {cmdServe, false}} {
		var stdout, stderr bytes.Buffer
		loggerFor(tc.cmd, &stdout, &stderr).Info("x")
		if got := stderr.Len() > 0; got != tc.wantStderr {
			t.Errorf("cmd %v: stderr written = %v, want %v", tc.cmd, got, tc.wantStderr)
		}
		if got := stdout.Len() > 0; got == tc.wantStderr {
			t.Errorf("cmd %v: stdout written = %v, want %v", tc.cmd, got, !tc.wantStderr)
		}
	}
}
