package telemetry

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
)

func TestSetupExportsNothingWithoutAnEndpoint(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	restoreGlobals(t)

	flush, err := Setup(context.Background())
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// The providers are no-ops: a span is never recorded, so nothing can queue
	// for export, and the SDK exporter (which would dial localhost:4318) was
	// never built.
	_, span := otel.Tracer("test").Start(context.Background(), "nothing")
	if span.IsRecording() {
		t.Error("with no endpoint the span must not be recorded")
	}
	span.End()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	if err := flush(ctx); err != nil {
		t.Errorf("flush: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("flush took %s with nothing to export", elapsed)
	}
}

func TestSetupReadsTheIdentityFromTheEnvironment(t *testing.T) {
	t.Setenv("OTEL_SERVICE_NAME", "example-api")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "service.namespace=example,service.version=0123456789ab,"+
		"service.instance.id=example-api-7d9f-abcde,deployment.environment.name=staging")

	res, err := resourceFromEnv(context.Background())
	if err != nil {
		t.Fatalf("resourceFromEnv: %v", err)
	}
	got := map[string]string{}
	for _, kv := range res.Attributes() {
		got[string(kv.Key)] = kv.Value.AsString()
	}
	want := map[string]string{
		"service.name":                "example-api",
		"service.namespace":           "example",
		"service.version":             "0123456789ab",
		"service.instance.id":         "example-api-7d9f-abcde",
		"deployment.environment.name": "staging",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

// restoreGlobals puts the global providers and propagator back after a test.
func restoreGlobals(t *testing.T) {
	t.Helper()
	tp, mp, prop := otel.GetTracerProvider(), otel.GetMeterProvider(), otel.GetTextMapPropagator()
	t.Cleanup(func() {
		otel.SetTracerProvider(tp)
		otel.SetMeterProvider(mp)
		otel.SetTextMapPropagator(prop)
	})
}
