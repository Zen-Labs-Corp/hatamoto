package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestWarmPublicCachesRunsEverySteps(t *testing.T) {
	var calls []string
	mk := func(n string) warmStep {
		return warmStep{n, func(context.Context) error { calls = append(calls, n); return nil }}
	}
	warmPublicCaches(context.Background(), slog.New(slog.DiscardHandler), time.Second, mk("a"), mk("b"))
	if len(calls) != 2 || calls[0] != "a" || calls[1] != "b" {
		t.Fatalf("calls = %v", calls)
	}
}

func TestWarmPublicCachesIsBoundedAndBestEffort(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	ran := false
	steps := []warmStep{
		{"block", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }},
		{"fail", func(context.Context) error { return errors.New("boom") }},
		{"last", func(context.Context) error { ran = true; return nil }},
	}
	start := time.Now()
	warmPublicCaches(context.Background(), log, 100*time.Millisecond, steps...)
	if el := time.Since(start); el > time.Second {
		t.Fatalf("took %v", el)
	}
	if !ran {
		t.Fatal("later step did not run")
	}
	if n := strings.Count(buf.String(), "level=WARN"); n != 2 {
		t.Fatalf("warns = %d, log: %s", n, buf.String())
	}
}

func TestPublicWarmStepsNilSafe(t *testing.T) {
	if steps := (&Server{}).publicWarmSteps(); len(steps) != 0 {
		t.Fatalf("steps = %d", len(steps))
	}
}
