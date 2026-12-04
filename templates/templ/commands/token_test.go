package commands_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"app/commands"
	"app/database/factories"
	"app/internal/auth"
	"app/models"
	"app/tests"
)

func TestTokenCreateAndPruneCommands(t *testing.T) {
	db := tests.DB(t)
	ctx := context.Background()
	u := mustUser(t)

	var out bytes.Buffer
	create := &commands.TokenCreate{DatabaseURL: tests.DatabaseURL(), Out: &out}
	if err := create.Run(ctx, []string{u.Email, "cli", "--expires", "720h"}); err != nil {
		t.Fatal(err)
	}
	plain := strings.TrimSpace(out.String())
	if strings.Contains(plain, "\n") || !strings.Contains(plain, "|") {
		t.Fatalf("output = %q", out.String())
	}
	pat, err := auth.FindToken(ctx, db, plain)
	if err != nil {
		t.Fatalf("FindToken: %v", err)
	}
	if pat.ExpiresAt == nil || pat.ExpiresAt.Before(time.Now().Add(719*time.Hour)) {
		t.Fatalf("expires_at = %v", pat.ExpiresAt)
	}
	if err := create.Run(ctx, []string{"nobody@example.com", "cli"}); err == nil {
		t.Fatal("unknown email accepted")
	}
	if err := create.Run(ctx, []string{u.Email}); err == nil {
		t.Fatal("missing name accepted")
	}

	forever, err := auth.IssueToken(ctx, db, u.ID, "forever", nil)
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	expired, err := auth.IssueToken(ctx, db, u.ID, "expired", &past)
	if err != nil {
		t.Fatal(err)
	}
	var pruneOut bytes.Buffer
	if err := (&commands.TokenPrune{DatabaseURL: tests.DatabaseURL(), Out: &pruneOut}).Run(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got := pruneOut.String(); got != "Pruned tokens: 1\n" {
		t.Fatalf("token:prune output = %q", got)
	}
	if _, err := auth.FindToken(ctx, db, forever); err != nil {
		t.Fatalf("forever pruned: %v", err)
	}
	if _, err := auth.FindToken(ctx, db, plain); err != nil {
		t.Fatalf("unexpired pruned: %v", err)
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM personal_access_tokens`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("rows = %d, %v (expired %q should be gone)", n, err, expired)
	}
}

func mustUser(t *testing.T) *models.User {
	t.Helper()
	u, err := factories.CreateUser(context.Background(), tests.DB(t))
	if err != nil {
		t.Fatal(err)
	}
	return u
}
