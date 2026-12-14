package repoconfig

import (
	"strings"
	"testing"
)

// Production runs one Postgres major and the next environment another, so
// the backend's database tests run on both: the check job has a service
// for each and a step that repeats the Go tests on the newer one. The image
// job stays on the production major: the backup image carries that major's
// client tools, which refuse a newer server.
func TestBackendTestsRunOnBothPostgresMajors(t *testing.T) {
	ci := mustYAML(t, ".github/workflows/ci.yml")
	check := Dig(ci, "jobs", "check")
	if got := Dig(check, "services", "postgres", "image"); got != "postgres:17" {
		t.Errorf("check service postgres = %v, want postgres:17", got)
	}
	if got := Dig(check, "services", "postgres19", "image"); got != "postgres:19" {
		t.Errorf("check service postgres19 = %v, want postgres:19", got)
	}
	if got := strs(t, Dig(check, "services", "postgres19", "ports")); len(got) != 1 || got[0] != "5433:5432" {
		t.Errorf("check service postgres19 ports = %v, want 5433:5432", got)
	}
	var newer map[string]any
	for _, s := range runSteps(t, check) {
		if url, _ := Dig(s, "env", "TEST_DATABASE_URL").(string); strings.Contains(url, "localhost:5433") {
			newer = s
		}
	}
	if newer == nil {
		t.Fatal("check has no step whose TEST_DATABASE_URL reaches the Postgres 19 service")
	}
	if run, _ := Dig(newer, "run").(string); !strings.Contains(run, "make go-test GO_MODULES=backend/") {
		t.Errorf("the Postgres 19 step runs %q, want the backend's Go tests", Dig(newer, "run"))
	}
	if cond, _ := Dig(newer, "if").(string); !strings.Contains(cond, "needs.affected.outputs.go") || !strings.Contains(cond, "backend") {
		t.Errorf("the Postgres 19 step runs if %q, want only when the backend is affected", cond)
	}
	if got := Dig(ci, "jobs", "images", "services", "postgres", "image"); got != "postgres:17" {
		t.Errorf("images service postgres = %v, want postgres:17", got)
	}
}
