package commands_test

import (
	"context"
	"testing"

	"app/commands"
	"app/models"
	"app/tests"
)

func TestSeedRefusesOutsideLocal(t *testing.T) {
	// No database: the refusal comes before connecting.
	seed := &commands.Seed{DatabaseURL: "postgres://nowhere.invalid/app", Local: false}
	for _, args := range [][]string{nil, {"database"}} {
		err := seed.Run(context.Background(), args)
		if err == nil || err.Error() != "refusing to seed outside local; pass --force" {
			t.Fatalf("Run(%q) = %v, want the refusal", args, err)
		}
	}
}

func TestSeedRunsLocallyOrWithForce(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)
	cases := []struct {
		local bool
		args  []string
	}{
		{true, nil},
		{false, []string{"--force"}},
		{false, []string{"--force", "database"}},
		{false, []string{"database", "--force"}},
	}
	for _, tc := range cases {
		seed := &commands.Seed{DatabaseURL: tests.DatabaseURL(), Local: tc.local}
		if err := seed.Run(ctx, tc.args); err != nil {
			t.Fatalf("Run(%q) local=%v: %v", tc.args, tc.local, err)
		}
	}
	if _, err := models.FindUserByEmail(ctx, db, "test@example.com"); err != nil {
		t.Fatalf("seeded user: %v", err)
	}
	err := (&commands.Seed{DatabaseURL: tests.DatabaseURL()}).Run(ctx, []string{"--force", "nope"})
	if err == nil || err.Error() != `unknown seeder "nope"` {
		t.Fatalf("unknown seeder with --force: %v", err)
	}
}
