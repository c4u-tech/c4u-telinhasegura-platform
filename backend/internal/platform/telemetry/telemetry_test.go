package telemetry

import (
	"context"
	"net"
	"net/http"
	"sync"
	"testing"

	"go.opentelemetry.io/otel"
)

func TestSetupExportsNothingWithoutAnEndpoint(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	restoreGlobals(t)

	// Without an endpoint the SDK exporter would try localhost:4318. If the
	// port is free here, a listener on it proves nobody knocked.
	var mu sync.Mutex
	hits := 0
	if ln, err := net.Listen("tcp", "127.0.0.1:4318"); err == nil {
		srv := &http.Server{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			mu.Lock()
			hits++
			mu.Unlock()
		})}
		go srv.Serve(ln)
		t.Cleanup(func() { srv.Close() })
	}

	flush, err := Setup(context.Background())
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	_, span := otel.Tracer("test").Start(context.Background(), "nothing")
	if span.IsRecording() {
		t.Error("with no endpoint the span must not be recorded")
	}
	span.End()
	if err := flush(context.Background()); err != nil {
		t.Errorf("flush: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits != 0 {
		t.Errorf("%d request(s) reached localhost:4318 with no endpoint", hits)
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
