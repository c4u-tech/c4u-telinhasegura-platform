package httpapi_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/httpapi"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/db/dbtest"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/ratelimit"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// observe installs in-memory providers as the globals (otelhttp reads them
// when the handler is built) and restores the previous ones after the test.
func observe(t *testing.T) (*tracetest.InMemoryExporter, *sdkmetric.ManualReader) {
	t.Helper()
	prevT, prevM := otel.GetTracerProvider(), otel.GetMeterProvider()
	spans := tracetest.NewInMemoryExporter()
	reader := sdkmetric.NewManualReader()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	t.Cleanup(func() {
		otel.SetTracerProvider(prevT)
		otel.SetMeterProvider(prevM)
		_ = tp.Shutdown(context.Background())
		_ = mp.Shutdown(context.Background())
	})
	return spans, reader
}

func serve(t *testing.T, method, target string) {
	t.Helper()
	srv := &httpapi.Server{
		Pool:          dbtest.New(t),
		Log:           slog.New(slog.DiscardHandler),
		Version:       "test",
		IPLimiter:     ratelimit.New(100, time.Minute, time.Now),
		RedeemLimiter: ratelimit.New(100, time.Minute, time.Now),
	}
	srv.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, target, nil))
}

// metricNames lists every metric the reader collects, with the attribute
// values of each data point.
func metricNames(t *testing.T, reader *sdkmetric.ManualReader) (names []string, values []string) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect: %v", err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			names = append(names, m.Name)
			if h, ok := m.Data.(metricdata.Histogram[float64]); ok {
				for _, dp := range h.DataPoints {
					for _, kv := range dp.Attributes.ToSlice() {
						values = append(values, kv.Value.Emit())
					}
				}
			}
		}
	}
	return names, values
}

func TestARequestMakesOneServerSpanAndOneDurationPoint(t *testing.T) {
	spans, reader := observe(t)
	serve(t, http.MethodGet, "/v1/version")

	got := spans.GetSpans()
	if len(got) != 1 {
		t.Fatalf("%d spans, want 1", len(got))
	}
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	points := 0
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "http.server.request.duration" {
				continue
			}
			h, ok := m.Data.(metricdata.Histogram[float64])
			if !ok {
				t.Fatalf("%s is a %T, want a float histogram", m.Name, m.Data)
			}
			for _, dp := range h.DataPoints {
				points += int(dp.Count)
			}
		}
	}
	if points != 1 {
		t.Errorf("%d duration points, want 1", points)
	}
}

func TestHealthRoutesMakeNoSpanAndNoMetric(t *testing.T) {
	spans, reader := observe(t)
	serve(t, http.MethodGet, "/healthz")
	serve(t, http.MethodGet, "/readyz")

	if n := len(spans.GetSpans()); n != 0 {
		t.Errorf("%d spans for health routes, want 0", n)
	}
	if names, _ := metricNames(t, reader); len(names) != 0 {
		t.Errorf("health routes made metrics %v, want none", names)
	}
}

func TestTheSpanCarriesTheRouteTemplateNotThePath(t *testing.T) {
	spans, _ := observe(t)
	serve(t, http.MethodDelete, "/v1/sessions/0123-secret-id")

	got := spans.GetSpans()
	if len(got) != 1 {
		t.Fatalf("%d spans, want 1", len(got))
	}
	route := ""
	for _, kv := range got[0].Attributes {
		if string(kv.Key) == "http.route" {
			route = kv.Value.AsString()
		}
		if strings.Contains(kv.Value.Emit(), "0123-secret-id") {
			t.Errorf("attribute %s carries the raw id", kv.Key)
		}
	}
	if route != "/v1/sessions/{id}" {
		t.Errorf("http.route = %q, want the template /v1/sessions/{id}", route)
	}
}

func TestAnUnknownPathLeavesNoRawPathInTheSpan(t *testing.T) {
	spans, reader := observe(t)
	serve(t, http.MethodGet, "/nope/abc?token=zzz")

	got := spans.GetSpans()
	if len(got) != 1 {
		t.Fatalf("%d spans, want 1", len(got))
	}
	if strings.Contains(got[0].Name, "nope") {
		t.Errorf("span name %q carries the raw path", got[0].Name)
	}
	for _, kv := range got[0].Attributes {
		if string(kv.Key) == "http.route" {
			t.Errorf("an unmatched path set http.route = %q", kv.Value.Emit())
		}
		if v := kv.Value.Emit(); strings.Contains(v, "/nope/abc") || strings.Contains(v, "zzz") {
			t.Errorf("attribute %s = %q carries the raw path or query", kv.Key, v)
		}
	}
	_, values := metricNames(t, reader)
	for _, v := range values {
		if strings.Contains(v, "nope") || strings.Contains(v, "zzz") {
			t.Errorf("a metric label carries the raw path: %q", v)
		}
	}
}
