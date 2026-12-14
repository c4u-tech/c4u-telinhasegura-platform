package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/httpapi"
)

// rig is a real listener behind the in-flight counter, with the steps of
// the shutdown recorded in the order they run.
type rig struct {
	hs       *http.Server
	url      string
	mailDone chan struct{}
	steps    *steps
	seq      shutdownSteps
}

type steps struct {
	mu    sync.Mutex
	order []string
}

func (s *steps) add(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.order = append(s.order, name)
}

func (s *steps) list() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.order...)
}

// recorder is a slog handler that writes each message into the steps list.
type recorder struct{ steps *steps }

func (recorder) Enabled(context.Context, slog.Level) bool { return true }
func (r recorder) Handle(_ context.Context, rec slog.Record) error {
	r.steps.add("log: " + rec.Message)
	return nil
}
func (r recorder) WithAttrs([]slog.Attr) slog.Handler { return r }
func (r recorder) WithGroup(string) slog.Handler      { return r }

// last is the final recorded step, failing when there is none.
func last(t *testing.T, got []string) string {
	t.Helper()
	if len(got) == 0 {
		t.Fatal("no step was recorded")
	}
	return got[len(got)-1]
}

func newRig(t *testing.T, h http.HandlerFunc, flush func(context.Context) error) *rig {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	count := &inflight{}
	hs := &http.Server{Handler: count.wrap(h)}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	rec := &steps{}
	r := &rig{hs: hs, url: "http://" + ln.Addr().String(), mailDone: make(chan struct{}), steps: rec}
	r.seq = shutdownSteps{
		NotReady: func() { r.steps.add("not-ready") },
		Inflight: count,
		HTTP:     hs,
		Shutdown: func(ctx context.Context) error {
			r.steps.add("http-begin")
			err := hs.Shutdown(ctx)
			r.steps.add("http-shutdown")
			return err
		},
		MailDone: r.mailDone,
		Flush: func(ctx context.Context) error {
			r.steps.add("flush")
			if flush != nil {
				return flush(ctx)
			}
			return nil
		},
		Log: slog.New(recorder{r.steps}),
	}
	return r
}

func times(drain, delay time.Duration) shutdownTimes {
	return shutdownTimes{Drain: drain, Delay: delay, HTTP: 2 * time.Second, Mail: time.Second, Flush: 3 * time.Second}
}

func TestReadyzTurnsUnavailableBeforeTheServerCloses(t *testing.T) {
	api := &httpapi.Server{} // wired as serve wires it: BeginShutdown is the NotReady step
	r := newRig(t, api.Handler().ServeHTTP, nil)
	close(r.mailDone)
	r.seq.NotReady = func() {
		r.steps.add("not-ready")
		api.BeginShutdown()
		// The probe runs inside the step, so the listener is certainly still open.
		res, err := http.Get(r.url + "/readyz")
		if err != nil {
			r.steps.add("probe-failed")
			return
		}
		res.Body.Close()
		r.steps.add("probe-" + res.Status)
	}
	if err := r.seq.run(times(time.Second, 0)); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"not-ready", "probe-503 Service Unavailable", "log: shutdown: readiness off",
		"http-begin", "http-shutdown", "log: mail: worker stopped", "flush",
	}
	if got := r.steps.list(); !reflect.DeepEqual(got, want) {
		t.Fatalf("steps = %q, want %q", got, want)
	}
	if _, err := http.Get(r.url + "/readyz"); err == nil {
		t.Fatal("the listener is still open after the sequence")
	}
}

func TestAnIdleProcessDoesNotWaitOutTheDrain(t *testing.T) {
	r := newRig(t, func(http.ResponseWriter, *http.Request) {}, nil)
	close(r.mailDone)
	start := time.Now()
	if err := r.seq.run(times(5*time.Second, 20*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("an idle process took %s with a 5s drain", d)
	}
}

func TestTheWaitEndsBeforeTheHTTPShutdownStarts(t *testing.T) {
	started := make(chan struct{})
	var r *rig
	r = newRig(t, func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(200 * time.Millisecond) // outlives the delay
		r.steps.add("handler-done")
		w.WriteHeader(http.StatusNoContent)
	}, nil)
	close(r.mailDone)
	status := make(chan int, 1)
	go func() {
		res, err := http.Get(r.url)
		if err != nil {
			status <- 0
			return
		}
		res.Body.Close()
		status <- res.StatusCode
	}()
	<-started
	if err := r.seq.run(times(5*time.Second, 10*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if got := <-status; got != http.StatusNoContent {
		t.Fatalf("the request ended with %d, want 204", got)
	}
	got := r.steps.list()
	done, begin := slices.Index(got, "handler-done"), slices.Index(got, "http-begin")
	if done < 0 || begin < 0 || done > begin {
		t.Fatalf("steps = %q, want the handler done before the HTTP shutdown begins", got)
	}
}

// The shutdown flushes once, and main flushes only when the shutdown never ran.
func TestAHangingFlushCostsOneBoundAndRunsOnce(t *testing.T) {
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	r := newRig(t, func(http.ResponseWriter, *http.Request) {}, func(context.Context) error {
		<-block
		return nil
	})
	close(r.mailDone)
	f := &flushOnce{flush: r.seq.Flush}
	r.seq.Flush = f.call
	tm := times(time.Second, 0)
	tm.Flush = 300 * time.Millisecond
	start := time.Now()
	if err := r.seq.run(tm); err != nil {
		t.Fatal(err)
	}
	f.rest(slog.New(recorder{r.steps}), tm.Flush)
	if d := time.Since(start); d > 550*time.Millisecond {
		t.Fatalf("a hanging flush cost %s, want about one bound of 300ms", d)
	}
	flushes := 0
	for _, s := range r.steps.list() {
		if s == "flush" {
			flushes++
		}
	}
	if flushes != 1 {
		t.Fatalf("flush ran %d times, want 1", flushes)
	}
}

func TestAFailingFlushIsLoggedOnce(t *testing.T) {
	r := newRig(t, func(http.ResponseWriter, *http.Request) {}, func(context.Context) error {
		return errors.New("down")
	})
	close(r.mailDone)
	f := &flushOnce{flush: r.seq.Flush}
	r.seq.Flush = f.call
	if err := r.seq.run(times(time.Second, 0)); err != nil {
		t.Fatal(err)
	}
	f.rest(slog.New(recorder{r.steps}), time.Second)
	n := 0
	for _, s := range r.steps.list() {
		if s == "log: telemetry flush failed" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the failure was logged %d times, want 1", n)
	}
}

func TestWhenTheSequenceNeverRanTheFlushRunsOnceAfterServe(t *testing.T) {
	r := newRig(t, func(http.ResponseWriter, *http.Request) {}, nil)
	f := &flushOnce{flush: r.seq.Flush}
	f.rest(slog.New(recorder{r.steps}), time.Second)
	if got := r.steps.list(); !reflect.DeepEqual(got, []string{"flush"}) {
		t.Fatalf("steps = %q, want one flush", got)
	}
}

func TestTheDelayHoldsAnIdleProcessForAtLeastShutdownDelay(t *testing.T) {
	r := newRig(t, func(http.ResponseWriter, *http.Request) {}, nil)
	close(r.mailDone)
	start := time.Now()
	if err := r.seq.run(times(time.Second, 150*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 150*time.Millisecond {
		t.Fatalf("returned after %s, before the delay", d)
	}
}

func TestARequestInFlightFinishesDuringTheDrain(t *testing.T) {
	started := make(chan struct{})
	r := newRig(t, func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}, nil)
	close(r.mailDone)
	status := make(chan int, 1)
	go func() {
		res, err := http.Get(r.url)
		if err != nil {
			status <- 0
			return
		}
		res.Body.Close()
		status <- res.StatusCode
	}()
	<-started
	if err := r.seq.run(times(5*time.Second, 10*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if got := <-status; got != http.StatusNoContent {
		t.Fatalf("the in-flight request ended with %d, want 204", got)
	}
}

func TestTheDrainGivesUpAfterDrainSeconds(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	r := newRig(t, func(http.ResponseWriter, *http.Request) {
		close(started)
		<-release
	}, nil)
	t.Cleanup(func() { close(release) })
	close(r.mailDone)
	go http.Get(r.url)
	<-started
	tm := times(100*time.Millisecond, 0)
	tm.HTTP = 100 * time.Millisecond
	start := time.Now()
	err := r.seq.run(tm)
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("a request longer than the drain held the shutdown for %s", d)
	}
	if d := time.Since(start); d < 100*time.Millisecond {
		t.Fatalf("gave up after %s, before the drain", d)
	}
	if err == nil {
		t.Fatal("a request cut off by the close must be reported")
	}
	if got := r.steps.list(); last(t, got) != "flush" {
		t.Fatalf("order = %v, the flush must still run", got)
	}
}

func TestTheTelemetryFlushIsBoundedWhenTheCollectorIsDown(t *testing.T) {
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	r := newRig(t, func(http.ResponseWriter, *http.Request) {}, func(ctx context.Context) error {
		<-block // a collector that never answers, and ignores the deadline
		return nil
	})
	close(r.mailDone)
	tm := times(time.Second, 0)
	tm.Flush = 100 * time.Millisecond
	start := time.Now()
	if err := r.seq.run(tm); err != nil {
		t.Fatalf("a failing flush must not fail the shutdown: %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("the flush held the shutdown for %s", d)
	}
}

func TestTheMailWorkerIsWaitedForBeforeTheFlush(t *testing.T) {
	r := newRig(t, func(http.ResponseWriter, *http.Request) {}, nil)
	r.seq.Flush = func(context.Context) error {
		select {
		case <-r.mailDone:
			r.steps.add("flush-after-mail")
		default:
			r.steps.add("flush-before-mail")
		}
		return nil
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		close(r.mailDone)
	}()
	if err := r.seq.run(times(time.Second, 0)); err != nil {
		t.Fatal(err)
	}
	if got := r.steps.list(); last(t, got) != "flush-after-mail" {
		t.Fatalf("order = %v, the flush ran before the worker stopped", got)
	}
}

func TestAFlushErrorIsLoggedNotReturned(t *testing.T) {
	r := newRig(t, func(http.ResponseWriter, *http.Request) {}, func(context.Context) error { return errors.New("down") })
	close(r.mailDone)
	if err := r.seq.run(times(time.Second, 0)); err != nil {
		t.Fatal(err)
	}
}

func TestNoSequenceRunsAfterAFailedListen(t *testing.T) {
	for i := 0; i < 200; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		failed := make(chan struct{})
		close(failed) // closed before the context is cancelled, as serve does
		cancel()
		ran := false
		out := make(chan error, 1)
		shutdownOnSignal(ctx, failed, func() error { ran = true; return nil }, out)
		if ran {
			t.Fatalf("the sequence ran after a failed listen (round %d)", i)
		}
	}
}
