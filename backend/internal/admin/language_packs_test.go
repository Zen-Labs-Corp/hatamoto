package admin

import (
	"errors"
	"fmt"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func TestFormatSentence(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		e    i18n.FormatError
		want string
	}{
		{i18n.FormatError{Got: 3, Min: 1, Max: 1}, "This pack is written for catalog format 3. This core reads format 1."},
		{i18n.FormatError{Got: 3, Min: 1, Max: 2}, "This pack is written for catalog format 3. This core reads formats 1 to 2."},
	} {
		if got := formatSentence(&c.e); got != c.want {
			t.Errorf("formatSentence(%+v) = %q, want %q", c.e, got, c.want)
		}
	}
}

func TestPackError(t *testing.T) {
	t.Parallel()
	msg, ok := packError(fmt.Errorf("x: %w", &i18n.FormatError{Got: 3, Min: 1, Max: 1}))
	if !ok || msg != "This pack is written for catalog format 3. This core reads format 1." {
		t.Errorf("format error = %q, %v", msg, ok)
	}
	msg, ok = packError(&Refusal{Msg: "signer not trusted"})
	if !ok || msg != "Signer not trusted." {
		t.Errorf("refusal = %q, %v", msg, ok)
	}
	if msg, ok = packError(errors.New("db")); ok {
		t.Errorf("plain error = %q, %v; want not ok", msg, ok)
	}
}
