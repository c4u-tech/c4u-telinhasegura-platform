package repoconfig

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The web image is built by `docker build` on its context and nothing else:
// the Flutter build is a stage of the Dockerfile, not a step that has to run
// before it. So no script builds ahead of the image, and the images job
// installs no Flutter.
func TestTheWebImageBuildsWithDockerAlone(t *testing.T) {
	dockerfile := read(t, "app/Dockerfile")
	for _, want := range []string{
		" AS build",
		"flutter build web --release --no-web-resources-cdn --dart-define=RUNTIME_CONFIG=true",
		"COPY --from=build ",
		"sha256sum -c",
	} {
		if !strings.Contains(dockerfile, want) {
			t.Errorf("app/Dockerfile lacks %q", want)
		}
	}
	if strings.Contains(dockerfile, "COPY build/web") {
		t.Error("app/Dockerfile still copies a build made outside the image")
	}
	if _, err := os.Stat(filepath.Join(Root(), "app", "deploy", "prebuild.sh")); err == nil {
		t.Error("app/deploy/prebuild.sh still exists")
	}
	if strings.Contains(read(t, "scripts/publish-image.sh"), "prebuild") {
		t.Error("scripts/publish-image.sh still runs a step before the image build")
	}
	ci := mustYAML(t, ".github/workflows/ci.yml")
	steps, _ := Dig(ci, "jobs", "images", "steps").([]any)
	for _, s := range steps {
		if uses, _ := Dig(s, "uses").(string); strings.HasPrefix(uses, "subosito/flutter-action@") {
			t.Error("the images job still installs Flutter")
		}
	}
	// A build left by a local `flutter build` must not reach the image.
	if !regexp.MustCompile(`(?m)^build$`).MatchString(read(t, "app/.dockerignore")) {
		t.Error("app/.dockerignore does not exclude build")
	}
}

// One Flutter version builds the app everywhere: the workflows that test
// and release it, and the image that serves it.
func TestOneFlutterVersionEverywhere(t *testing.T) {
	inImage := regexp.MustCompile(`(?m)^ARG FLUTTER_VERSION=(\S+)$`).FindStringSubmatch(read(t, "app/Dockerfile"))
	if inImage == nil {
		t.Fatal("app/Dockerfile declares no ARG FLUTTER_VERSION")
	}
	found := 0
	for _, rel := range []string{".github/workflows/ci.yml", ".github/workflows/store.yml"} {
		for _, m := range regexp.MustCompile(`(?m)^\s*flutter-version:\s*(\S+)$`).FindAllStringSubmatch(read(t, rel), -1) {
			found++
			if m[1] != inImage[1] {
				t.Errorf("%s installs Flutter %s, the web image builds with %s", rel, m[1], inImage[1])
			}
		}
	}
	if found == 0 {
		t.Fatal("no workflow pins a Flutter version: the comparison checks nothing")
	}
}

// The app is served under a policy that allows scripts from its own origin
// only, so CanvasKit has to come from the image. The smoke test asks for
// it: a build without --no-web-resources-cdn would pass every other check
// and then fail in the browser.
func TestTheWebSmokeAsksForCanvasKit(t *testing.T) {
	if !strings.Contains(read(t, "scripts/static-smoke.sh"), "/canvaskit/canvaskit.wasm") {
		t.Error("scripts/static-smoke.sh does not ask the web image for /canvaskit/canvaskit.wasm")
	}
}

// The static profile is proved by the smoke test, on both images: the two
// probes, a standard output of JSON lines only, the trace ids of a valid
// traceparent, no query in url.path, and no line for a probe.
func TestTheStaticSmokeChecksTheProfile(t *testing.T) {
	body := read(t, "scripts/static-smoke.sh")
	for _, want := range []string{
		"/healthz", "/readyz", "traceparent: 00-", "trace_id", "span_id",
		"?x=1", "url.path", "jq -e",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("scripts/static-smoke.sh does not check %q", want)
		}
	}
}
