package repoconfig

import (
	"strings"
	"testing"
)

// Every environment runs one Postgres major, so CI starts that one and no
// other: the backend's database tests and the API image's smoke test run on it.
func TestCIRunsOnOnePostgresMajor(t *testing.T) {
	ci := mustYAML(t, ".github/workflows/ci.yml")
	jobs, _ := Dig(ci, "jobs").(map[string]any)
	for name, job := range jobs {
		services, _ := Dig(job, "services").(map[string]any)
		for service, s := range services {
			if image, _ := Dig(s, "image").(string); strings.HasPrefix(image, "postgres:") && image != "postgres:19" {
				t.Errorf("%s service %s = %s, want postgres:19", name, service, image)
			}
		}
	}
	for _, name := range []string{"check", "images"} {
		services, _ := Dig(jobs, name, "services").(map[string]any)
		if len(services) != 1 || Dig(services, "postgres", "image") != "postgres:19" {
			t.Errorf("%s services = %v, want only postgres, on postgres:19", name, services)
		}
		if got := strs(t, Dig(services, "postgres", "ports")); len(got) != 1 || got[0] != "5432:5432" {
			t.Errorf("%s service postgres ports = %v, want 5432:5432", name, got)
		}
	}
	// One database for every step of the gate: no step points elsewhere.
	check := Dig(jobs, "check")
	if url, _ := Dig(check, "env", "TEST_DATABASE_URL").(string); !strings.Contains(url, "@localhost:5432/") {
		t.Errorf("check env.TEST_DATABASE_URL = %q, want the postgres service", url)
	}
	for _, s := range runSteps(t, check) {
		if url := Dig(s, "env", "TEST_DATABASE_URL"); url != nil {
			t.Errorf("check step %v has its own TEST_DATABASE_URL %v", s["name"], url)
		}
	}
}
