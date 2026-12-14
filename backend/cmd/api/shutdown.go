package main

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/errclass"
)

// inflight counts the requests being served, so the drain can tell when the
// last one has finished.
type inflight struct{ n atomic.Int64 }

func (f *inflight) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.n.Add(1)
		defer f.n.Add(-1)
		next.ServeHTTP(w, r)
	})
}

// shutdownTimes are the bounds of each phase of the shutdown.
type shutdownTimes struct {
	Drain time.Duration // the whole wait for in-flight requests, at most
	Delay time.Duration // the least time readiness stays off with the listener open
	HTTP  time.Duration // http.Server.Shutdown, then Close
	Mail  time.Duration // the wait for the mail worker
	Flush time.Duration // the telemetry flush
}

// shutdownSteps are the parts the sequence acts on, so a test can drive it
// without signals.
type shutdownSteps struct {
	NotReady func() // makes /readyz answer 503
	Inflight *inflight
	HTTP     *http.Server
	Shutdown func(context.Context) error // the HTTP server's own, a step apart so a test can see it end
	MailDone <-chan struct{}
	Flush    func(context.Context) error
	Log      *slog.Logger
}

// run is the shutdown, in order: readiness off, a wait with the listener
// still open (the delay at least, the drain at most, ending early once no
// request is in flight), the HTTP server's own shutdown, the mail worker,
// and the telemetry flush. The caller closes the database pool after it.
// The error is the HTTP server's, when it had to be closed by force.
func (s shutdownSteps) run(t shutdownTimes) error {
	s.NotReady()
	s.Log.Info("shutdown: readiness off", "delay", t.Delay.String(), "drain", t.Drain.String())
	s.waitDrain(t)

	ctx, cancel := context.WithTimeout(context.Background(), t.HTTP)
	defer cancel()
	httpErr := s.Shutdown(ctx)
	if httpErr != nil {
		s.HTTP.Close() // what is still running is cut off
	}

	// A send in flight is never cut mid-way: the pool closes after it.
	if waitFor(s.MailDone, t.Mail) {
		s.Log.Info("mail: worker stopped")
	} else {
		s.Log.Warn("mail: worker still sending at shutdown; the lease will retry it")
	}

	if err := boundedFlush(s.Flush, t.Flush); err != nil {
		s.Log.Warn("telemetry flush failed", "error_class", errclass.Of(err))
	}
	return httpErr
}

// waitDrain returns once Delay has passed and no request is in flight, or
// once Drain has passed, whichever comes first, but never before Delay.
func (s shutdownSteps) waitDrain(t shutdownTimes) {
	start := time.Now()
	for {
		elapsed := time.Since(start)
		if elapsed >= t.Delay && (s.Inflight.n.Load() == 0 || elapsed >= t.Drain) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// boundedFlush runs flush and gives up after d, even if flush ignores its
// context: an unreachable collector must not hold the process.
func boundedFlush(flush func(context.Context) error, d time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- flush(ctx) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// flushOnce makes the flush happen once per process exit: the shutdown
// sequence calls it, and rest covers only a serve that never got that far.
type flushOnce struct {
	flush func(context.Context) error
	ran   atomic.Bool
}

func (f *flushOnce) call(ctx context.Context) error {
	f.ran.Store(true)
	return f.flush(ctx)
}

// rest flushes, bounded and logged, unless the sequence already did.
func (f *flushOnce) rest(log *slog.Logger, grace time.Duration) {
	if f.ran.Load() {
		return
	}
	if err := boundedFlush(f.call, grace); err != nil {
		log.Warn("telemetry flush failed", "error_class", errclass.Of(err))
	}
}

// shutdownOnSignal runs the sequence once ctx is done and sends its result to
// out, unless listenFailed closed first: serve is returning by then.
func shutdownOnSignal(ctx context.Context, listenFailed <-chan struct{}, run func() error, out chan<- error) {
	select {
	case <-ctx.Done():
		// Both may be ready, and select then picks at random: listenFailed is
		// closed before the context is cancelled, so it decides.
		select {
		case <-listenFailed:
			return
		default:
		}
		out <- run()
	case <-listenFailed:
	}
}
