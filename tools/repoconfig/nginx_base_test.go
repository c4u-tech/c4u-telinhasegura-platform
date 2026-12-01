package repoconfig

import (
	"regexp"
	"strings"
	"testing"
)

// The web and site images are built on the official nginx image, which gets
// a security release when nginx does, and are made unprivileged here: a
// numbered user, and no path nginx writes outside /tmp. The same lines in
// both Dockerfiles, so one cannot drift from the other.
func TestTheNginxImagesAreUnprivilegedOnTheOfficialBase(t *testing.T) {
	from := regexp.MustCompile(`(?m)^FROM nginx:[0-9.]+-alpine@sha256:[0-9a-f]{64}$`)
	var setup []string
	for _, rel := range []string{"app/Dockerfile", "site/Dockerfile"} {
		body := read(t, rel)
		if !from.MatchString(body) {
			t.Errorf("%s: no FROM nginx:<version>-alpine pinned by digest", rel)
		}
		if strings.Contains(body, "nginx-unprivileged") {
			t.Errorf("%s still names the unprivileged variant", rel)
		}
		last := body[strings.LastIndex(body, "\nFROM "):]
		if !regexp.MustCompile(`(?m)^USER 101$`).MatchString(last) {
			t.Errorf("%s: the served stage does not end up as USER 101", rel)
		}
		for _, want := range []string{
			// The base is rebuilt less often than its packages are fixed.
			`apk upgrade --no-cache`,
			`/^user  nginx;/d`,
			`pid /tmp/nginx.pid;`,
			`client_body_temp_path /tmp/client_temp;`,
			`proxy_temp_path /tmp/proxy_temp;`,
			`fastcgi_temp_path /tmp/fastcgi_temp;`,
			`uwsgi_temp_path /tmp/uwsgi_temp;`,
			`scgi_temp_path /tmp/scgi_temp;`,
		} {
			if !strings.Contains(last, want) {
				t.Errorf("%s: the served stage lacks %q", rel, want)
			}
		}
		// From the comment that opens the block to the USER line.
		start := strings.Index(last, "# Unprivileged:")
		end := strings.Index(last, "\nUSER 101\n")
		if start < 0 || end < start {
			t.Errorf("%s: no block from \"# Unprivileged:\" to USER 101", rel)
			continue
		}
		setup = append(setup, last[start:end])
	}
	if len(setup) == 2 && setup[0] != setup[1] {
		t.Errorf("the unprivileged setup differs between app/Dockerfile and site/Dockerfile:\n%s\n---\n%s", setup[0], setup[1])
	}
}
