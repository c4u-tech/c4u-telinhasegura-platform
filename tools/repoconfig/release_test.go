package repoconfig

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

const botToken = "${{ steps.app-token.outputs.token || github.token }}"

var sha40 = regexp.MustCompile(`^[0-9a-f]{40}$`)

// One component per package, tags carry it.
func TestReleasePleaseHasAnAppAndABackendComponent(t *testing.T) {
	cfg := mustJSON(t, "release-please-config.json")
	if cfg["include-component-in-tag"] != true {
		t.Error("include-component-in-tag must be true")
	}
	if cfg["separate-pull-requests"] != true {
		t.Error("separate-pull-requests must be true")
	}
	if s, _ := cfg["bootstrap-sha"].(string); !sha40.MatchString(s) {
		t.Errorf("bootstrap-sha = %q, want a full commit SHA", s)
	}
	pkgs, _ := cfg["packages"].(map[string]any)
	want := map[string][2]string{"app": {"dart", "app"}, "backend": {"go", "backend"}}
	if len(pkgs) != len(want) {
		t.Fatalf("packages = %v, want exactly app and backend", pkgs)
	}
	for path, w := range want {
		if got := Dig(pkgs, path, "release-type"); got != w[0] {
			t.Errorf("%s release-type = %v, want %s", path, got, w[0])
		}
		if got := Dig(pkgs, path, "component"); got != w[1] {
			t.Errorf("%s component = %v, want %s", path, got, w[1])
		}
	}
	// Every release PR bumps a version here, so only the shape is pinned.
	man := mustJSON(t, ".release-please-manifest.json")
	if len(man) != len(want) {
		t.Fatalf("manifest = %v, want exactly app and backend", man)
	}
	for path := range want {
		if v, _ := man[path].(string); !semver.MatchString(v) {
			t.Errorf("manifest %s = %v, want a version such as 0.1.0", path, man[path])
		}
	}
}

// These folders hold tooling and tests that never ship in the installed app,
// so commits touching only them must not cut an app release.
func TestAppReleasesIgnoreTheAppsTooling(t *testing.T) {
	cfg := mustJSON(t, "release-please-config.json")
	pkgs, _ := cfg["packages"].(map[string]any)
	want := []string{
		"app/fastlane", "app/test", "app/store_screens", "app/tool", "app/deploy",
	}
	if got := strs(t, Dig(pkgs, "app", "exclude-paths")); !reflect.DeepEqual(got, want) {
		t.Errorf("app exclude-paths = %v, want %v", got, want)
	}
	if got := Dig(pkgs, "backend", "exclude-paths"); got != nil {
		t.Errorf("backend exclude-paths = %v, want none", got)
	}
}

var semver = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// One workflow, two moments: a push to dev cuts versions, a push to prd
// sends a new app version to the stores.
func TestReleaseWorkflowRunsOnPushesToDevAndPrd(t *testing.T) {
	wf := mustYAML(t, ".github/workflows/release.yml")
	on, _ := Dig(wf, "on").(map[string]any)
	if len(on) != 1 || on["push"] == nil {
		t.Fatalf("on = %v, want only push", on)
	}
	if got := strs(t, Dig(on, "push", "branches")); !reflect.DeepEqual(got, []string{"dev", "prd"}) {
		t.Errorf("push branches = %v, want [dev prd]", got)
	}
}

func TestReleaseJobsAskOnlyForWhatTheyUse(t *testing.T) {
	wf := mustYAML(t, ".github/workflows/release.yml")
	if top, ok := Dig(wf, "permissions").(map[string]any); !ok || len(top) != 0 {
		t.Errorf("top-level permissions = %v, want {}", Dig(wf, "permissions"))
	}
	jobs, _ := Dig(wf, "jobs").(map[string]any)
	for name, want := range map[string]map[string]any{
		"release":   {"contents": "write", "pull-requests": "write"},
		"store-tag": {"contents": "read"},
	} {
		if _, ok := jobs[name]; !ok {
			t.Errorf("job %s missing", name)
			continue
		}
		if got := Dig(jobs, name, "permissions"); !reflect.DeepEqual(got, want) {
			t.Errorf("job %s permissions = %v, want %v", name, got, want)
		}
	}
	if len(jobs) != 3 {
		t.Errorf("jobs = %d, want release, store-tag and store", len(jobs))
	}
}

func stepUsing(t *testing.T, job any, prefix string) map[string]any {
	t.Helper()
	steps, _ := Dig(job, "steps").([]any)
	for _, s := range steps {
		if uses, _ := Dig(s, "uses").(string); strings.HasPrefix(uses, prefix) {
			return s.(map[string]any)
		}
	}
	t.Fatalf("no step uses %s", prefix)
	return nil
}

// Versions are cut where the work lands: release-please keeps its release
// pull requests open on dev, and merging one tags the commit on dev.
func TestReleaseJobRunsReleasePleaseOnDev(t *testing.T) {
	wf := mustYAML(t, ".github/workflows/release.yml")
	job := Dig(wf, "jobs", "release")
	if got := Dig(job, "if"); got != "${{ github.ref_name == 'dev' }}" {
		t.Errorf("release if = %v, want only on dev", got)
	}
	step := stepUsing(t, job, "googleapis/release-please-action@")
	if step["id"] != "release" {
		t.Errorf("release-please step id = %v, want release", step["id"])
	}
	wantWith := map[string]any{
		"config-file":   "release-please-config.json",
		"manifest-file": ".release-please-manifest.json",
		"target-branch": "dev",
		"token":         botToken,
	}
	if got := Dig(step, "with"); !reflect.DeepEqual(got, wantWith) {
		t.Errorf("release-please with = %v, want %v", got, wantWith)
	}
	// Nothing downstream reads the release: the stores start from the push
	// to prd.
	if got := Dig(job, "outputs"); got != nil {
		t.Errorf("release outputs = %v, want none", got)
	}
}

// prd only ever receives commits that are already on dev and stg, so nothing
// flows back down.
func TestNothingMergesPrdBackDown(t *testing.T) {
	wf := mustYAML(t, ".github/workflows/release.yml")
	if Dig(wf, "jobs", "back-merge") != nil {
		t.Error("release.yml still has the back-merge job")
	}
	if _, err := os.Stat(filepath.Join(Root(), "scripts", "back-merge.sh")); err == nil {
		t.Error("scripts/back-merge.sh still exists")
	}
}

// release-please commits as the token's identity, so the
// token must come from a GitHub App (<app>[bot], exempt from the dco check),
// never from a personal access token.
func TestReleaseJobsMintTheTokenFromAGitHubApp(t *testing.T) {
	wf := mustYAML(t, ".github/workflows/release.yml")
	for _, name := range []string{"release"} {
		job := Dig(wf, "jobs", name)
		steps, _ := Dig(job, "steps").([]any)
		if len(steps) == 0 {
			t.Fatalf("job %s has no steps", name)
		}
		if first, _ := Dig(steps[0], "uses").(string); !strings.HasPrefix(first, "actions/create-github-app-token@") {
			t.Errorf("job %s: the app token step must come first, got %q", name, first)
		}
		step := stepUsing(t, job, "actions/create-github-app-token@")
		uses, _ := step["uses"].(string)
		if !sha40.MatchString(strings.TrimPrefix(uses, "actions/create-github-app-token@")) {
			t.Errorf("job %s: app token action %q is not pinned by a 40-char SHA", name, uses)
		}
		if step["id"] != "app-token" {
			t.Errorf("job %s: id = %v, want app-token", name, step["id"])
		}
		if step["if"] != "vars.RELEASE_APP_CLIENT_ID != ''" {
			t.Errorf("job %s: if = %v", name, step["if"])
		}
		want := map[string]any{
			"client-id":   "${{ vars.RELEASE_APP_CLIENT_ID }}",
			"private-key": "${{ secrets.RELEASE_APP_PRIVATE_KEY }}",
		}
		if got := Dig(step, "with"); !reflect.DeepEqual(got, want) {
			t.Errorf("job %s: with = %v, want %v", name, got, want)
		}
	}
}

// A push to prd that brings an app release tag sends that version to the
// stores. The tag is looked up in the commits the push brought, so a push
// with no app release sends nothing.
func TestAPushToPrdFindsTheAppTagItBrought(t *testing.T) {
	wf := mustYAML(t, ".github/workflows/release.yml")
	job := Dig(wf, "jobs", "store-tag")
	if got := Dig(job, "if"); got != "${{ github.ref_name == 'prd' }}" {
		t.Errorf("store-tag if = %v, want only on prd", got)
	}
	if got := Dig(job, "needs"); got != nil {
		t.Errorf("store-tag needs %v, want none: the release job is skipped on prd", got)
	}
	if got := Dig(job, "outputs", "tag"); got != "${{ steps.tag.outputs.tag }}" {
		t.Errorf("store-tag outputs.tag = %v", got)
	}
	checkout := stepUsing(t, job, "actions/checkout@")
	if got := Dig(checkout, "with", "fetch-depth"); got != 0 {
		t.Errorf("checkout fetch-depth = %v, want 0", got)
	}
	if got := Dig(checkout, "with", "fetch-tags"); got != true {
		t.Errorf("checkout fetch-tags = %v, want true", got)
	}
	steps, _ := Dig(job, "steps").([]any)
	var run map[string]any
	for _, s := range steps {
		if r, _ := Dig(s, "run").(string); strings.Contains(r, `sh scripts/store-tag.sh "$BEFORE" "$AFTER"`) {
			run = s.(map[string]any)
		}
	}
	if run == nil {
		t.Fatal(`no step runs sh scripts/store-tag.sh "$BEFORE" "$AFTER"`)
	}
	if run["id"] != "tag" {
		t.Errorf("the step id = %v, want tag", run["id"])
	}
	want := map[string]any{"BEFORE": "${{ github.event.before }}", "AFTER": "${{ github.sha }}"}
	if got := Dig(run, "env"); !reflect.DeepEqual(got, want) {
		t.Errorf("the step env = %v, want %v", got, want)
	}
}

func TestReleaseCallsStoreForANewAppVersion(t *testing.T) {
	wf := mustYAML(t, ".github/workflows/release.yml")
	job := Dig(wf, "jobs", "store")
	if got := strs(t, Dig(job, "needs")); !reflect.DeepEqual(got, []string{"store-tag"}) {
		t.Errorf("store needs %v, want [store-tag]", got)
	}
	if got := Dig(job, "if"); got != "${{ needs.store-tag.outputs.tag != '' }}" {
		t.Errorf("store if = %v", got)
	}
	if got := Dig(job, "uses"); got != "./.github/workflows/store.yml" {
		t.Errorf("store uses %v", got)
	}
	if got := Dig(job, "with", "tag"); got != "${{ needs.store-tag.outputs.tag }}" {
		t.Errorf("store with.tag = %v", got)
	}
	// The store secrets live in environments, and a called workflow's jobs
	// receive environment secrets only when the caller inherits secrets.
	if Dig(job, "secrets") != "inherit" {
		t.Errorf("store secrets = %v, want inherit", Dig(job, "secrets"))
	}
	if got := Dig(job, "permissions"); !reflect.DeepEqual(got, map[string]any{"contents": "read", "id-token": "write"}) {
		t.Errorf("store permissions = %v", got)
	}
}

// Only the release job queues behind itself: the store job may wait days
// for approval and must not hold back later pushes.
func TestReleaseConcurrencyCoversOnlyTheReleaseJob(t *testing.T) {
	wf := mustYAML(t, ".github/workflows/release.yml")
	if got, ok := wf["concurrency"]; ok {
		t.Errorf("workflow-level concurrency = %v, want none", got)
	}
	want := map[string]any{"group": "release", "cancel-in-progress": false}
	if got := Dig(wf, "jobs", "release", "concurrency"); !reflect.DeepEqual(got, want) {
		t.Errorf("job release concurrency = %v, want %v", got, want)
	}
	for _, name := range []string{"store-tag", "store"} {
		if got := Dig(wf, "jobs", name, "concurrency"); got != nil {
			t.Errorf("%s job concurrency = %v, want none", name, got)
		}
	}
}
