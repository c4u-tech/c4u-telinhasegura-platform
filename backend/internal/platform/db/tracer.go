package db

import (
	"context"
	"database/sql"
	"errors"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/errclass"
)

// newTracer is the query tracer of the pool. A database error message quotes
// the offending value, so the library's own error recording, which copies the
// full message into an event and the status, is switched off; the failure
// stays visible through failureTracer, which sets the status to the error
// class alone. No parameter option is passed: none may ever be.
func newTracer() *failureTracer {
	return &failureTracer{Tracer: otelpgx.NewTracer(
		otelpgx.WithSpanErrorFilter(func(error) bool { return false }),
		otelpgx.WithDisableConnectionDetailsInAttributes(),
	)}
}

// failureTracer wraps the library tracer. Each hook that ends a span marks
// the failure before delegating, because the library ends the span in the
// same hook. The embedded tracer supplies every other hook, so the wrapper
// implements the same pgx tracer interfaces. A batch statement's own span is
// ended inside the library and gets no status.
type failureTracer struct{ *otelpgx.Tracer }

// fail marks the span of ctx as failed with the error class, never its text.
func fail(ctx context.Context, err error) {
	if err == nil || errors.Is(err, sql.ErrNoRows) {
		return
	}
	if span := trace.SpanFromContext(ctx); span.IsRecording() {
		span.SetStatus(codes.Error, errclass.Of(err))
	}
}

func (t *failureTracer) TraceQueryEnd(ctx context.Context, c *pgx.Conn, d pgx.TraceQueryEndData) {
	fail(ctx, d.Err)
	t.Tracer.TraceQueryEnd(ctx, c, d)
}

func (t *failureTracer) TraceCopyFromEnd(ctx context.Context, c *pgx.Conn, d pgx.TraceCopyFromEndData) {
	fail(ctx, d.Err)
	t.Tracer.TraceCopyFromEnd(ctx, c, d)
}

func (t *failureTracer) TraceBatchEnd(ctx context.Context, c *pgx.Conn, d pgx.TraceBatchEndData) {
	fail(ctx, d.Err)
	t.Tracer.TraceBatchEnd(ctx, c, d)
}

func (t *failureTracer) TraceConnectEnd(ctx context.Context, d pgx.TraceConnectEndData) {
	fail(ctx, d.Err)
	t.Tracer.TraceConnectEnd(ctx, d)
}

func (t *failureTracer) TracePrepareEnd(ctx context.Context, c *pgx.Conn, d pgx.TracePrepareEndData) {
	fail(ctx, d.Err)
	t.Tracer.TracePrepareEnd(ctx, c, d)
}

func (t *failureTracer) TraceAcquireEnd(ctx context.Context, p *pgxpool.Pool, d pgxpool.TraceAcquireEndData) {
	fail(ctx, d.Err)
	t.Tracer.TraceAcquireEnd(ctx, p, d)
}
