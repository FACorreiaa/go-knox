// Package tests holds helpers shared by the test suites.
package tests

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"app/database"
)

const defaultTestURL = "postgres://postgres:postgres@localhost:54329/app_test?sslmode=disable"

var (
	once sync.Once
	pool *pgxpool.Pool
	perr error
)

// DB returns the process-wide test pool, creating and migrating the test
// database on first use. When the test finishes every table in schema public
// is truncated except goose_db_version and river_migration, and so is every
// table in schema dbos except dbos_migrations.
// Tests using it must not call t.Parallel().
func DB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	migrated(t)
	t.Cleanup(func() {
		if err := truncateAll(context.Background(), pool); err != nil {
			t.Errorf("truncate: %v", err)
		}
	})
	return pool
}

// migrated creates and migrates the test database on first use, without
// registering a truncation.
func migrated(t *testing.T) {
	t.Helper()
	once.Do(func() { pool, perr = setup(context.Background()) })
	if perr != nil {
		t.Fatalf("test database: %v", perr)
	}
}

// truncateAll empties every table in schema public and schema dbos, including
// ones added after this helper was written, except the migration bookkeeping
// tables.
func truncateAll(ctx context.Context, p *pgxpool.Pool) error {
	rows, err := p.Query(ctx, `SELECT schemaname, tablename FROM pg_tables
		WHERE (schemaname = 'public' AND tablename NOT IN ('goose_db_version', 'river_migration'))
		   OR (schemaname = 'dbos' AND tablename <> 'dbos_migrations')
		ORDER BY schemaname, tablename`)
	if err != nil {
		return err
	}
	type table struct{ schema, name string }
	tables, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (table, error) {
		var t table
		return t, r.Scan(&t.schema, &t.name)
	})
	if err != nil {
		return err
	}
	if len(tables) == 0 {
		return nil
	}
	quoted := make([]string, len(tables))
	for i, t := range tables {
		quoted[i] = pgx.Identifier{t.schema, t.name}.Sanitize()
	}
	_, err = p.Exec(ctx, `TRUNCATE `+strings.Join(quoted, ", ")+` RESTART IDENTITY CASCADE`)
	return err
}

// DatabaseURL is the test database URL (TEST_DATABASE_URL or the default).
func DatabaseURL() string {
	if raw := os.Getenv("TEST_DATABASE_URL"); raw != "" {
		return raw
	}
	return defaultTestURL
}

func setup(ctx context.Context) (*pgxpool.Pool, error) {
	raw := DatabaseURL()
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse TEST_DATABASE_URL: %w", err)
	}
	dbName := u.Path[1:]
	if dbName == "" {
		return nil, errors.New("TEST_DATABASE_URL has no database name")
	}
	if err := ensureDatabase(ctx, u, dbName); err != nil {
		return nil, err
	}
	p, err := database.Connect(ctx, raw)
	if err != nil {
		return nil, err
	}
	if err := database.Migrate(ctx, p); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// ensureDatabase creates dbName through the server's "postgres" database if it is missing.
func ensureDatabase(ctx context.Context, u *url.URL, dbName string) error {
	admin := *u
	admin.Path = "/postgres"
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, admin.String())
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer conn.Close(ctx)

	var exists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, dbName).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err = conn.Exec(ctx, `CREATE DATABASE `+pgx.Identifier{dbName}.Sanitize())
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "42P04" { // duplicate_database: lost a race
		return nil
	}
	return err
}
