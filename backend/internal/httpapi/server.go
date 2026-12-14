// Package httpapi is the API's HTTP surface: routes, middleware and the
// mapping from domain errors to RFC 9457 problems.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/curation"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/family"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/identity"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/parental"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/ratelimit"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/privacy"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/screentime"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/session"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/staff"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type Server struct {
	Pool           *pgxpool.Pool
	AllowedOrigins []string
	Log            *slog.Logger
	Identity       *identity.Service
	IPLimiter      *ratelimit.Limiter
	RedeemLimiter  *ratelimit.Limiter // per IP
	TrustedProxies []netip.Prefix     // whose X-Forwarded-For and X-Real-Port the API believes
	Access         AccessRecorder     // the access record the law asks for; nil records nothing
	Sessions       *session.Service
	Family         *family.Service
	Parental       *parental.Service
	Privacy        *privacy.Service
	Curation       *curation.Service
	Staff          *staff.Service // platform roles
	ScreenTime     *screentime.Service

	StaffMFARequired bool // admin and moderator routes need an elevation

	AppleAndroidPackage string // empty: Apple is off

	Version string // the build, reported by /livez and /v1/version; empty reads as dev

	shuttingDown atomic.Bool // set by BeginShutdown; /readyz then answers 503
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, r := range s.routes() {
		mux.HandleFunc(r.Pattern, s.wrap(r))
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeProblem(w, newProblem(http.StatusNotFound, "not_found"))
	})
	// The instrumentation is the outermost layer. Health probes make no span and
	// no metric: they arrive every few seconds and say nothing about traffic.
	// The request log is next: inside it, so its line carries the span's ids,
	// and outside the CORS layer, so a preflight is logged too.
	return otelhttp.NewHandler(s.requestLog(withRoute(s.cors(mux))), "http.server",
		otelhttp.WithFilter(func(r *http.Request) bool { return !isHealth(r) }))
}

// isHealth reports whether the request is a liveness or readiness probe.
func isHealth(r *http.Request) bool {
	switch r.URL.Path {
	case "/healthz", "/readyz":
		return true
	}
	return false
}

// route returns the pattern that served the request without its method
// ("/v1/sessions/{id}"), or "" for the catch-all and for a request with no
// pattern. Never the raw path: it is unbounded and can carry a caller's data.
func route(r *http.Request) string {
	_, path, found := strings.Cut(r.Pattern, " ")
	if !found {
		path = r.Pattern
	}
	if path == "/" {
		return ""
	}
	return path
}

// withRoute runs next, then fixes the request's span and metric labels. It
// wraps the CORS layer, which answers a preflight without calling the mux, so a
// preflight is scrubbed too. The CORS layer forwards the same request, so the
// pattern the mux sets stays visible here.
//
// The instrumentation records the raw path and query on the span when it
// starts it. Both are unbounded and can carry a caller's data (an id, a token).
// The SDK cannot delete an attribute, so the two are overwritten with empty
// strings; the matched route template goes in as http.route. An unmatched path
// leaves http.route unset, and its pattern is cleared so the instrumentation
// does not label the duration metric with the catch-all "/".
func withRoute(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		span := trace.SpanFromContext(r.Context())
		span.SetAttributes(attribute.String("url.path", ""), attribute.String("url.query", ""))
		if matched := route(r); matched != "" {
			span.SetAttributes(attribute.String("http.route", matched))
		} else {
			r.Pattern = ""
		}
	})
}

// healthTimeout bounds the database ping of /readyz.
const healthTimeout = 2 * time.Second

// health is for outside monitoring: the process answers, with no I/O.
func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}

// ready reports whether this instance should receive traffic: not shutting
// down, and the database answers a ping within healthTimeout.
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if s.shuttingDown.Load() {
		writeProblem(w, newProblem(http.StatusServiceUnavailable, "unavailable"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthTimeout)
	defer cancel()
	if err := s.Pool.Ping(ctx); err != nil {
		writeProblem(w, newProblem(http.StatusServiceUnavailable, "unavailable"))
		return
	}
	w.WriteHeader(http.StatusOK)
}

// BeginShutdown makes /readyz answer 503 from now on, so the instance is
// taken out of rotation before the server stops accepting connections.
func (s *Server) BeginShutdown() { s.shuttingDown.Store(true) }

// live is the container's liveness: the process answers, with no I/O, so a
// database blip never gets the container killed.
func (s *Server) live(w http.ResponseWriter, _ *http.Request) {
	v := s.Version
	if v == "" {
		v = "dev"
	}
	writeJSON(w, http.StatusOK, map[string]string{"version": v})
}

// cors answers credentialed cross-origin requests only for listed origins.
func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		preflight := r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""
		if origin != "" && slices.Contains(s.AllowedOrigins, origin) {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Credentials", "true")
			h.Add("Vary", "Origin")
			if preflight {
				h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
				h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-CSRF-Token")
				h.Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			// Retry-After is not CORS-safelisted; without this web JS cannot read it.
			h.Set("Access-Control-Expose-Headers", "Retry-After")
		} else if preflight {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
