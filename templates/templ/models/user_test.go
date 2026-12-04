package models_test

import (
	"context"
	"errors"
	"testing"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestCreateAndFindUser(t *testing.T) {
	db := tests.DB(t)
	ctx := context.Background()

	u, err := factories.CreateUser(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if u.ID == 0 {
		t.Fatal("expected ID to be set")
	}

	got, err := models.FindUser(ctx, db, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Email != u.Email {
		t.Fatalf("email = %q, want %q", got.Email, u.Email)
	}

	byEmail, err := models.FindUserByEmail(ctx, db, u.Email)
	if err != nil {
		t.Fatal(err)
	}
	if byEmail.ID != u.ID {
		t.Fatalf("id = %d, want %d", byEmail.ID, u.ID)
	}

	if _, err := models.FindUser(ctx, db, 999999); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}
