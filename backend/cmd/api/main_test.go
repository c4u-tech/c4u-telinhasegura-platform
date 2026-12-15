package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

// probed serves h on 127.0.0.1 and returns an env whose HTTP_ADDR is
// addr with the server's port in place of PORT.
func probed(t *testing.T, addr string, h http.HandlerFunc) func(string) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	a := strings.Replace(addr, "PORT", u.Port(), 1)
	return func(k string) string {
		if k == "HTTP_ADDR" {
			return a
		}
		return "" // nothing else is read, not even DATABASE_URL
	}
}

func ok(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/healthz" || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusOK) // an empty 200: the body is not part of the contract
}

func TestHealthcheckPassesOnALiveAPI(t *testing.T) {
	for _, addr := range []string{":PORT", "0.0.0.0:PORT", "[::]:PORT", "127.0.0.1:PORT"} {
		if err := healthcheck(context.Background(), probed(t, addr, ok)); err != nil {
			t.Errorf("HTTP_ADDR %s: %v", addr, err)
		}
	}
}

func TestHealthcheckPassesOnAnEmptyOK(t *testing.T) {
	if err := healthcheck(context.Background(), probed(t, ":PORT", ok)); err != nil {
		t.Fatal(err)
	}
}

func TestHealthcheckProbesOnlyHealthz(t *testing.T) {
	onlyVersion := probed(t, ":PORT", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/version" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"version":"dev"}`))
	})
	if err := healthcheck(context.Background(), onlyVersion); err == nil {
		t.Fatal("a server that answers only /v1/version passed the healthcheck")
	}
}

func TestHealthcheckFails(t *testing.T) {
	down := probed(t, ":PORT", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	if err := healthcheck(context.Background(), down); err == nil {
		t.Error("503: no error")
	}

	srv := httptest.NewServer(http.HandlerFunc(ok))
	port := strings.TrimPrefix(srv.URL, "http://127.0.0.1:")
	srv.Close()
	refused := func(k string) string {
		if k == "HTTP_ADDR" {
			return ":" + port
		}
		return ""
	}
	if err := healthcheck(context.Background(), refused); err == nil {
		t.Error("connection refused: no error")
	}

	release := make(chan struct{})
	slow := probed(t, ":PORT", func(w http.ResponseWriter, _ *http.Request) { <-release })
	defer close(release)
	start := time.Now()
	if err := healthcheck(context.Background(), slow); err == nil || time.Since(start) > 3*time.Second {
		t.Errorf("slow API: %v after %s, want an error within about 2s", err, time.Since(start))
	}
}

func TestHealthcheckDefaultsToPort8080(t *testing.T) {
	if got := probeURL(func(string) string { return "" }); got != "http://127.0.0.1:8080/healthz" {
		t.Fatalf("probe URL %q", got)
	}
}

func TestHealthcheckProbesThePortTheServerListensOn(t *testing.T) {
	get := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if got := probeURL(get(map[string]string{"PORT": "9000"})); got != "http://127.0.0.1:9000/healthz" {
		t.Errorf("PORT alone: %q", got)
	}
	if got := probeURL(get(map[string]string{"HTTP_ADDR": "0.0.0.0:7000", "PORT": "9000"})); got != "http://127.0.0.1:7000/healthz" {
		t.Errorf("HTTP_ADDR wins: %q", got)
	}
}

func TestCommand(t *testing.T) {
	if c, err := command(nil); c != "serve" || err != nil {
		t.Fatalf("no argument: %q %v", c, err)
	}
	if c, err := command([]string{"healthcheck"}); c != "healthcheck" || err != nil {
		t.Fatalf("healthcheck: %q %v", c, err)
	}
	if c, err := command([]string{"migrate"}); c != "migrate" || err != nil {
		t.Fatalf("migrate: %q %v", c, err)
	}
	for _, args := range [][]string{{"migrate", "x"}, {"healthcheck", "x"}, {"serve"}, {""}} {
		if _, err := command(args); err == nil || !strings.Contains(err.Error(), "usage:") {
			t.Errorf("%q: %v, want the usage", args, err)
		}
	}
}

// The release command of a platform runs with the database address and
// nothing else of the server's settings.
func TestMigrateReadsOnlyDatabaseURL(t *testing.T) {
	err := migrate(context.Background(), func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("no address: %v, want it to name DATABASE_URL", err)
	}
	only := func(k string) string {
		if k == "DATABASE_URL" {
			return "postgres://nobody@127.0.0.1:1/none?connect_timeout=1"
		}
		return ""
	}
	err = migrate(context.Background(), only)
	if err == nil || strings.Contains(err.Error(), "config:") || strings.Contains(err.Error(), "APP_BASE_URL") {
		t.Fatalf("the address alone: %v, want a database error, not a settings one", err)
	}
}

// A startup failure is logged with the stage it came from and a class; its
// text only for the configuration stage, whose messages name a variable and
// never a secret.
func TestAStartupFailureLogsItsStageAndTheTextOnlyForConfig(t *testing.T) {
	cfgErr := &stageError{stage: "config", err: errors.New("config: DATABASE_URL is required")}
	got := stopAttrs(cfgErr)
	want := []any{"stage", "config", "error_class", "other", "err", cfgErr.err}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("config attrs %v, want %v", got, want)
	}

	dbErr := &stageError{stage: "db_open", err: errors.New(`dial tcp db.internal:5432: user "app" refused`)}
	got = stopAttrs(dbErr)
	want = []any{"stage", "db_open", "error_class", "other"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("db attrs %v, want %v", got, want)
	}

	if got := stopAttrs(&stageError{stage: "shutdown", err: errors.New("drain")}); !reflect.DeepEqual(got, []any{"stage", "shutdown", "error_class", "other"}) {
		t.Fatalf("shutdown attrs %v", got)
	}

	if got := stopAttrs(errors.New("unstaged")); !reflect.DeepEqual(got, []any{"stage", "unknown", "error_class", "other"}) {
		t.Fatalf("unstaged attrs %v", got)
	}
}

func TestServeNamesTheConfigStageWhenTheConfigurationIsIncomplete(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	var se *stageError
	if err := serve(slog.New(slog.DiscardHandler), func(context.Context) error { return nil }); !errors.As(err, &se) || se.stage != "config" {
		t.Fatalf("serve returned %v, want a config stage error", err)
	}
}
