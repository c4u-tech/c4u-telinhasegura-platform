package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/httpapi"
)

func versionOf(t *testing.T, r resp) string {
	t.Helper()
	if r.Code != http.StatusOK {
		t.Fatalf("status %d, want 200: %s", r.Code, r.Body)
	}
	var body map[string]string
	if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil || len(body) != 1 {
		t.Fatalf("body %s, want a single version key", r.Body)
	}
	return body["version"]
}

func TestVersionReportsTheBuildVersion(t *testing.T) {
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "")
	a := newAPI(t, func(s *httpapi.Server) { s.Version = "abc123" })
	if v := versionOf(t, a.do(http.MethodGet, "/v1/version", nil)); v != "abc123" {
		t.Fatalf("version %q, want abc123", v)
	}
	a = newAPI(t)
	if v := versionOf(t, a.do(http.MethodGet, "/v1/version", nil)); v != "dev" {
		t.Fatalf("unset version %q, want dev", v)
	}
}

func TestVersionPrefersTheServiceVersionFromTheEnvironment(t *testing.T) {
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "service.namespace=x,service.version=0508be9fdd77")
	a := newAPI(t, func(s *httpapi.Server) { s.Version = "abc123" })
	if v := versionOf(t, a.do(http.MethodGet, "/v1/version", nil)); v != "0508be9fdd77" {
		t.Fatalf("version %q, want 0508be9fdd77", v)
	}
}

func TestVersionIgnoresAMalformedResourceAttribute(t *testing.T) {
	for _, env := range []string{"service.version", "service.version=", "service.version= ,a=b", "garbage", ",,"} {
		t.Setenv("OTEL_RESOURCE_ATTRIBUTES", env)
		a := newAPI(t, func(s *httpapi.Server) { s.Version = "abc123" })
		if v := versionOf(t, a.do(http.MethodGet, "/v1/version", nil)); v != "abc123" {
			t.Fatalf("env %q: version %q, want the build value abc123", env, v)
		}
	}
}

func TestVersionIsPublicAndRateLimitedLikeOtherPublicRoutes(t *testing.T) {
	a := newAPI(t)
	var found bool
	for _, rt := range a.server.Routes() {
		if rt.Pattern == "GET /v1/version" {
			found = true
			if rt.Kind != httpapi.PublicRoute {
				t.Fatalf("kind %q, want public", rt.Kind)
			}
		}
	}
	if !found {
		t.Fatal("GET /v1/version is not registered")
	}
	for range 30 {
		if r := a.do(http.MethodGet, "/v1/version", nil); r.Code != http.StatusOK {
			t.Fatalf("within the budget: %d", r.Code)
		}
	}
	r := a.do(http.MethodGet, "/v1/version", nil)
	if r.Code != http.StatusTooManyRequests || r.problemCode() != "rate_limited" {
		t.Fatalf("31st request: %d %q, want 429 rate_limited", r.Code, r.problemCode())
	}
}
