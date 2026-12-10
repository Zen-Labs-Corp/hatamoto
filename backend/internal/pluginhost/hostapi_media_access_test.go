package pluginhost

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
)

type fakeMediaAccess struct{ acc entity.Access }

func (f fakeMediaAccess) Get(context.Context, uuid.UUID) (entity.Access, error) { return f.acc, nil }

func TestMediaAccessDTO(t *testing.T) {
	u := "/media/a.png"
	m := &media.Media{ID: uuid.New(), Filename: "a.png", PublicURL: &u}
	enc := func(svc Services) string {
		b, _ := jsonx.Marshal((&API{svc: svc}).mediaDTOFor(context.Background(), m))
		return string(b)
	}
	if got := enc(Services{}); !strings.Contains(got, "public_url") || strings.Contains(got, "access") {
		t.Errorf("no provider of levels: %s", got)
	}
	pub := enc(Services{MediaAccess: fakeMediaAccess{acc: entity.Access{Level: entity.LevelPublic}}})
	if !strings.Contains(pub, "public_url") || strings.Contains(pub, "access") {
		t.Errorf("public item: %s", pub)
	}
	g := enc(Services{MediaAccess: fakeMediaAccess{acc: entity.Access{Level: entity.LevelTiers, Tiers: []string{"gold"}}}})
	if strings.Contains(g, "public_url") || !strings.Contains(g, `"access":{"level":"tiers","tiers":["gold"]}`) {
		t.Errorf("gated item: %s", g)
	}
}
