package repoconfig

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "init.defaultBranch=dev"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func head(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatalf("git rev-parse: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// commitAndTag adds one commit and, when tags are given, points them at it.
func commitAndTag(t *testing.T, dir, msg string, tags ...string) string {
	t.Helper()
	git(t, dir, "commit", "--allow-empty", "-m", msg)
	for _, tag := range tags {
		git(t, dir, "tag", tag)
	}
	return head(t, dir)
}

func runStoreTag(t *testing.T, dir string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{filepath.Join(Root(), "scripts", "store-tag.sh")}, args...)...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func storeTagRepo(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init")
	return dir, commitAndTag(t, dir, "chore: start", "app-v0.1.0")
}

func wantStoreTag(t *testing.T, dir, before, after, want string) {
	t.Helper()
	out, stderr, err := runStoreTag(t, dir, before, after)
	if err != nil {
		t.Fatalf("store-tag.sh: %v\n%s", err, stderr)
	}
	if out != want {
		t.Errorf("store-tag.sh printed %q, want %q", out, want)
	}
}

// A push to prd brings a range of commits. The app version to send to the
// stores is the app tag that range brought, and an earlier one is not sent
// again.
func TestStoreTagIsTheAppTagThePushBrought(t *testing.T) {
	dir, before := storeTagRepo(t)
	commitAndTag(t, dir, "feat: one")
	after := commitAndTag(t, dir, "chore(release): release app 0.2.0", "app-v0.2.0")
	wantStoreTag(t, dir, before, after, "app-v0.2.0\n")
}

func TestStoreTagPicksTheHighestVersionOfTwo(t *testing.T) {
	dir, before := storeTagRepo(t)
	commitAndTag(t, dir, "chore(release): release app 0.9.0", "app-v0.9.0")
	after := commitAndTag(t, dir, "chore(release): release app 0.10.0", "app-v0.10.0")
	wantStoreTag(t, dir, before, after, "app-v0.10.0\n")
}

func TestStoreTagPrintsNothingWithoutAnAppTag(t *testing.T) {
	dir, before := storeTagRepo(t)
	after := commitAndTag(t, dir, "fix: no release")
	wantStoreTag(t, dir, before, after, "")
}

// A backend release, or a tag that only looks like an app release, sends
// nothing to the stores.
func TestStoreTagIgnoresOtherTags(t *testing.T) {
	dir, before := storeTagRepo(t)
	after := commitAndTag(t, dir, "chore(release): release backend 0.5.0", "backend-v0.5.0", "app-v0.2.0-rc1", "app-vnext")
	wantStoreTag(t, dir, before, after, "")
}

// A tag on a commit the push did not bring is not part of it.
func TestStoreTagIgnoresATagOutsideTheRange(t *testing.T) {
	dir, before := storeTagRepo(t)
	after := commitAndTag(t, dir, "fix: on prd")
	git(t, dir, "checkout", "-q", "-b", "side", before)
	commitAndTag(t, dir, "chore(release): release app 0.2.0", "app-v0.2.0")
	wantStoreTag(t, dir, before, after, "")
}

func TestStoreTagRefusesBadArgs(t *testing.T) {
	dir, before := storeTagRepo(t)
	zeros := strings.Repeat("0", 40)
	for name, args := range map[string][]string{
		"no arguments":       {},
		"one argument":       {before},
		"a branch name":      {"dev", before},
		"an option":          {"--all", before},
		"no previous commit": {zeros, before},
		"an unknown commit":  {strings.Repeat("a", 40), before},
	} {
		out, _, err := runStoreTag(t, dir, args...)
		exit, ok := err.(*exec.ExitError)
		if !ok || exit.ExitCode() != 2 {
			t.Errorf("%s: err = %v, want exit 2", name, err)
		}
		if out != "" {
			t.Errorf("%s: printed %q, want nothing", name, out)
		}
	}
}
