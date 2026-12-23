package repoconfig

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// platformComponents maps each service to its build context.
var platformComponents = map[string]string{"api": "backend", "web": "app", "site": "site"}

const platformLib = `^c4u-tech/c4u-workflows-lib/\.github/workflows/%s\.yml@[0-9a-f]{40}$`

// From this version on, a deploy request carries the calling job's identity
// token, which the state repository checks to learn where the request came from.
const pipelineCommit = "6250e1356192a2257d2db508aa9436d08c1e291e" // v3.0.0

// Staging runs on a platform that builds, checks and publishes each image
// itself and then deploys it, through a reusable workflow. A push to stg
// calls it once per service, after the whole gate; nothing else does. One
// job per service, because the observability check needs each digest and a
// matrix job returns only one.
func TestStagingGoesThroughThePlatformPipeline(t *testing.T) {
	ci := mustYAML(t, ".github/workflows/ci.yml")
	if Dig(ci, "jobs", "platform") != nil {
		t.Error("ci.yml still has the matrix platform job, want one platform-<service> job each")
	}
	buildPin := regexp.MustCompile(fmt.Sprintf(platformLib, "build-image"))
	for comp, ctx := range platformComponents {
		name := "platform-" + comp
		job := Dig(ci, "jobs", name)
		if job == nil {
			t.Errorf("ci.yml has no %s job", name)
			continue
		}
		if got := strs(t, Dig(job, "needs")); !reflect.DeepEqual(got, []string{"ci-ok"}) {
			t.Errorf("%s needs %v, want [ci-ok]", name, got)
		}
		// ci-ok's own needs are skipped on a push, so success() would never let
		// this job run.
		wantIf := "${{ !cancelled() && needs.ci-ok.result == 'success' && github.event_name == 'push' && github.ref_name == 'stg' }}"
		if got := Dig(job, "if"); got != wantIf {
			t.Errorf("%s if = %v, want %s", name, got, wantIf)
		}
		if Dig(job, "strategy") != nil {
			t.Errorf("%s has a strategy, want a plain job", name)
		}
		// attestations: write signs the provenance the reuse check reads.
		if got := Dig(job, "permissions"); !reflect.DeepEqual(got, map[string]any{"contents": "read", "packages": "write", "id-token": "write", "attestations": "write"}) {
			t.Errorf("%s permissions %v, want contents read, packages write, id-token write and attestations write", name, got)
		}
		uses, _ := Dig(job, "uses").(string)
		if !buildPin.MatchString(uses) {
			t.Errorf("%s uses %q, want the build workflow pinned by commit SHA", name, uses)
		}
		if !strings.HasSuffix(uses, "@"+pipelineCommit) {
			t.Errorf("%s uses %q, want the version whose deploy request proves its origin (%s)", name, uses, pipelineCommit)
		}
		for k, want := range map[string]string{
			"context": ctx,
			"image":   "ghcr.io/c4u-tech/telinhasegura-" + comp,
			// The tag names the environment the image was built for.
			"tag":                          "stg-${{ github.sha }}",
			"reuse_paths":                  ctx,
			"service":                      "telinhasegura-" + comp,
			"env":                          "stg",
			"state_repository":             "${{ vars.DEPLOY_STATE_REPOSITORY }}",
			"deploy_request_app_client_id": "${{ vars.DEPLOY_REQUEST_APP_CLIENT_ID }}",
			// Off, the push still builds, checks and publishes, and asks for
			// no deploy: only the exact word turns it on.
			"deploy": "${{ vars.PLATFORM_DEPLOY_STG == 'true' }}",
		} {
			if got := Dig(job, "with", k); got != want {
				t.Errorf("%s with.%s = %v, want %s", name, k, got, want)
			}
		}
		if got := Dig(job, "with", "build_args"); got != nil {
			t.Errorf("%s with.build_args = %v, want none: the version is no build input", name, got)
		}
		// The one secret it needs, by name: never the whole set.
		if got := Dig(job, "secrets"); !reflect.DeepEqual(got, map[string]any{"deploy_request_app_private_key": "${{ secrets.DEPLOY_REQUEST_APP_PRIVATE_KEY }}"}) {
			t.Errorf("%s secrets = %v, want only the deploy request key, by name", name, got)
		}
	}
}

// Each built image is checked against the observability standard, by its
// digest. The check only reads the package, and it runs beside the staging
// deploy, which never waits for it: it is not part of ci-ok either.
func TestEveryPlatformImageIsCheckedForObservability(t *testing.T) {
	ci := mustYAML(t, ".github/workflows/ci.yml")
	buildPin := regexp.MustCompile(fmt.Sprintf(platformLib, "build-image"))
	checkPin := regexp.MustCompile(fmt.Sprintf(platformLib, "check-observability"))
	for comp := range platformComponents {
		name := "observability-" + comp
		build := "platform-" + comp
		job := Dig(ci, "jobs", name)
		if job == nil {
			t.Errorf("ci.yml has no %s job", name)
			continue
		}
		if got := strs(t, Dig(job, "needs")); !reflect.DeepEqual(got, []string{build}) {
			t.Errorf("%s needs %v, want [%s]", name, got, build)
		}
		// The build job sits behind jobs a push skips, and a skipped job
		// anywhere up the chain skips a dependent that has no condition.
		wantIf := "${{ !cancelled() && needs." + build + ".result == 'success' }}"
		if got := Dig(job, "if"); got != wantIf {
			t.Errorf("%s if = %v, want %s", name, got, wantIf)
		}
		if got := Dig(job, "permissions"); !reflect.DeepEqual(got, map[string]any{"contents": "read", "packages": "read", "id-token": "write"}) {
			t.Errorf("%s permissions %v, want contents read, packages read and id-token write", name, got)
		}
		uses, _ := Dig(job, "uses").(string)
		if !checkPin.MatchString(uses) {
			t.Errorf("%s uses %q, want the check workflow pinned by commit SHA", name, uses)
		}
		buildUses, _ := Dig(ci, "jobs", build, "uses").(string)
		if checkPin.MatchString(uses) && buildPin.MatchString(buildUses) && uses[strings.Index(uses, "@"):] != buildUses[strings.Index(buildUses, "@"):] {
			t.Errorf("%s and %s are pinned to different library commits", name, build)
		}
		for k, want := range map[string]string{
			"image":   "ghcr.io/c4u-tech/telinhasegura-" + comp + "@${{ needs." + build + ".outputs.digest }}",
			"service": "telinhasegura-" + comp,
		} {
			if got := Dig(job, "with", k); got != want {
				t.Errorf("%s with.%s = %v, want %s", name, k, got, want)
			}
		}
		if comp == "api" {
			if got := Dig(job, "with", "request_path"); got != "/v1/version" {
				t.Errorf("%s request_path = %v, want /v1/version", name, got)
			}
			if got := Dig(job, "with", "compose_file"); got != "deploy/check/compose.yaml" {
				t.Errorf("%s compose_file = %v, want deploy/check/compose.yaml", name, got)
			}
			if got := Dig(job, "with", "profile"); got != nil {
				t.Errorf("%s profile = %v, want the default service profile", name, got)
			}
			env, _ := Dig(job, "with", "env").(string)
			// SHUTDOWN_DELAY_SECONDS is read by the backend from the shutdown
			// change onward: not dead, do not delete it.
			for _, line := range []string{"DATABASE_URL=", "APP_BASE_URL=", "STAFF_MFA_REQUIRED=false", "SHUTDOWN_DELAY_SECONDS=0"} {
				if !strings.Contains(env, line) {
					t.Errorf("%s env lacks %s", name, line)
				}
			}
			if !strings.Contains(env, "@postgres:5432/") {
				t.Errorf("%s env DATABASE_URL does not reach the compose postgres service", name)
			}
			continue
		}
		if got := Dig(job, "with", "profile"); got != "static" {
			t.Errorf("%s profile = %v, want static", name, got)
		}
		// The web image refuses to start without an API origin (render-config.sh),
		// so the check gives it the values the repository's static smoke test uses;
		// the site image needs none.
		wantEnv := map[string]any{"web": "API_BASE_URL=https://api.test\nGOOGLE_CLIENT_ID=g1\n", "site": nil}[comp]
		if got := Dig(job, "with", "env"); got != wantEnv {
			t.Errorf("%s env = %q, want %q", name, got, wantEnv)
		}
		if got := Dig(job, "with", "request_path"); got != "/" {
			t.Errorf("%s request_path = %v, want /", name, got)
		}
	}
	// The gate never waits for the checks.
	for _, n := range strs(t, Dig(ci, "jobs", "ci-ok", "needs")) {
		if strings.HasPrefix(n, "observability-") {
			t.Errorf("ci-ok waits for %s", n)
		}
	}
}

// The compose file the API check starts holds a Postgres pinned by digest,
// with a healthcheck so the check waits for it.
func TestObservabilityCheckComposeStartsPinnedPostgres(t *testing.T) {
	compose := mustYAML(t, "deploy/check/compose.yaml")
	image, _ := Dig(compose, "services", "postgres", "image").(string)
	if !regexp.MustCompile(`^postgres:19@sha256:[0-9a-f]{64}$`).MatchString(image) {
		t.Errorf("compose postgres image = %q, want postgres:19 pinned by digest", image)
	}
	if Dig(compose, "services", "postgres", "healthcheck") == nil {
		t.Error("compose postgres has no healthcheck: --wait would not wait for it")
	}
}

// A reusable workflow called at job level runs with the caller's token and
// secrets, so it is pinned like any action. A local one (./) is this
// repository at the same commit.
func TestEveryCalledWorkflowIsPinnedBySHA(t *testing.T) {
	for _, rel := range []string{".github/workflows/ci.yml", ".github/workflows/release.yml", ".github/workflows/rollout.yml", ".github/workflows/store.yml", ".github/workflows/store-metadata.yml"} {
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

// The commit a push to stg carries is marked proven only after every image
// was built, published and checked for observability: the prd rule requires
// that status, so a commit staging never ran cannot reach prd. The job has no
// always(): any service that fails leaves the commit unmarked. It writes the
// status and nothing else.
func TestStagingMarksTheCommitProven(t *testing.T) {
	ci := mustYAML(t, ".github/workflows/ci.yml")
	job := Dig(ci, "jobs", "stg-proven")
	if job == nil {
		t.Fatal("ci.yml has no stg-proven job")
	}
	want := []string{"platform-api", "platform-web", "platform-site", "observability-api", "observability-web", "observability-site"}
	if got := strs(t, Dig(job, "needs")); !reflect.DeepEqual(got, want) {
		t.Errorf("stg-proven needs %v, want %v", got, want)
	}
	cond, _ := Dig(job, "if").(string)
	if strings.Contains(cond, "always()") {
		t.Errorf("stg-proven if = %q, want no always(): a failed service must leave the commit unmarked", cond)
	}
	// Every job it needs sits behind jobs a push skips, so the condition names
	// each result instead of relying on the implicit success().
	for _, need := range want {
		if piece := "needs." + need + ".result == 'success'"; !strings.Contains(cond, piece) {
			t.Errorf("stg-proven if = %q, want it to require %s", cond, piece)
		}
	}
	for _, piece := range []string{"!cancelled()", "github.event_name == 'push'", "github.ref_name == 'stg'"} {
		if !strings.Contains(cond, piece) {
			t.Errorf("stg-proven if = %q, want it to hold %s", cond, piece)
		}
	}
	// The platform jobs succeed without deploying while the staging deploy is
	// switched off, so the mark also waits for the switch: no deploy, no proof.
	if piece := "vars.PLATFORM_DEPLOY_STG == 'true'"; !strings.Contains(cond, piece) {
		t.Errorf("stg-proven if = %q, want it to hold %s: a commit staging never ran is not proven", cond, piece)
	}
	if strings.Contains(cond, "||") {
		t.Errorf("stg-proven if = %q, want every condition joined by &&", cond)
	}
	if got := Dig(job, "permissions"); !reflect.DeepEqual(got, map[string]any{"statuses": "write"}) {
		t.Errorf("stg-proven permissions = %v, want only statuses: write", got)
	}
	if Dig(job, "uses") != nil {
		t.Error("stg-proven calls a workflow, want its own single step")
	}
	steps, _ := Dig(job, "steps").([]any)
	if len(steps) != 1 {
		t.Fatalf("stg-proven has %d steps, want 1", len(steps))
	}
	run, _ := Dig(steps[0], "run").(string)
	for _, piece := range []string{"statuses/$GITHUB_SHA", "state=success", "context=stg-proven"} {
		if !strings.Contains(run, piece) {
			t.Errorf("stg-proven step does not carry %q:\n%s", piece, run)
		}
	}
	if Dig(steps[0], "env", "GH_TOKEN") != "${{ github.token }}" {
		t.Errorf("stg-proven GH_TOKEN = %v, want the job's own token", Dig(steps[0], "env", "GH_TOKEN"))
	}
}

const promotionCommit = "a0fe9a5e7187def8c303c57d4d68f4622738f1d9" // v2.1.0

// A push to prd asks the platform to promote each service, after the whole
// gate. The request names the service and nothing else: which image is
// promoted, and whether the request is accepted, is the state repository's
// decision. One variable turns the three requests on.
func TestAPushToPrdAsksForThePromotionOfEachService(t *testing.T) {
	ci := mustYAML(t, ".github/workflows/ci.yml")
	wantIf := "${{ !cancelled() && needs.ci-ok.result == 'success' && github.event_name == 'push' && github.ref_name == 'prd' && vars.PLATFORM_PROMOTE_PRD == 'true' }}"
	wantUses := "c4u-tech/c4u-workflows-lib/.github/workflows/request-promotion.yml@" + promotionCommit
	for comp := range platformComponents {
		name := "promote-" + comp
		job := Dig(ci, "jobs", name)
		if job == nil {
			t.Errorf("ci.yml has no %s job", name)
			continue
		}
		if got := strs(t, Dig(job, "needs")); !reflect.DeepEqual(got, []string{"ci-ok"}) {
			t.Errorf("%s needs %v, want [ci-ok]", name, got)
		}
		if got := Dig(job, "if"); got != wantIf {
			t.Errorf("%s if = %v, want %s", name, got, wantIf)
		}
		if got := Dig(job, "permissions"); !reflect.DeepEqual(got, map[string]any{"contents": "read", "id-token": "write"}) {
			t.Errorf("%s permissions %v, want contents read and id-token write", name, got)
		}
		if got := Dig(job, "uses"); got != wantUses {
			t.Errorf("%s uses %v, want %s", name, got, wantUses)
		}
		// The whole set: no image, digest or environment can ride along.
		wantWith := map[string]any{
			"service":                      "telinhasegura-" + comp,
			"state_repository":             "${{ vars.DEPLOY_STATE_REPOSITORY }}",
			"deploy_request_app_client_id": "${{ vars.DEPLOY_REQUEST_APP_CLIENT_ID }}",
		}
		if got := Dig(job, "with"); !reflect.DeepEqual(got, wantWith) {
			t.Errorf("%s with = %v, want %v", name, got, wantWith)
		}
		if got := Dig(job, "secrets"); !reflect.DeepEqual(got, map[string]any{"deploy_request_app_private_key": "${{ secrets.DEPLOY_REQUEST_APP_PRIVATE_KEY }}"}) {
			t.Errorf("%s secrets = %v, want only the deploy request key, by name", name, got)
		}
	}
}

// Beyond the gate and the promotion requests, a push to prd runs nothing:
// no job builds, publishes or deploys. A new job in ci.yml has to say here
// what it does on that push.
func TestAPushToPrdOnlyRunsTheGateAndAsksForThePromotion(t *testing.T) {
	ci := mustYAML(t, ".github/workflows/ci.yml")
	const (
		gate      = "gate"      // runs on prd and changes nothing
		prOnly    = "pr"        // runs on pull requests only
		stgOnly   = "stg"       // runs on a push to stg only
		afterStg  = "after stg" // needs a job that runs on stg only
		promotion = "promotion" // asks the platform to promote
	)
	want := map[string]string{
		"affected": gate, "check": gate, "fastlane": gate, "ci-ok": gate,
		"pr-title": prOnly, "dco": prOnly, "images": prOnly,
		"platform-api": stgOnly, "platform-web": stgOnly, "platform-site": stgOnly, "stg-proven": stgOnly,
		"observability-api": afterStg, "observability-web": afterStg, "observability-site": afterStg,
		"promote-api": promotion, "promote-web": promotion, "promote-site": promotion,
	}
	jobs, _ := Dig(ci, "jobs").(map[string]any)
	for name, job := range jobs {
		cond, _ := Dig(job, "if").(string)
		ok := false
		switch want[name] {
		case gate:
			ok = Dig(job, "uses") == nil && Dig(job, "permissions") == nil
		case prOnly:
			ok = cond == "github.event_name == 'pull_request'"
		case stgOnly:
			ok = strings.Contains(cond, "&& github.ref_name == 'stg'") && !strings.Contains(cond, "||")
		case afterStg:
			ok = strings.Contains(cond, "needs.platform-"+strings.TrimPrefix(name, "observability-")+".result == 'success'") && !strings.Contains(cond, "||")
		case promotion:
			ok = strings.Contains(cond, "&& github.ref_name == 'prd'")
		default:
			t.Errorf("ci.yml has an unexpected job %s (if: %q)", name, cond)
			continue
		}
		if !ok {
			t.Errorf("job %s is not a %s job (if: %q)", name, want[name], cond)
		}
	}
	for name := range want {
		if jobs[name] == nil {
			t.Errorf("ci.yml has no %s job", name)
		}
	}
}
