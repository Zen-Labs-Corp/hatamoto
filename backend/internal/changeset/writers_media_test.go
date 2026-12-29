package changeset

import "testing"

// The host stages "private" as a JSON boolean; the media writer must read it.
func TestMediaPayloadPrivate(t *testing.T) {
	var p mediaPayload
	if err := decodePayload([]byte(`{"filename":"ep.mp3","alt_text":"a","private":true}`), &p); err != nil {
		t.Fatal(err)
	}
	if !p.Private || p.Filename != "ep.mp3" {
		t.Fatalf("payload = %+v", p)
	}
	p = mediaPayload{}
	if err := decodePayload([]byte(`{"filename":"ep.mp3"}`), &p); err != nil || p.Private {
		t.Fatalf("payload = %+v, %v", p, err)
	}
}
