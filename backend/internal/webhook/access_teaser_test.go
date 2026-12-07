package webhook

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/sdk"
)

// Entity event payloads name the entity; they never carry its attributes.
func TestAccessTeaser_WebhookPayload(t *testing.T) {
	for _, name := range []string{sdk.EntityCreated.Name, sdk.EntityUpdated.Name, sdk.EntityPublished.Name, sdk.EntityDeleted.Name} {
		data, ok := mapPayload(name, sdk.EntityEvent{ID: "e1", SchemaSlug: "post", Slug: "s", Name: "Gated post", Status: "published", Version: 2})
		if !ok {
			t.Fatalf("%s: not mapped", name)
		}
		b, _ := jsonx.MarshalPinned(data)
		for _, bad := range []string{"content", "body", "attributes", "access", "excerpt", "hm-cut"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s payload %s contains %q", name, b, bad)
			}
		}
	}
}
