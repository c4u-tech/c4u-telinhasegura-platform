package repoconfig

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDockerUser answers `image inspect` with $FAKE_USER, the way
// `docker image inspect -f '{{.Config.User}}'` prints the image user.
const fakeDockerUser = `#!/bin/sh
if [ "$1 $2" = "image inspect" ]; then
  echo "$FAKE_USER"
  exit 0
fi
exit 1
`

func runImageUser(t *testing.T, user string) (string, error) {
	t.Helper()
	bin := t.TempDir()
	tree(t, bin, map[string]string{"docker": fakeDockerUser})
	if err := os.Chmod(filepath.Join(bin, "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", filepath.Join(Root(), "scripts", "image-user.sh"), "an-image")
	cmd.Dir = Root()
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE_USER="+user)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// A cluster that requires a non-root user can only verify a user declared by
// number: a name is resolved inside the image, where nothing checks it.
func TestImageUserMustBeANonRootNumber(t *testing.T) {
	for _, user := range []string{"101", "65532", "65532:65532", "101:0"} {
		if out, err := runImageUser(t, user); err != nil {
			t.Errorf("user %q: refused: %v\n%s", user, err, out)
		}
	}
	for _, user := range []string{"", "0", "0:0", "root", "root:root", "nonroot", "nonroot:nonroot", "65532:nonroot", "nginx", "01"} {
		out, err := runImageUser(t, user)
		if err == nil {
			t.Errorf("user %q: accepted", user)
			continue
		}
		if !strings.Contains(out, "'"+user+"'") {
			t.Errorf("user %q: the message does not name it: %s", user, out)
		}
	}
}

func TestSmokeScriptsCheckTheImageUser(t *testing.T) {
	for _, name := range []string{"image-smoke.sh", "static-smoke.sh"} {
		body, err := os.ReadFile(filepath.Join(Root(), "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), `scripts/image-user.sh "$image"`) && !strings.Contains(string(body), `/image-user.sh" "$image"`) {
			t.Errorf("%s does not run scripts/image-user.sh on the image", name)
		}
	}
}
