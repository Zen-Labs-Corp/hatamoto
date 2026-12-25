package history

import (
	"errors"
	"testing"
	"time"
)

func TestListCursorRoundTrip(t *testing.T) {
	c := listCursor{at: time.Date(2026, 3, 1, 10, 0, 0, 123456000, time.UTC), id: 42}
	got, err := decodeListCursor(c.encode())
	if err != nil || !got.at.Equal(c.at) || got.id != 42 {
		t.Fatalf("round trip = %+v, %v", got, err)
	}
}

func TestListBadCursor(t *testing.T) {
	for _, bad := range []string{"x", "1", "a.1", "1.b", "."} {
		if _, err := decodeListCursor(bad); !errors.Is(err, ErrBadCursor) {
			t.Errorf("decodeListCursor(%q) = %v, want ErrBadCursor", bad, err)
		}
	}
	// List rejects before touching the database.
	if _, err := (&Store{}).List(t.Context(), ListQuery{Cursor: "nope"}); !errors.Is(err, ErrBadCursor) {
		t.Errorf("List bad cursor = %v", err)
	}
	if _, err := (&Store{}).List(t.Context(), ListQuery{Kind: "nope"}); !errors.Is(err, ErrUnknownKind) {
		t.Errorf("List bad kind = %v", err)
	}
	if _, err := (&Store{}).List(t.Context(), ListQuery{ObjectID: "x"}); err == nil {
		t.Error("List object id without kind: no error")
	}
}

func TestListLimitClamp(t *testing.T) {
	for in, want := range map[int]int{-1: 50, 0: 50, 1: 1, 200: 200, 500: 200} {
		if got := listLimit(in); got != want {
			t.Errorf("listLimit(%d) = %d, want %d", in, got, want)
		}
	}
}
