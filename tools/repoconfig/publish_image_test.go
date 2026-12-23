package repoconfig

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDocker logs every call.
const fakeDocker = `#!/bin/sh
echo "docker $*" >> "$FAKE_LOG"
`

func runPublish(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	bin := t.TempDir()
	tree(t, bin, map[string]string{"docker": fakeDocker})
	if err := os.Chmod(filepath.Join(bin, "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(bin, "log")
	cmd := exec.Command("sh", append([]string{filepath.Join(Root(), "scripts", "publish-image.sh")}, args...)...)
	cmd.Dir = Root()
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE_LOG="+log)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	calls, _ := os.ReadFile(log)
	if err != nil {
		return string(out), stderr.String() + string(calls), err
	}
	return strings.TrimSpace(string(out)), string(calls), nil
}

const rev = "0123456789abcdef0123456789abcdef01234567"

func TestPublishBuildsWithTheRevisionAndNoSecret(t *testing.T) {
	_, calls, err := runPublish(t, "build", "site", rev)
	if err != nil {
		t.Fatalf("build: %v\n%s", err, calls)
	}
	want := "docker build --build-arg VERSION=" + rev +
		" --label org.opencontainers.image.revision=" + rev +
		" --label org.opencontainers.image.source=https://github.com/c4u-tech/c4u-telinhasegura-platform" +
		" -t telinhasegura-site:smoke site"
	if !strings.Contains(calls, want) {
		t.Errorf("calls lack %q:\n%s", want, calls)
	}
	if n := strings.Count(calls, "--build-arg"); n != 1 {
		t.Errorf("%d build arguments, want only VERSION", n)
	}
}

// It only builds: reuse and push, like any other step or component, are
// refused before Docker is called.
func TestPublishRefusesBadArguments(t *testing.T) {
	for _, args := range [][]string{{"build", "db", rev}, {"build", "backup", rev}, {"reuse", "site", rev}, {"push", "site", rev}, {"build", "site", "HEAD"}, {"deploy", "site", rev}, {"build", "site"}} {
		if _, calls, err := runPublish(t, args...); err == nil || strings.Contains(calls, "docker ") {
			t.Errorf("%v: err %v, want a refusal before any docker call:\n%s", args, err, calls)
		}
	}
}
