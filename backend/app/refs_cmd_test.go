package app

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRunRefsRejectsBadArgs(t *testing.T) {
	for _, args := range [][]string{{}, {"bogus"}, {"rebuild", "extra"}} {
		var buf bytes.Buffer
		err := runRefs(context.Background(), nil, args, &buf)
		if err == nil || !strings.Contains(err.Error(), "usage: hatamoto refs rebuild") {
			t.Errorf("args %v: err = %v, want the usage error", args, err)
		}
	}
}

func TestRefsIsACoreWord(t *testing.T) {
	if !coreCommandWords()["refs"] {
		t.Error("refs is not a core command word")
	}
}
