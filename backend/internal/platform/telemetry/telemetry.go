// Package telemetry installs the OpenTelemetry providers. Everything about the
// environment comes from the OTEL_* variables the platform sets: the service
// neither chooses where it exports nor who it is.
package telemetry

import (
	"context"
	"errors"
	"os"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

// resourceFromEnv builds the service identity from OTEL_SERVICE_NAME and
// OTEL_RESOURCE_ATTRIBUTES alone.
func resourceFromEnv(ctx context.Context) (*resource.Resource, error) {
	return resource.New(ctx, resource.WithFromEnv(), resource.WithTelemetrySDK())
}

// Setup installs the global trace and metric providers and returns the
// function that flushes and closes them. With OTEL_EXPORTER_OTLP_ENDPOINT
// empty it installs providers that do nothing, since the SDK exporter alone
// would try localhost:4318.
//
// With the collector down the service keeps serving: export is batched, in the
// background, and drops when the queue fills. The flush honors the deadline of
// the context it is given.
func Setup(ctx context.Context) (func(context.Context) error, error) {
	otel.SetTextMapPropagator(propagation.TraceContext{})

	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" {
		otel.SetTracerProvider(tracenoop.NewTracerProvider())
		otel.SetMeterProvider(metricnoop.NewMeterProvider())
		return func(context.Context) error { return nil }, nil
	}

	res, err := resourceFromEnv(ctx)
	if err != nil {
		return nil, err
	}
	traces, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	metrics, err := otlpmetrichttp.New(ctx)
	if err != nil {
		return nil, err
	}

	tracerProvider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(traces),
		sdktrace.WithResource(res),
	)
	meterProvider := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metrics)),
		sdkmetric.WithResource(res),
	)
	otel.SetTracerProvider(tracerProvider)
	otel.SetMeterProvider(meterProvider)

	return func(ctx context.Context) error {
		return errors.Join(tracerProvider.Shutdown(ctx), meterProvider.Shutdown(ctx))
	}, nil
}
