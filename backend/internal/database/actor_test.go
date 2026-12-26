package database

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

type recExec struct{ args [][]any }

func (r *recExec) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	r.args = append(r.args, args)
	return pgconn.CommandTag{}, nil
}

func TestStampActor(t *testing.T) {
	id := uuid.New()
	cases := []struct {
		name string
		ctx  context.Context
		want int
	}{
		{"no user", context.Background(), 0},
		{"nil user", WithUser(context.Background(), uuid.Nil), 0},
		{"user", WithUser(context.Background(), id), 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &recExec{}
			if err := StampActor(c.ctx, r); err != nil {
				t.Fatal(err)
			}
			if len(r.args) != c.want {
				t.Fatalf("exec calls = %d, want %d", len(r.args), c.want)
			}
			if c.want == 1 && r.args[0][0] != id.String() {
				t.Fatalf("arg = %v, want %s", r.args[0][0], id)
			}
		})
	}
}
