package db_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/db"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/db/dbtest"
)

func TestMigrateCreatesTheSchemaAndIsIdempotent(t *testing.T) {
	pool := dbtest.New(t) // already migrated once
	ctx := context.Background()

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	for _, table := range []string{"accounts", "email_tokens", "sessions", "used_refresh_tokens", "audit_events"} {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if !exists {
			t.Errorf("table %s missing after Migrate", table)
		}
	}
}

// otherSession opens a connection outside the pool, on the pool's schema:
// advisory locks are re-entrant within one session, so a check made on a
// pooled connection could be fooled by Migrate's own.
func otherSession(t *testing.T, pool *pgxpool.Pool) *pgx.Conn {
	t.Helper()
	c, err := pgx.ConnectConfig(context.Background(), pool.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

func lock(t *testing.T, c *pgx.Conn, fn string) bool {
	t.Helper()
	var ok bool
	sql := `SELECT ` + fn + `($1, hashtext(current_schema()))`
	if fn == "pg_advisory_lock" {
		sql = `SELECT true FROM (SELECT pg_advisory_lock($1, hashtext(current_schema()))) l`
	}
	if err := c.QueryRow(context.Background(), sql, db.MigrationLockKey).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

func migrated(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var rows, versions int
	var accounts bool
	if err := pool.QueryRow(context.Background(), `SELECT count(*), count(DISTINCT version),
		to_regclass('accounts') IS NOT NULL FROM schema_migrations`).Scan(&rows, &versions, &accounts); err != nil {
		t.Fatal(err)
	}
	if rows == 0 || rows != versions || !accounts {
		t.Fatalf("schema_migrations: %d rows for %d versions, accounts=%v", rows, versions, accounts)
	}
}

func TestMigrateWaitsForTheLock(t *testing.T) {
	pool := dbtest.Empty(t)
	holder := otherSession(t, pool)
	lock(t, holder, "pg_advisory_lock")

	done := make(chan error, 1)
	go func() { done <- db.Migrate(context.Background(), pool) }()
	select {
	case err := <-done:
		t.Fatalf("Migrate finished while another session held the lock: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if !lock(t, holder, "pg_advisory_unlock") {
		t.Fatal("unlock: the holder did not hold the lock")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Migrate never finished after the lock was released")
	}
	migrated(t, pool)
}

func TestConcurrentMigrateRecordsEachVersionOnce(t *testing.T) {
	pool := dbtest.Empty(t)
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- db.Migrate(context.Background(), pool) }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	migrated(t, pool)
}

func TestMigrateReleasesTheLockWhenItFails(t *testing.T) {
	pool := dbtest.Empty(t)
	if _, err := pool.Exec(context.Background(), `CREATE TABLE accounts (x int)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(context.Background(), pool); err == nil {
		t.Fatal("Migrate succeeded over a conflicting accounts table")
	}
	if !lock(t, otherSession(t, pool), "pg_try_advisory_lock") {
		t.Fatal("the lock is still held after a failed Migrate")
	}
}

func TestMigrateGivesUpWhenItsContextEnds(t *testing.T) {
	pool := dbtest.Empty(t)
	holder := otherSession(t, pool)
	lock(t, holder, "pg_advisory_lock")

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := db.Migrate(ctx, pool); err == nil {
		t.Fatalf("Migrate while locked with a 200ms deadline: %v, want an error", err)
	}
	lock(t, holder, "pg_advisory_unlock")
	if err := db.Migrate(context.Background(), pool); err != nil {
		t.Fatalf("Migrate after the give-up: %v", err)
	}
	migrated(t, pool)
}

func TestPendingCountsEveryMigrationOnAnEmptySchema(t *testing.T) {
	pool := dbtest.Empty(t)
	ctx := context.Background()
	pending, err := db.Pending(ctx, pool)
	if err != nil {
		t.Fatalf("an empty schema is not an error: %v", err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var applied int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if pending == 0 || pending != applied {
		t.Fatalf("pending on an empty schema = %d, want every migration (%d)", pending, applied)
	}
}

func TestPendingIsZeroAfterMigrateAndCountsWhatIsMissing(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	if pending, err := db.Pending(ctx, pool); err != nil || pending != 0 {
		t.Fatalf("after Migrate: %d pending, %v", pending, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM schema_migrations WHERE version = (SELECT max(version) FROM schema_migrations)`); err != nil {
		t.Fatal(err)
	}
	if pending, err := db.Pending(ctx, pool); err != nil || pending != 1 {
		t.Fatalf("one version forgotten: %d pending, %v", pending, err)
	}
	// A version this build does not know is a newer schema, as after a
	// revert: it is not pending.
	if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ('migrations/9999_from_a_newer_build.sql')`); err != nil {
		t.Fatal(err)
	}
	if pending, err := db.Pending(ctx, pool); err != nil || pending != 1 {
		t.Fatalf("a newer schema: %d pending, %v", pending, err)
	}
}

func TestEnsureMigratesOrRefusesAPendingSchema(t *testing.T) {
	ctx := context.Background()
	behind := dbtest.Empty(t)
	err := db.Ensure(ctx, behind, false)
	if err == nil || !strings.Contains(err.Error(), "pending") || !strings.Contains(err.Error(), "api migrate") {
		t.Fatalf("a pending schema without migrating: %v, want it to say what to run", err)
	}
	if err := db.Ensure(ctx, behind, true); err != nil {
		t.Fatalf("migrating: %v", err)
	}
	if err := db.Ensure(ctx, behind, false); err != nil {
		t.Fatalf("an up-to-date schema without migrating: %v", err)
	}
}

// tracedPool opens a pool through db.Open with an in-memory tracer provider
// installed as the global one (the tracer reads it when the pool is built),
// and restores the previous provider when the test ends. The context it
// returns holds a recording parent span: the query tracer makes a span only
// inside one, as in a request.
func tracedPool(t *testing.T) (context.Context, *pgxpool.Pool, *tracetest.InMemoryExporter) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL must be set in CI")
		}
		t.Skip("TEST_DATABASE_URL unset; skipping Postgres test (see backend/README.md)")
	}
	prev := otel.GetTracerProvider()
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		otel.SetTracerProvider(prev)
		_ = tp.Shutdown(context.Background())
	})
	pool, err := db.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ctx, parent := tp.Tracer("test").Start(context.Background(), "request")
	t.Cleanup(func() { parent.End() })
	return ctx, pool, spans
}

func TestAQueryMakesAClientSpanNamedByTheOperation(t *testing.T) {
	ctx, pool, spans := tracedPool(t)

	var n int
	if err := pool.QueryRow(ctx, `SELECT $1::int`, 7).Scan(&n); err != nil {
		t.Fatal(err)
	}

	var found bool
	for _, s := range spans.GetSpans() {
		if s.SpanKind != trace.SpanKindClient || s.Name != "SELECT" {
			continue
		}
		found = true
		attrs := map[attribute.Key]attribute.Value{}
		for _, kv := range s.Attributes {
			attrs[kv.Key] = kv.Value
		}
		if got := attrs["db.system.name"].AsString(); got != "postgresql" {
			t.Errorf("db.system.name = %q, want postgresql", got)
		}
		if got := attrs["db.query.text"].AsString(); got != `SELECT $1::int` {
			t.Errorf("db.query.text = %q, want the statement with its placeholder", got)
		}
	}
	if !found {
		names := []string{}
		for _, s := range spans.GetSpans() {
			names = append(names, s.Name)
		}
		t.Fatalf("no client span named SELECT among %v", names)
	}
}

func TestAQuerySpanNeverCarriesParameterValues(t *testing.T) {
	ctx, pool, spans := tracedPool(t)
	const secret = "parameter-value-under-test"

	var got string
	if err := pool.QueryRow(ctx, `SELECT $1::text`, secret).Scan(&got); err != nil {
		t.Fatal(err)
	}

	var queries int
	for _, s := range spans.GetSpans() {
		if s.Name == "request" {
			continue
		}
		queries++
		if strings.Contains(s.Name, secret) {
			t.Errorf("span name %q carries the parameter value", s.Name)
		}
		for _, kv := range s.Attributes {
			if strings.HasPrefix(string(kv.Key), "db.query.parameter") {
				t.Errorf("span %q has the attribute %s", s.Name, kv.Key)
			}
			if strings.Contains(kv.Value.Emit(), secret) {
				t.Errorf("span %q attribute %s carries the parameter value", s.Name, kv.Key)
			}
		}
	}
	if queries == 0 {
		t.Fatal("no query span recorded")
	}
}

func TestAFailingQuerySpanKeepsTheFailureButNotTheValueInTheError(t *testing.T) {
	ctx, pool, spans := tracedPool(t)
	const secret = "secret-not-a-uuid"

	var id string
	if err := pool.QueryRow(ctx, `SELECT $1::uuid`, secret).Scan(&id); err == nil {
		t.Fatal("the cast of a non-uuid text did not fail")
	}

	var failed bool
	for _, s := range spans.GetSpans() {
		if strings.Contains(s.Status.Description, secret) {
			t.Errorf("span %q status description carries the value", s.Name)
		}
		for _, kv := range s.Attributes {
			if strings.Contains(kv.Value.Emit(), secret) {
				t.Errorf("span %q attribute %s carries the value", s.Name, kv.Key)
			}
		}
		for _, ev := range s.Events {
			if strings.Contains(ev.Name, secret) {
				t.Errorf("span %q event name carries the value", s.Name)
			}
			for _, kv := range ev.Attributes {
				if strings.Contains(kv.Value.Emit(), secret) {
					t.Errorf("span %q event %q attribute %s carries the value", s.Name, ev.Name, kv.Key)
				}
			}
		}
		if s.Name == "SELECT" && s.Status.Code == codes.Error {
			failed = true
			if s.Status.Description != "pg 22P02" {
				t.Errorf("status description = %q, want the error class %q", s.Status.Description, "pg 22P02")
			}
		}
	}
	if !failed {
		t.Error("no SELECT span has the Error status: the failure is invisible")
	}
}

func TestADatabaseSpanCarriesNoConnectionDetails(t *testing.T) {
	ctx, pool, spans := tracedPool(t)

	var n int
	if err := pool.QueryRow(ctx, `SELECT 1`).Scan(&n); err != nil {
		t.Fatal(err)
	}

	recorded := spans.GetSpans()
	if len(recorded) == 0 {
		t.Fatal("no span recorded")
	}
	for _, s := range recorded {
		for _, kv := range s.Attributes {
			switch kv.Key {
			case "user.name", "server.address", "server.port":
				t.Errorf("span %q carries %s", s.Name, kv.Key)
			}
		}
	}
}
