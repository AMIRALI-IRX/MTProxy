package repositories

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Migration SQL files live in internal/repositories/migrations/ (the single
// canonical copy) and are embedded from there.
//
//go:embed migrations/*.sql
var migrationsFS embed.FS

type DB struct {
	Pool *pgxpool.Pool
	log  *slog.Logger
}

// Connect opens the pool and waits for PostgreSQL with retries. It fails with
// a clear error if the database stays unreachable.
func Connect(ctx context.Context, url string, log *slog.Logger) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("invalid DATABASE_URL: %w", err)
	}
	cfg.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create connection pool: %w", err)
	}
	var lastErr error
	for attempt := 1; attempt <= 10; attempt++ {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		lastErr = pool.Ping(pingCtx)
		cancel()
		if lastErr == nil {
			return &DB{Pool: pool, log: log}, nil
		}
		log.Warn("database not reachable, retrying", "attempt", attempt, "error", lastErr)
		select {
		case <-ctx.Done():
			pool.Close()
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	pool.Close()
	return nil, fmt.Errorf("database unreachable after 10 attempts: %w", lastErr)
}

func (d *DB) Close() { d.Pool.Close() }

func (d *DB) Ping(ctx context.Context) error { return d.Pool.Ping(ctx) }

// MutationLockKey serializes panel mutations that change desired proxy
// state (subscription/node/settings edits and the deployments they queue).
// Without it two concurrent edits could queue deployments out of order and
// a stale desired-state payload would supersede the newer one on a node.
const MutationLockKey = 727001

// WithAdvisoryLock runs fn while holding a PostgreSQL session advisory lock.
func (d *DB) WithAdvisoryLock(ctx context.Context, key int64, fn func() error) error {
	conn, err := d.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, key); err != nil {
		return err
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.Exec(unlockCtx, `SELECT pg_advisory_unlock($1)`, key)
	}()
	return fn()
}

// Migrate applies pending numbered .sql migrations, tracked in schema_migrations.
func (d *DB) Migrate(ctx context.Context) error {
	if _, err := d.Pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	if _, err := d.Pool.Exec(ctx, `ALTER TABLE schema_migrations
		ADD COLUMN IF NOT EXISTS checksum TEXT NOT NULL DEFAULT ''`); err != nil {
		return fmt.Errorf("schema_migrations checksum column: %w", err)
	}
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := []string{}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		sqlBytes, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(sqlBytes)
		checksum := hex.EncodeToString(sum[:])
		tx, err := d.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		// Serialize concurrent instances starting against the same database
		// and re-check applied state inside the lock.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, MutationLockKey+1); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		var storedChecksum string
		err = tx.QueryRow(ctx, `SELECT checksum FROM schema_migrations WHERE version=$1`, name).Scan(&storedChecksum)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			_ = tx.Rollback(ctx)
			return err
		}
		if err == nil {
			_ = tx.Rollback(ctx)
			if storedChecksum != "" && storedChecksum != checksum {
				d.log.Warn("applied migration file changed since it was applied; the database was NOT re-migrated",
					"file", name)
			}
			continue
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version, checksum) VALUES($1,$2)`, name, checksum); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("migration %s record: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		d.log.Info("migration applied", "file", name)
	}
	return nil
}
