package wpimport

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestFailedMedia(t *testing.T) {
	if got := FailedMedia(nil); got != nil {
		t.Fatalf("nil result: %v", got)
	}
	res := &Result{Errors: []ItemError{{Kind: "media", ID: "1"}, {Kind: "entity", ID: "2"}, {Kind: "media", Title: "u"}}}
	got := FailedMedia(res)
	if len(got) != 2 || got[0].ID != "1" || got[1].Title != "u" {
		t.Fatalf("got %+v", got)
	}
}

func TestApplyRetry(t *testing.T) {
	prev := &Result{
		RunID: uuid.New(), Created: 3, MediaFailed: 1, MediaImported: 5,
		Errors: []ItemError{
			{Kind: "media", ID: "9", Title: "https://example.com/a.pdf", Err: "old"},
			{Kind: "media", Title: "https://example.com/b.png", Err: "old"},
			{Kind: "entity", ID: "7", Title: "Landing", Err: "kept"},
		},
	}
	orig := append([]ItemError(nil), prev.Errors...)
	res := applyRetry(prev, []retryOutcome{
		{idx: 0, library: true, tried: true},
		{idx: 1, err: errors.New("still 404"), tried: true},
	})
	if len(res.Errors) != 2 || res.Errors[0].Err != "still 404" || res.Errors[0].Title != "https://example.com/b.png" || res.Errors[1].Kind != "entity" || res.Errors[1].Err != "kept" {
		t.Fatalf("errors: %+v", res.Errors)
	}
	if res.MediaFailed != 0 || res.MediaImported != 6 || res.MediaRetried != 1 || res.Created != 3 {
		t.Fatalf("counts: %+v", res)
	}
	for i := range orig {
		if prev.Errors[i] != orig[i] {
			t.Fatalf("prev mutated at %d", i)
		}
	}
	if prev.MediaRetried != 0 || prev.MediaImported != 5 {
		t.Fatalf("prev counts mutated: %+v", prev)
	}
}

func TestApplyRetryReusedAndUntried(t *testing.T) {
	prev := &Result{MediaFailed: 1, Errors: []ItemError{{Kind: "media", ID: "9", Err: "old"}, {Kind: "media", ID: "10", Err: "old"}}}
	res := applyRetry(prev, []retryOutcome{
		{idx: 0, library: true, reused: true, tried: true},
		{idx: 1, library: true, err: errors.New("interrupted"), tried: false},
	})
	if len(res.Errors) != 1 || res.Errors[0] != prev.Errors[1] {
		t.Fatalf("untried row changed: %+v", res.Errors)
	}
	if res.MediaReused != 1 || res.MediaRetried != 1 || res.MediaFailed != 0 {
		t.Fatalf("counts: %+v", res)
	}
}
