package commands

import (
	"context"
	"fmt"

	"app/database"
)

// Migrate applies pending migrations.
type Migrate struct{ DatabaseURL string }

func (*Migrate) Name() string        { return "migrate" }
func (*Migrate) Description() string { return "Run the database migrations" }

func (c *Migrate) Run(ctx context.Context, _ []string) error {
	pool, err := database.Connect(ctx, c.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := database.Migrate(ctx, pool); err != nil {
		return err
	}
	fmt.Println("Migrated.")
	return nil
}

// MigrateFresh drops everything and migrates from scratch.
type MigrateFresh struct{ DatabaseURL string }

func (*MigrateFresh) Name() string        { return "migrate:fresh" }
func (*MigrateFresh) Description() string { return "Drop all tables and re-run the migrations" }

func (c *MigrateFresh) Run(ctx context.Context, _ []string) error {
	pool, err := database.Connect(ctx, c.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := database.Fresh(ctx, pool); err != nil {
		return err
	}
	fmt.Println("Dropped all tables and migrated.")
	return nil
}
