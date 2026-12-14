package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/httpapi"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/db/dbtest"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/logging"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/ratelimit"
)

// serveLogged serves one request through the real handler chain and returns
// the raw log output.
func serveLogged(t *testing.T, method, target string, headers ...string) string {
	t.Helper()
	var buf bytes.Buffer
	srv := &httpapi.Server{
		Pool:           dbtest.New(t),
		Log:            logging.New(&buf),
		Version:        "test",
		AllowedOrigins: []string{"https://app.test"},
		IPLimiter:      ratelimit.New(100, time.Minute, time.Now),
		RedeemLimiter:  ratelimit.New(100, time.Minute, time.Now),
	}
	req := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	srv.Handler().ServeHTTP(httptest.NewRecorder(), req)
	return buf.String()
}

func accessLines(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(raw), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("not JSON: %q", l)
		}
		out = append(out, m)
	}
	return out
}

func TestEveryRequestLeavesOneAccessLine(t *testing.T) {
	spans, _ := observe(t)
	raw := serveLogged(t, http.MethodGet, "/v1/version")

	lines := accessLines(t, raw)
	if len(lines) != 1 {
		t.Fatalf("%d lines, want 1: %s", len(lines), raw)
	}
	l := lines[0]
	if l["level"] != "INFO" || l["msg"] != "request" {
		t.Errorf("level/msg = %v/%v", l["level"], l["msg"])
	}
	if l["http.request.method"] != "GET" || l["http.route"] != "/v1/version" {
		t.Errorf("method/route = %v/%v", l["http.request.method"], l["http.route"])
	}
	if l["http.response.status_code"] != float64(200) {
		t.Errorf("status = %v (%T), want the number 200", l["http.response.status_code"], l["http.response.status_code"])
	}
	if _, ok := l["duration_ms"].(float64); !ok {
		t.Errorf("duration_ms = %v (%T), want a number", l["duration_ms"], l["duration_ms"])
	}
	got := spans.GetSpans()
	if len(got) != 1 {
		t.Fatalf("%d spans, want 1", len(got))
	}
	if l["trace_id"] != got[0].SpanContext.TraceID().String() {
		t.Errorf("trace_id = %v, want the span's %s", l["trace_id"], got[0].SpanContext.TraceID())
	}
	if l["span_id"] != got[0].SpanContext.SpanID().String() {
		t.Errorf("span_id = %v, want the span's %s", l["span_id"], got[0].SpanContext.SpanID())
	}
	if _, ok := l["time"].(string); !ok {
		t.Errorf("time = %v, want a timestamp", l["time"])
	}
}

func TestAnUnmatchedRequestAndAPreflightAreLoggedToo(t *testing.T) {
	observe(t)
	lines := accessLines(t, serveLogged(t, http.MethodGet, "/nope/abc"))
	if len(lines) != 1 || lines[0]["http.response.status_code"] != float64(404) {
		t.Fatalf("unmatched: %v", lines)
	}
	if _, ok := lines[0]["http.route"]; ok {
		t.Errorf("an unmatched path set http.route = %v", lines[0]["http.route"])
	}
	lines = accessLines(t, serveLogged(t, http.MethodOptions, "/v1/sessions/x",
		"Origin", "https://app.test", "Access-Control-Request-Method", "DELETE"))
	if len(lines) != 1 || lines[0]["http.response.status_code"] != float64(204) {
		t.Fatalf("preflight: %v", lines)
	}
}

func TestHealthRequestsLeaveNoAccessLine(t *testing.T) {
	observe(t)
	for _, p := range []string{"/healthz", "/readyz"} {
		if raw := serveLogged(t, http.MethodGet, p); raw != "" {
			t.Errorf("%s logged %q, want nothing", p, raw)
		}
	}
}

func TestTheAccessLineNeverCarriesThePathQueryOrClientAddress(t *testing.T) {
	observe(t)
	raw := serveLogged(t, http.MethodGet, "/v1/accounts/abc-secret-id?x=query-secret",
		"X-Forwarded-For", "203.0.113.77", "User-Agent", "agent-secret/1.0")
	if raw == "" {
		t.Fatal("no line")
	}
	for _, leak := range []string{"abc-secret-id", "query-secret", "203.0.113.77", "192.0.2.1", "agent-secret"} {
		if strings.Contains(raw, leak) {
			t.Errorf("the line carries %q: %s", leak, raw)
		}
	}
}

func TestAnUnknownMethodIsLoggedAsOther(t *testing.T) {
	observe(t)
	raw := serveLogged(t, "SECRETVERB", "/v1/version")
	if strings.Contains(raw, "SECRETVERB") {
		t.Errorf("the line carries the made-up verb: %s", raw)
	}
	lines := accessLines(t, raw)
	if len(lines) != 1 || lines[0]["http.request.method"] != "_OTHER" {
		t.Fatalf("got %v, want method _OTHER", lines)
	}
}

func TestTheFailureLineCarriesTheTraceIDOfItsAccessLine(t *testing.T) {
	spans, _ := observe(t)
	// With the pool closed, the session lookup fails with an error no mapping knows.
	var buf bytes.Buffer
	a := newAPI(t, func(s *httpapi.Server) { s.Log = logging.New(&buf) })
	a.pool.Close()
	a.do(http.MethodGet, "/v1/session", nil, "Cookie", "__Host-ts_session=whatever")
	raw := buf.String()

	var failure, access map[string]any
	for _, l := range accessLines(t, raw) {
		switch l["msg"] {
		case "request failed":
			failure = l
		case "request":
			access = l
		}
	}
	if failure == nil || access == nil {
		t.Fatalf("want a failure line and an access line: %s", raw)
	}
	if access["http.response.status_code"] != float64(500) {
		t.Fatalf("status = %v, want 500", access["http.response.status_code"])
	}
	got := spans.GetSpans()
	if len(got) != 1 {
		t.Fatalf("%d spans, want 1", len(got))
	}
	want := got[0].SpanContext.TraceID().String()
	if failure["trace_id"] != want || access["trace_id"] != want {
		t.Errorf("trace ids: failure %v, access %v, span %s", failure["trace_id"], access["trace_id"], want)
	}
}
