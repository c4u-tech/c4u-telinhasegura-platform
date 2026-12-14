package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/logging"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func decode(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("not one JSON line: %v: %q", err, buf.String())
	}
	return line
}

func TestALogLineInsideASpanCarriesItsIDs(t *testing.T) {
	var buf bytes.Buffer
	log := logging.New(&buf)
	tp := sdktrace.NewTracerProvider()
	defer func() { _ = tp.Shutdown(context.Background()) }()
	ctx, span := tp.Tracer("test").Start(context.Background(), "op")
	defer span.End()

	log.InfoContext(ctx, "hello", "k", "v")

	line := decode(t, &buf)
	if got, want := line["trace_id"], span.SpanContext().TraceID().String(); got != want {
		t.Errorf("trace_id = %v, want %v", got, want)
	}
	if got, want := line["span_id"], span.SpanContext().SpanID().String(); got != want {
		t.Errorf("span_id = %v, want %v", got, want)
	}
	if line["msg"] != "hello" || line["k"] != "v" {
		t.Errorf("the line lost its own fields: %v", line)
	}
}

func TestALogLineOutsideASpanHasNoIDs(t *testing.T) {
	var buf bytes.Buffer
	log := logging.New(&buf).With("a", 1)

	log.InfoContext(context.Background(), "hello", "b", 2)

	raw := buf.String()
	for _, k := range []string{"trace_id", "span_id"} {
		if strings.Contains(raw, k) {
			t.Errorf("%s present outside a span: %s", k, raw)
		}
	}
	line := decode(t, &buf)
	if line["a"] != float64(1) {
		t.Errorf("With attrs lost: %v", line)
	}
}
