// Package db opens the Postgres pool and applies the embedded migrations.
package db

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Open builds the pool with a tracer that makes a client span per query,
// named by the SQL operation. A span may carry the statement text with its
// placeholders; it never carries a parameter value (the tracer records none
// unless WithIncludeQueryParameters is passed, which must never be added
// here), nor an error message (Postgres quotes the offending value, so a
// failed span gets the error class only, see tracer.go), nor the connection
// details. The span's tracer comes from the global provider at this call;
// with none configured it is a no-op.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("db: open: %w", err)
	}
	cfg.ConnConfig.Tracer = newTracer()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db: open: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("db: ping: %w", err)
	}
	return pool, nil
}

// MigrationLockKey is the namespace of the advisory lock Migrate holds; the
// second key is the schema, so the migrations of one schema run one at a
// time while parallel test schemas never wait on each other.
const MigrationLockKey int32 = 0x7473 // "ts"

// Migrate applies, in file-name order, each migration not yet recorded in
// schema_migrations, one transaction per file. It holds a session advisory
// lock on one connection for the whole run, so two processes starting
// together migrate one after the other. The lock needs a direct connection:
// a transaction-mode pooler would not keep the session.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("db: acquire: %w", err)
	}
	defer conn.Release()
	// The key is read once: a migration that changed the search path must not
	// make the unlock target another key.
	var schemaKey int32
	if err := conn.QueryRow(ctx, `SELECT hashtext(current_schema())`).Scan(&schemaKey); err != nil {
		return fmt.Errorf("db: migration lock key: %w", err)
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1, $2)`, MigrationLockKey, schemaKey); err != nil {
		return fmt.Errorf("db: migration lock: %w", err)
	}
	defer func() {
		// A session that cannot unlock, or whose unlock finds no lock, is
		// closed: Postgres then releases its locks, and the pool drops the
		// connection.
		bg := context.WithoutCancel(ctx)
		var unlocked bool
		if err := conn.QueryRow(bg, `SELECT pg_advisory_unlock($1, $2)`, MigrationLockKey, schemaKey).Scan(&unlocked); err != nil || !unlocked {
			_ = conn.Conn().Close(bg)
		}
	}()
	return apply(ctx, conn)
}

// Pending counts the migrations of this build not yet recorded in
// schema_migrations. A schema without the table has every one of them
// pending. A version recorded that this build does not know is a newer
// schema, as after a revert, and is not counted.
func Pending(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return 0, err
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return 0, fmt.Errorf("db: schema_migrations: %w", err)
	}
	if !exists {
		return len(names), nil
	}
	var applied int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE version = ANY($1)`, names).Scan(&applied); err != nil {
		return 0, fmt.Errorf("db: schema_migrations: %w", err)
	}
	return len(names) - applied, nil
}

// Ensure leaves the schema ready for this build, or refuses. With migrate it
// applies what is pending. Without, something else ran the migrations, and a
// schema still behind is an error: serving on it would fail request by
// request instead of at the start.
func Ensure(ctx context.Context, pool *pgxpool.Pool, migrate bool) error {
	if migrate {
		return Migrate(ctx, pool)
	}
	pending, err := Pending(ctx, pool)
	if err != nil {
		return err
	}
	if pending > 0 {
		return fmt.Errorf(`db: %d migrations pending: run "api migrate" before starting the server`, pending)
	}
	return nil
}

// apply is the migration run itself, on the locked connection.
func apply(ctx context.Context, conn *pgxpool.Conn) error {
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("db: schema_migrations: %w", err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		var applied bool
		if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, name).Scan(&applied); err != nil {
			return err
		}
		if applied {
			continue
		}
		sql, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		// No arguments: pgx uses the simple protocol, which runs every
		// statement in the file.
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("db: %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}
