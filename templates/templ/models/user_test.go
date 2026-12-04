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

func TestFindUserByEmailIgnoresCase(t *testing.T) {
	db := tests.DB(t)
	ctx := context.Background()
	u, err := factories.CreateUser(ctx, db, func(u *models.User) { u.Email = "foo@example.com" })
	if err != nil {
		t.Fatal(err)
	}
	got, err := models.FindUserByEmail(ctx, db, "Foo@Example.COM")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != u.ID {
		t.Fatalf("id = %d, want %d", got.ID, u.ID)
	}
}

func TestCreateUserCaseVariantIsEmailTaken(t *testing.T) {
	db := tests.DB(t)
	ctx := context.Background()
	if _, err := factories.CreateUser(ctx, db, func(u *models.User) { u.Email = "foo@example.com" }); err != nil {
		t.Fatal(err)
	}
	_, err := factories.CreateUser(ctx, db, func(u *models.User) { u.Email = "FOO@example.com" })
	if !errors.Is(err, models.ErrEmailTaken) {
		t.Fatalf("got %v, want ErrEmailTaken", err)
	}
}

func TestUpdatePasswordBumpsSessionVersion(t *testing.T) {
	db := tests.DB(t)
	ctx := context.Background()
	u, err := factories.CreateUser(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err := models.UpdatePassword(ctx, db, u.ID, "new-hash"); err != nil {
		t.Fatal(err)
	}
	got, err := models.FindUser(ctx, db, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Password != "new-hash" || got.SessionVersion != u.SessionVersion+1 {
		t.Fatalf("password %q, session_version %d; want new-hash, %d", got.Password, got.SessionVersion, u.SessionVersion+1)
	}
	if !got.UpdatedAt.After(u.UpdatedAt) {
		t.Fatalf("updated_at not bumped: %v", got.UpdatedAt)
	}
	if err := models.UpdatePassword(ctx, db, 999999, "x"); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("missing user: got %v, want ErrNotFound", err)
	}
}

func TestMarkEmailVerified(t *testing.T) {
	db := tests.DB(t)
	ctx := context.Background()
	u, err := factories.CreateUser(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err := models.MarkEmailVerified(ctx, db, u.ID); err != nil {
		t.Fatal(err)
	}
	got, err := models.FindUser(ctx, db, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.EmailVerifiedAt == nil {
		t.Fatal("email_verified_at still NULL")
	}
}

func TestCurrentUserContext(t *testing.T) {
	if _, ok := models.CurrentUser(context.Background()); ok {
		t.Fatal("empty context has a user")
	}
	u := &models.User{Name: "x"}
	if got, ok := models.CurrentUser(models.WithUser(context.Background(), u)); !ok || got != u {
		t.Fatalf("CurrentUser = %v, %v", got, ok)
	}
}
