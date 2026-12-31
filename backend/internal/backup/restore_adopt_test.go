package backup

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestAdoptedClusterRolesAreNotRefused(t *testing.T) {
	r := newRestoreRig(t)
	r.q.existingRoles = []string{"hatamoto_role_admin_abcd1234", "hm_p_abcd1234_forms"}
	r.o.AdoptRoles = []string{"hatamoto_role_admin_abcd1234", "hm_p_abcd1234_forms"}
	plan, err := r.dry(t, buildArchive(t, withRoles))
	if err != nil {
		t.Fatalf("adopted roles refused: %v", err)
	}
	found := false
	for _, c := range plan.Checks {
		found = found || c == "cluster roles adopted (2)"
	}
	if !found {
		t.Errorf("checks = %v", plan.Checks)
	}
}

func TestNonAdoptedClusterRoleStillRefused(t *testing.T) {
	r := newRestoreRig(t)
	r.q.existingRoles = []string{"hatamoto_role_admin_abcd1234", "hm_p_abcd1234_forms"}
	r.o.AdoptRoles = []string{"hatamoto_role_admin_abcd1234"}
	_, err := r.dry(t, buildArchive(t, withRoles))
	wantRefusal(t, err, "cluster roles hm_p_abcd1234_forms already exist")
	if strings.Contains(err.Error(), "roles hatamoto_role_admin") {
		t.Errorf("adopted role named in the refusal: %v", err)
	}
}

func TestRollbackKeepsAdoptedRoles(t *testing.T) {
	r := newRollbackRig(t)
	r.x.o.AdoptRoles = []string{"hm_p_abcd1234_webhooks", "hatamoto_role_admin_abcd1234"}
	err := r.x.rollback(context.Background(), errors.New("stopped"))
	if err == nil {
		t.Fatal("no error")
	}
	for _, st := range r.stmts {
		for _, bad := range []string{"REVOKE ALL ON DATABASE", "drop_plugin_role", "DROP ROLE", "REVOKE SET ON PARAMETER"} {
			if strings.Contains(st, bad) {
				t.Errorf("statement touches an adopted role: %s", st)
			}
		}
	}
	if strings.Contains(err.Error(), "dropped") {
		t.Errorf("an adopted role is reported as dropped:\n%v", err)
	}
}

func TestAdoptPluginRolesRegistersOnlyAdopted(t *testing.T) {
	var stmts []string
	x := &dbRestorer{restorer: &restorer{
		o:   RestoreOptions{AdoptRoles: []string{"hm_p_abcd1234_webhooks", "hatamoto_role_admin_abcd1234"}},
		req: RestoreRequest{AdminURL: "postgres://adm:pw2@db.invalid:5432/postgres"},
		mf:  manifest{Plugins: []string{"webhooks", "forms"}, Roles: []string{"hm_p_abcd1234_webhooks", "hm_p_abcd1234_forms", "hatamoto_role_admin_abcd1234"}},
		run: func(_ context.Context, _ []string, name string, args ...string) ([]byte, error) {
			stmts = append(stmts, args[len(args)-1])
			return nil, nil
		},
	}, dbName: "target"}
	if err := x.adoptPluginRoles(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(stmts) != 1 || !strings.Contains(stmts[0], "plugin_roles") || !strings.Contains(stmts[0], "'hm_p_abcd1234_webhooks'") || !strings.Contains(stmts[0], "'webhooks'") {
		t.Fatalf("statements = %q", stmts)
	}
	x.o.AdoptRoles = nil
	stmts = nil
	if err := x.adoptPluginRoles(t.Context()); err != nil || len(stmts) != 0 {
		t.Fatalf("without AdoptRoles ran %q (%v)", stmts, err)
	}
}
