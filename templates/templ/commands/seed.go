package commands

import (
	"context"
	"errors"
	"fmt"

	"app/database"
	"app/database/seeders"
)

// Seed runs every seeder, or only the one named in its arguments. Outside
// APP_ENV=local it refuses unless the arguments include --force.
type Seed struct {
	DatabaseURL string
	Local       bool // config.IsLocal()
}

func (*Seed) Name() string { return "db:seed" }
func (*Seed) Description() string {
	return "Seed the database (db:seed [<name>]; --force outside local)"
}

func (c *Seed) Run(ctx context.Context, args []string) error {
	force := false
	var rest []string
	for _, a := range args {
		if a == "--force" {
			force = true
		} else {
			rest = append(rest, a)
		}
	}
	if !c.Local && !force {
		return errors.New("refusing to seed outside local; pass --force")
	}
	var only string
	if len(rest) > 0 {
		only = rest[0]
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
