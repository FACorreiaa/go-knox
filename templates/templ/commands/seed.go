package commands

import (
	"context"
	"fmt"

	"app/database"
	"app/database/seeders"
)

// Seed runs every seeder, or only the one named in args[0].
type Seed struct{ DatabaseURL string }

func (*Seed) Name() string        { return "db:seed" }
func (*Seed) Description() string { return "Seed the database (optionally: db:seed <name>)" }

func (c *Seed) Run(ctx context.Context, args []string) error {
	var only string
	if len(args) > 0 {
		only = args[0]
	}
	var selected []seeders.Seeder
	for _, s := range seeders.All {
		if only == "" || s.Name == only {
			selected = append(selected, s)
		}
	}
	if len(selected) == 0 {
		return fmt.Errorf("unknown seeder %q", only)
	}

	pool, err := database.Connect(ctx, c.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	for _, s := range selected {
		if err := s.Run(ctx, pool); err != nil {
			return fmt.Errorf("seeder %s: %w", s.Name, err)
		}
		fmt.Println("Seeded:", s.Name)
	}
	return nil
}
