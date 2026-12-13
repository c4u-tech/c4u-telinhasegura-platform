package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// statusRecorder remembers the status the handler wrote. Unwrap lets
// http.ResponseController reach the underlying writer for Flush and the like.
type statusRecorder struct {
	http.ResponseWriter
	status int
	ctx    context.Context // the request's, for log lines written from a handler's helpers
}

func (w *statusRecorder) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusRecorder) requestContext() context.Context { return w.ctx }

// requestContext returns the context of the request a handler is answering,
// found through the writer it was given, so a helper that only holds the writer
// (the failure mapper) can still log with the request's trace ids. It falls
// back to a background context for any other writer.
func requestContext(w http.ResponseWriter) context.Context {
	if c, ok := w.(interface{ requestContext() context.Context }); ok {
		return c.requestContext()
	}
	return context.Background()
}

func (w *statusRecorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// requestMethod returns the request's method when it is a standard one, and
// "_OTHER" otherwise: the caller picks the text, and it does not go into a log
// as typed.
func requestMethod(r *http.Request) string {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return r.Method
	}
	return "_OTHER"
}

// requestLog writes one info line per request, after it is served: method,
// route template, status and duration. Nothing that identifies the caller or
// what they asked for goes in: no address, no path, no query, no user agent.
// Health probes leave no line. It sits inside the instrumentation so the
// context carries the server span, and around the CORS layer so a preflight is
// logged too. It runs after withRoute, so route(r) agrees with the span.
func (s *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isHealth(r) {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, ctx: r.Context()}
		// The line is written even when the handler panics: that request is a
		// 500, and the panic goes on to whoever recovers it.
		defer func() {
			panicking := recover()
			status := rec.status
			if status == 0 {
				status = http.StatusOK // the handler wrote a body, or nothing, without WriteHeader
				if panicking != nil {
					status = http.StatusInternalServerError
				}
			}
			attrs := []slog.Attr{slog.String("http.request.method", requestMethod(r))}
			if matched := route(r); matched != "" {
				attrs = append(attrs, slog.String("http.route", matched))
			}
			attrs = append(attrs,
				slog.Int("http.response.status_code", status),
				slog.Int64("duration_ms", time.Since(start).Milliseconds()))
			s.Log.LogAttrs(r.Context(), slog.LevelInfo, "request", attrs...)
			if panicking != nil {
				panic(panicking)
			}
		}()
		next.ServeHTTP(rec, r)
	})
}
