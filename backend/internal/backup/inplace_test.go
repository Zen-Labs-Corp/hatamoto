package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// noAsideConn answers every existence check with false and records what it was asked to run.
type noAsideConn struct{ execs []string }

type falseRow struct{}

func (falseRow) Scan(dest ...any) error {
	if b, ok := dest[0].(*bool); ok {
		*b = false
	}
	return nil
}

func (c *noAsideConn) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	c.execs = append(c.execs, sql)
	return pgconn.CommandTag{}, nil
}
func (*noAsideConn) QueryRow(context.Context, string, ...any) pgx.Row { return falseRow{} }
func (*noAsideConn) Close(context.Context) error                      { return nil }

func testInPlace(t *testing.T) InPlace {
	t.Helper()
	base := t.TempDir()
	return InPlace{
		AdminURL:    "postgres://su:secret@db.invalid:5432/postgres",
		DatabaseURL: "postgres://app:pw@db.invalid:5432/site",
		MediaDir:    filepath.Join(base, "uploads"), PrivateDir: filepath.Join(base, "private"),
		connect: func(context.Context, string) (inplaceConn, error) {
			return nil, errors.New("connected")
		},
	}
}

func TestInPlaceAsideNames(t *testing.T) {
	p := testInPlace(t)
	if got := p.asideDB(); got != "site_pre_restore" {
		t.Errorf("asideDB = %q", got)
	}
	if got := p.asideDir("/data/uploads"); got != "/data/uploads.pre-restore" {
		t.Errorf("asideDir = %q", got)
	}
}

func TestInPlacePrepareRefusesBeforeConnecting(t *testing.T) {
	p := testInPlace(t)
	p.ObjectMedia = true
	if _, err := p.Prepare(t.Context()); err == nil || strings.Contains(err.Error(), "connected") {
		t.Errorf("object media: err = %v", err)
	}

	p = testInPlace(t)
	p.DatabaseURL = "postgres://app:pw@db.invalid/" + strings.Repeat("a", 60)
	if _, err := p.Prepare(t.Context()); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("long name: err = %v", err)
	}

	p = testInPlace(t)
	if err := os.Mkdir(p.asideDir(p.MediaDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Prepare(t.Context()); err == nil || !strings.Contains(err.Error(), "put-back") {
		t.Errorf("leftover dir: err = %v", err)
	}
}

func TestInPlaceErrorsDoNotLeakTheAdminURL(t *testing.T) {
	p := testInPlace(t)
	p.AdminURL = "postgres://su:secret@db.invalid:5432/postgres"
	p.connect = nil
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := p.Prepare(ctx)
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("err = %v", err)
	}
}

func TestInPlacePutBackAndFinishWithNothingAsideAreNoOps(t *testing.T) {
	p := testInPlace(t)
	c := &noAsideConn{}
	p.connect = func(context.Context, string) (inplaceConn, error) { return c, nil }
	if err := os.Mkdir(p.MediaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func(context.Context) error{"PutBack": p.PutBack, "Finish": p.Finish} {
		if err := f(t.Context()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if len(c.execs) != 0 {
			t.Errorf("%s ran %q", name, c.execs)
		}
		if _, err := os.Stat(p.MediaDir); err != nil {
			t.Errorf("%s touched the live dir: %v", name, err)
		}
	}
}
