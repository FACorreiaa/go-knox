package auth_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexedwards/scs/v2"
	"github.com/alexedwards/scs/v2/memstore"

	"app/database/factories"
	"app/internal/auth"
	"app/models"
	"app/tests"
)

func TestHashPasswordRejectsOver72Bytes(t *testing.T) {
	if _, err := auth.HashPassword(strings.Repeat("a", 73)); !errors.Is(err, auth.ErrPasswordTooLong) {
		t.Fatalf("got %v, want ErrPasswordTooLong", err)
	}
	if _, err := auth.HashPassword(strings.Repeat("a", 72)); err != nil {
		t.Fatalf("72 bytes: %v", err)
	}
}

func TestAttemptMixedCaseEmail(t *testing.T) {
	db := tests.DB(t)
	ctx := context.Background()
	u, err := factories.CreateUser(ctx, db, func(u *models.User) { u.Email = "foo@example.com" })
	if err != nil {
		t.Fatal(err)
	}
	got, err := auth.Attempt(ctx, db, "FOO@Example.com", "password")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != u.ID {
		t.Fatalf("id = %d, want %d", got.ID, u.ID)
	}
}

func TestAttemptUnknownEmailAndWrongPasswordSameError(t *testing.T) {
	db := tests.DB(t)
	ctx := context.Background()
	u, err := factories.CreateUser(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Attempt(ctx, db, "nobody@example.com", "password"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("unknown email: got %v, want ErrInvalidCredentials", err)
	}
	if _, err := auth.Attempt(ctx, db, u.Email, "wrong"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("wrong password: got %v, want ErrInvalidCredentials", err)
	}
}

func TestIntendedRejectsOffsiteTargets(t *testing.T) {
	sm := scs.New()
	sm.Store = memstore.NewWithCleanupInterval(0)
	for _, tc := range []struct{ stored, want string }{
		{"/dashboard?x=1", "/dashboard?x=1"},
		{"//evil.com", "/x"},
		{"/\\evil.com", "/x"},
		{"https://evil.com", "/x"},
		{"", "/x"},
	} {
		t.Run(tc.stored, func(t *testing.T) {
			ctx, err := sm.Load(context.Background(), "")
			if err != nil {
				t.Fatal(err)
			}
			sm.Put(ctx, auth.IntendedKey, tc.stored)
			if got := auth.Intended(ctx, sm, "/x"); got != tc.want {
				t.Fatalf("Intended = %q, want %q", got, tc.want)
			}
			if sm.Exists(ctx, auth.IntendedKey) {
				t.Fatal("intended URL not popped")
			}
		})
	}
}

func TestSetIntendedOnlyRemembersGet(t *testing.T) {
	sm := scs.New()
	sm.Store = memstore.NewWithCleanupInterval(0)
	ctx, err := sm.Load(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	auth.SetIntended(ctx, sm, httptest.NewRequest("POST", "/posts?a=1", nil))
	if got := auth.Intended(ctx, sm, "/x"); got != "/x" {
		t.Fatalf("after POST: Intended = %q, want fallback", got)
	}
	auth.SetIntended(ctx, sm, httptest.NewRequest("GET", "/posts?a=1", nil))
	if got := auth.Intended(ctx, sm, "/x"); got != "/posts?a=1" {
		t.Fatalf("after GET: Intended = %q, want /posts?a=1", got)
	}
}
