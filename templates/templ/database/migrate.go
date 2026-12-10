package database

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/dbos-inc/dbos-transact-golang/dbos"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"app/database/migrations"
)

// Migrate applies the app's goose migrations, then River's own schema, then
// DBOS's system schema (dbos).
//
// One session-level advisory lock, held on a dedicated connection, wraps all
// steps so concurrent callers (several replicas booting, parallel tests)
// serialise instead of racing. Because that lock already covers goose, goose
// runs without its own session locker; adding one would only double-lock.
func Migrate(ctx context.Context, pool *pgxpool.Pool) (err error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire migrate connection: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtext('goknox-migrate'))`); err != nil {
		return fmt.Errorf("lock migrations: %w", err)
	}
	defer func() {
		// Use a fresh context so the unlock still runs after cancellation.
		// If it fails, destroy the connection: closing it drops the session lock.
		if _, uerr := conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtext('goknox-migrate'))`); uerr != nil {
			_ = conn.Conn().Close(context.WithoutCancel(ctx))
		}
	}()

	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		return fmt.Errorf("create goose provider: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}

	rm, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("create river migrator: %w", err)
	}
	if _, err := rm.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("run river migrations: %w", err)
	}
	if err := dbos.Migrate(ctx, pool.Config().ConnString(), dbos.WithMigrateSchema("dbos"), dbos.WithMigrateLogger(slog.New(slog.DiscardHandler))); err != nil {
		return fmt.Errorf("run dbos migrations: %w", err)
	}
	return nil
}

// Fresh drops the public and dbos schemas, recreates public and migrates from scratch.
func Fresh(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, `DROP SCHEMA public CASCADE; DROP SCHEMA IF EXISTS dbos CASCADE; CREATE SCHEMA public`); err != nil {
		return fmt.Errorf("reset schema: %w", err)
	}
	return Migrate(ctx, pool)
}
