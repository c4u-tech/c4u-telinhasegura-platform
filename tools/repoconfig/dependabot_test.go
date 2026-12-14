package repoconfig

import (
	"slices"
	"testing"
)

// Every action is pinned by commit and every base image by digest, so a
// pin only moves when someone moves it: Dependabot proposes the moves. Its
// pull requests target dev and carry a title the pr-title check accepts.
func TestDependabotCoversActionsAndEveryImage(t *testing.T) {
	cfg := mustYAML(t, ".github/dependabot.yml")
	if got := Dig(cfg, "version"); got != 2 {
		t.Fatalf("dependabot version = %v, want 2", got)
	}
	updates, _ := Dig(cfg, "updates").([]any)
	dirs := map[string][]string{}
	for _, u := range updates {
		eco, _ := Dig(u, "package-ecosystem").(string)
		dir, _ := Dig(u, "directory").(string)
		dirs[eco] = append(dirs[eco], dir)
		if got := Dig(u, "target-branch"); got != "dev" {
			t.Errorf("%s %s: target-branch = %v, want dev", eco, dir, got)
		}
		if got := Dig(u, "schedule", "interval"); got != "weekly" {
			t.Errorf("%s %s: interval = %v, want weekly", eco, dir, got)
		}
		if got := Dig(u, "commit-message", "prefix"); got != "chore" {
			t.Errorf("%s %s: commit-message prefix = %v, want chore, a type pr-title accepts", eco, dir, got)
		}
	}
	if got := dirs["github-actions"]; !slices.Equal(got, []string{"/"}) {
		t.Errorf("github-actions directories = %v, want [/]", got)
	}
	docker := dirs["docker"]
	slices.Sort(docker)
	if want := []string{"/app", "/backend", "/deploy/backup", "/site"}; !slices.Equal(docker, want) {
		t.Errorf("docker directories = %v, want %v: one per Dockerfile", docker, want)
	}
	// The Postgres the observability check starts is a compose file's image,
	// which the docker ecosystem does not read.
	if got := dirs["docker-compose"]; !slices.Equal(got, []string{"/deploy/check"}) {
		t.Errorf("docker-compose directories = %v, want [/deploy/check]", got)
	}
	if len(dirs) != 3 {
		t.Errorf("ecosystems = %v, want only github-actions, docker and docker-compose", dirs)
	}
}

// The backup image carries the client tools of the Postgres major that
// production runs: a newer major is a decision, not an update.
func TestDependabotLeavesTheBackupPostgresMajorAlone(t *testing.T) {
	cfg := mustYAML(t, ".github/dependabot.yml")
	updates, _ := Dig(cfg, "updates").([]any)
	for _, u := range updates {
		if Dig(u, "package-ecosystem") != "docker" || Dig(u, "directory") != "/deploy/backup" {
			continue
		}
		ignores, _ := Dig(u, "ignore").([]any)
		for _, i := range ignores {
			if Dig(i, "dependency-name") == "postgres" && slices.Equal(strs(t, Dig(i, "update-types")), []string{"version-update:semver-major"}) {
				return
			}
		}
		t.Fatalf("the backup image does not ignore Postgres major updates: %v", ignores)
	}
	t.Fatal("no docker entry for /deploy/backup")
}
