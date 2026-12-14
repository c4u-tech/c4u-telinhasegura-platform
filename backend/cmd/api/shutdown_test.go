package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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
	r := &rig{hs: hs, url: "http://" + ln.Addr().String(), mailDone: make(chan struct{}), steps: &steps{}}
	r.seq = shutdownSteps{
		NotReady: func() { r.steps.add("not-ready") },
		Inflight: count,
		HTTP:     hs,
		MailDone: r.mailDone,
		Flush: func(ctx context.Context) error {
			r.steps.add("flush")
			if flush != nil {
				return flush(ctx)
			}
			return nil
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return r
}

func times(drain, delay time.Duration) shutdownTimes {
	return shutdownTimes{Drain: drain, Delay: delay, HTTP: 2 * time.Second, Mail: time.Second, Flush: 3 * time.Second}
}

func TestReadyzTurnsUnavailableBeforeTheServerCloses(t *testing.T) {
	r := newRig(t, func(w http.ResponseWriter, _ *http.Request) {}, nil)
	close(r.mailDone)
	// The listener must still accept while the delay runs: probe it from the
	// NotReady step's wake-up and record whether it answered.
	var answeredAfterNotReady atomic.Bool
	notReady := r.seq.NotReady
	r.seq.NotReady = func() {
		notReady()
		go func() {
			time.Sleep(20 * time.Millisecond)
			if res, err := http.Get(r.url); err == nil {
				res.Body.Close()
				answeredAfterNotReady.Store(true)
			}
		}()
	}
	if err := r.seq.run(times(time.Second, 200*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if !answeredAfterNotReady.Load() {
		t.Fatal("the listener stopped accepting before the delay ended")
	}
	if got := r.steps.list(); len(got) < 2 || got[0] != "not-ready" || got[1] != "flush" {
		t.Fatalf("order = %v, want not-ready first and flush after", got)
	}
	if _, err := http.Get(r.url); err == nil {
		t.Fatal("the listener is still open after the sequence")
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
	if got := r.steps.list(); got[len(got)-1] != "flush" {
		t.Fatalf("order = %v, the flush must still run", got)
	}
}

func TestTheTelemetryFlushIsBoundedWhenTheCollectorIsDown(t *testing.T) {
	r := newRig(t, func(http.ResponseWriter, *http.Request) {}, func(ctx context.Context) error {
		select {} // a collector that never answers, and ignores the deadline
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
	if got := r.steps.list(); got[len(got)-1] != "flush-after-mail" {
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
