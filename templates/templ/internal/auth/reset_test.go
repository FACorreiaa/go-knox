package auth_test

import (
	"context"
	"errors"
	"testing"

	"app/internal/auth"
	"app/tests"
)

func TestCreateAndConsumeResetToken(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)
	token, err := auth.CreateResetToken(ctx, db, "Foo@Example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 43 {
		t.Fatalf("token length %d, want 43", len(token))
	}
	// A second token for the same email replaces the first.
	token2, err := auth.CreateResetToken(ctx, db, "foo@example.com")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := auth.ConsumeResetToken(ctx, tx, "foo@example.com", token); !errors.Is(err, auth.ErrInvalidResetToken) {
		t.Fatalf("old token: %v", err)
	}
	if err := auth.ConsumeResetToken(ctx, tx, "FOO@example.com", token2); err != nil {
		t.Fatalf("new token: %v", err)
	}
	if err := auth.ConsumeResetToken(ctx, tx, "foo@example.com", token2); !errors.Is(err, auth.ErrInvalidResetToken) {
		t.Fatalf("reuse: %v", err)
	}
}
