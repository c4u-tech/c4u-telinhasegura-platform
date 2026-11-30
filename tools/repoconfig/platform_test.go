package repoconfig

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// Staging runs on a platform that builds, checks and publishes each image
// itself and then deploys it, through a reusable workflow. A push to stg
// calls it once per service, after the whole gate; nothing else does.
func TestStagingGoesThroughThePlatformPipeline(t *testing.T) {
	ci := mustYAML(t, ".github/workflows/ci.yml")
	job := Dig(ci, "jobs", "platform")
	if job == nil {
		t.Fatal("ci.yml has no platform job")
	}
	if got := strs(t, Dig(job, "needs")); !reflect.DeepEqual(got, []string{"ci-ok"}) {
		t.Errorf("platform needs %v, want [ci-ok]", got)
	}
	// The same shape as the deploy job: ci-ok's own needs are skipped on a
	// push, so success() would never let this job run.
	wantIf := "${{ !cancelled() && needs.ci-ok.result == 'success' && github.event_name == 'push' && github.ref_name == 'stg' }}"
	if got := Dig(job, "if"); got != wantIf {
		t.Errorf("platform if = %v, want %s", got, wantIf)
	}
	if got := Dig(job, "strategy", "fail-fast"); got != false {
		t.Errorf("platform fail-fast = %v, want false: one service failing must not cancel the others", got)
	}
	include, _ := Dig(job, "strategy", "matrix", "include").([]any)
	got := map[string]string{}
	for _, e := range include {
		c, _ := Dig(e, "component").(string)
		ctx, _ := Dig(e, "context").(string)
		got[c] = ctx
	}
	if want := map[string]string{"api": "backend", "web": "app", "site": "site"}; !reflect.DeepEqual(got, want) {
		t.Errorf("platform matrix = %v, want %v", got, want)
	}
	if got := Dig(job, "permissions"); !reflect.DeepEqual(got, map[string]any{"contents": "read", "packages": "write", "id-token": "write"}) {
		t.Errorf("platform permissions %v, want contents read, packages write and id-token write", got)
	}
	uses, _ := Dig(job, "uses").(string)
	if !regexp.MustCompile(`^c4u-tech/c4u-workflows-lib/\.github/workflows/build-image\.yml@[0-9a-f]{40}$`).MatchString(uses) {
		t.Errorf("platform uses %q, want the build workflow pinned by commit SHA", uses)
	}
	for k, want := range map[string]string{
		"context": "${{ matrix.context }}",
		"image":   "ghcr.io/c4u-tech/telinhasegura-${{ matrix.component }}",
		// Not the bare SHA: that tag is the one the images job publishes
		// and the production deploy resolves.
		"tag":                          "stg-${{ github.sha }}",
		"build_args":                   "VERSION=${{ github.sha }}",
		"service":                      "telinhasegura-${{ matrix.component }}",
		"env":                          "stg",
		"state_repository":             "${{ vars.DEPLOY_STATE_REPOSITORY }}",
		"deploy_request_app_client_id": "${{ vars.DEPLOY_REQUEST_APP_CLIENT_ID }}",
	} {
		if got := Dig(job, "with", k); got != want {
			t.Errorf("platform with.%s = %v, want %s", k, got, want)
		}
	}
	// Off, the push still builds, checks and publishes, and asks for no
	// deploy: only the exact word turns it on.
	if got := Dig(job, "with", "deploy"); got != "${{ vars.PLATFORM_DEPLOY_STG == 'true' }}" {
		t.Errorf("platform with.deploy = %v, want the PLATFORM_DEPLOY_STG switch", got)
	}
	// The one secret it needs, by name: never the whole set.
	if got := Dig(job, "secrets"); !reflect.DeepEqual(got, map[string]any{"deploy_request_app_private_key": "${{ secrets.DEPLOY_REQUEST_APP_PRIVATE_KEY }}"}) {
		t.Errorf("platform secrets = %v, want only the deploy request key, by name", got)
	}
}

// A reusable workflow called at job level runs with the caller's token and
// secrets, so it is pinned like any action. A local one (./) is this
// repository at the same commit.
func TestEveryCalledWorkflowIsPinnedBySHA(t *testing.T) {
	for _, rel := range []string{".github/workflows/ci.yml", ".github/workflows/deploy.yml", ".github/workflows/release.yml", ".github/workflows/rollout.yml", ".github/workflows/store.yml", ".github/workflows/store-metadata.yml"} {
		jobs, _ := Dig(mustYAML(t, rel), "jobs").(map[string]any)
		for name, job := range jobs {
			uses, ok := Dig(job, "uses").(string)
			if !ok || strings.HasPrefix(uses, "./") {
				continue
			}
			if !actionPinned(uses) {
				t.Errorf("%s job %s: %q is not pinned by commit SHA", rel, name, uses)
			}
		}
	}
}
