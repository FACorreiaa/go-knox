package accounts_test

import (
	"context"
	"strings"
	"testing"

	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/database/factories"
	"app/internal/accounts"
	"app/internal/auth"
	ievents "app/internal/events"
	"app/jobs"
	"app/models"
	"app/services"
	"app/tests"
)

// newServices builds the app on the test database and returns its services,
// wired as the server uses them (listeners registered).
func newServices(t *testing.T) *services.Services {
	t.Helper()
	var svc *services.Services
	tests.New(t, tests.WithServices(func(s *services.Services) { svc = s }))
	return svc
}

func validRegister() accounts.RegisterInput {
	return accounts.RegisterInput{
		Name:                 "Ada Lovelace",
		Email:                "ada@example.com",
		Password:             "correct horse",
		PasswordConfirmation: "correct horse",
	}
}

func countJobs(t *testing.T, kind string) int {
	t.Helper()
	var n int
	if err := tests.DB(t).QueryRow(context.Background(),
		`SELECT count(*) FROM river_job WHERE kind = $1`, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRegister(t *testing.T) {
	ctx := context.Background()

	t.Run("creates the user and queues the listener", func(t *testing.T) {
		s := newServices(t)
		u, errs, err := accounts.Register(ctx, s, validRegister())
		if err != nil || len(errs) != 0 {
			t.Fatalf("Register: errs=%v err=%v", errs, err)
		}
		found, err := models.FindUserByEmail(ctx, tests.DB(t), "ada@example.com")
		if err != nil {
			t.Fatal(err)
		}
		if found.ID != u.ID || found.Name != "Ada Lovelace" {
			t.Fatalf("stored %+v, returned %+v", found, u)
		}
		rivertest.RequireInserted(ctx, t, riverpgxv5.New(tests.DB(t)),
			&ievents.ListenerArgs{Name: "start_onboarding"}, nil)
	})

	t.Run("normalises the email", func(t *testing.T) {
		s := newServices(t)
		in := validRegister()
		in.Email = "  Ada@Example.COM "
		u, errs, err := accounts.Register(ctx, s, in)
		if err != nil || len(errs) != 0 {
			t.Fatalf("Register: errs=%v err=%v", errs, err)
		}
		if u.Email != "ada@example.com" {
			t.Fatalf("returned email %q", u.Email)
		}
		if _, err := models.FindUserByEmail(ctx, tests.DB(t), "ada@example.com"); err != nil {
			t.Fatalf("stored email: %v", err)
		}
	})

	t.Run("requires a name", func(t *testing.T) {
		s := newServices(t)
		in := validRegister()
		in.Name = "   "
		u, errs, err := accounts.Register(ctx, s, in)
		if err != nil || u != nil {
			t.Fatalf("u=%v err=%v", u, err)
		}
		if errs["name"] != "The name field is required." {
			t.Fatalf("errs = %v", errs)
		}
	})

	t.Run("refuses a taken email", func(t *testing.T) {
		s := newServices(t)
		if _, err := factories.CreateUser(ctx, tests.DB(t), func(u *models.User) { u.Email = "ada@example.com" }); err != nil {
			t.Fatal(err)
		}
		in := validRegister()
		in.Email = "Ada@Example.com"
		u, errs, err := accounts.Register(ctx, s, in)
		if err != nil || u != nil {
			t.Fatalf("u=%v err=%v", u, err)
		}
		if errs["email"] != "The email has already been taken." {
			t.Fatalf("errs = %v", errs)
		}
		if n := countJobs(t, "listener:start_onboarding"); n != 0 {
			t.Fatalf("%d listener jobs, want 0", n)
		}
	})
}

func TestResetPassword(t *testing.T) {
	ctx := context.Background()

	t.Run("refuses a bad token", func(t *testing.T) {
		s := newServices(t)
		db := tests.DB(t)
		if _, err := factories.CreateUser(ctx, db, func(u *models.User) { u.Email = "ada@example.com" }); err != nil {
			t.Fatal(err)
		}
		if _, err := auth.CreateResetToken(ctx, db, "ada@example.com"); err != nil {
			t.Fatal(err)
		}
		errs, err := accounts.ResetPassword(ctx, s, accounts.ResetInput{
			Token: "not-the-token", Email: "ada@example.com",
			Password: "brand new pass", PasswordConfirmation: "brand new pass",
		})
		if err != nil {
			t.Fatal(err)
		}
		if errs["email"] != "This password reset token is invalid." {
			t.Fatalf("errs = %v", errs)
		}
	})

	t.Run("sets the password and revokes API tokens", func(t *testing.T) {
		s := newServices(t)
		db := tests.DB(t)
		u, err := factories.CreateUser(ctx, db, func(u *models.User) { u.Email = "ada@example.com" })
		if err != nil {
			t.Fatal(err)
		}
		if _, err := auth.IssueToken(ctx, db, u.ID, "cli", nil); err != nil {
			t.Fatal(err)
		}
		token, err := auth.CreateResetToken(ctx, db, u.Email)
		if err != nil {
			t.Fatal(err)
		}
		errs, err := accounts.ResetPassword(ctx, s, accounts.ResetInput{
			Token: token, Email: " Ada@Example.com ",
			Password: "brand new pass", PasswordConfirmation: "brand new pass",
		})
		if err != nil || len(errs) != 0 {
			t.Fatalf("ResetPassword: errs=%v err=%v", errs, err)
		}
		if _, err := auth.Attempt(ctx, db, u.Email, "brand new pass"); err != nil {
			t.Fatalf("new password: %v", err)
		}
		var n int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM personal_access_tokens WHERE user_id = $1`, u.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("%d API tokens left, want 0", n)
		}
	})
}

func TestRequestPasswordReset(t *testing.T) {
	ctx := context.Background()

	t.Run("invalid email queues nothing", func(t *testing.T) {
		s := newServices(t)
		errs, err := accounts.RequestPasswordReset(ctx, s, "not-an-email")
		if err != nil {
			t.Fatal(err)
		}
		if errs["email"] != "The email must be a valid email address." {
			t.Fatalf("errs = %v", errs)
		}
		if n := countJobs(t, jobs.SendPasswordResetArgs{}.Kind()); n != 0 {
			t.Fatalf("%d reset jobs, want 0", n)
		}
	})

	t.Run("valid email queues the mail", func(t *testing.T) {
		s := newServices(t)
		errs, err := accounts.RequestPasswordReset(ctx, s, " Ada@Example.com ")
		if err != nil || len(errs) != 0 {
			t.Fatalf("errs=%v err=%v", errs, err)
		}
		job := rivertest.RequireInserted(ctx, t, riverpgxv5.New(tests.DB(t)), &jobs.SendPasswordResetArgs{}, nil)
		if job.Args.Email != "ada@example.com" {
			t.Fatalf("job email %q", job.Args.Email)
		}
	})
}

func TestValidatePassword(t *testing.T) {
	cases := []struct {
		name, password, confirmation, want string
	}{
		{"7 bytes", "1234567", "1234567", "The password must be at least 8 characters."},
		{"73 bytes", strings.Repeat("a", 73), strings.Repeat("a", 73), "The password must not be greater than 72 bytes."},
		{"mismatch", "correct horse", "correct horsf", "The password confirmation does not match."},
		{"ok", "correct horse", "correct horse", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := accounts.ValidatePassword(tc.password, tc.confirmation); got != tc.want {
				t.Fatalf("ValidatePassword = %q, want %q", got, tc.want)
			}
		})
	}
}
