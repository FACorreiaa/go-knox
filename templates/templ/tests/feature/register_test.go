package feature_test

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/events"
	ievents "app/internal/events"
	"app/models"
	"app/tests"
)

func validRegister() url.Values {
	return url.Values{
		"name":                  {"Ada Lovelace"},
		"email":                 {"  Ada@Example.COM "},
		"password":              {"correct horse"},
		"password_confirmation": {"correct horse"},
	}
}

func TestRegisterCreatesUserAndLogsIn(t *testing.T) {
	c := tests.New(t)
	assertRedirect(t, c.PostForm("/register", validRegister()), "/dashboard")
	// Logged in, but unverified: the dashboard sends the user to the notice,
	// which shows the welcome flash.
	assertRedirect(t, c.Get("/dashboard"), "/verify-email")
	c.Get("/verify-email").AssertOK().AssertSee("Welcome!")

	u, err := models.FindUserByEmail(context.Background(), tests.DB(t), "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := models.MarkEmailVerified(context.Background(), tests.DB(t), u.ID); err != nil {
		t.Fatal(err)
	}
	c.Get("/dashboard").AssertOK().AssertSee("Ada Lovelace")
	if u.Email != "ada@example.com" {
		t.Fatalf("email stored as %q", u.Email)
	}
}

func TestRegisterValidation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(v url.Values)
		want   string
	}{
		{"missing name", func(v url.Values) { v.Set("name", "") }, "The name field is required."},
		{"bad email", func(v url.Values) { v.Set("email", "nope") }, "The email must be a valid email address."},
		{"no domain", func(v url.Values) { v.Set("email", "a@") }, "The email must be a valid email address."},
		{"no local part", func(v url.Values) { v.Set("email", "@b") }, "The email must be a valid email address."},
		{"display name", func(v url.Values) { v.Set("email", "Name <a@b.c>") }, "The email must be a valid email address."},
		{"two ats", func(v url.Values) { v.Set("email", "a@b@c.d") }, "The email must be a valid email address."},
		{"short password", func(v url.Values) { v.Set("password", "short"); v.Set("password_confirmation", "short") }, "The password must be at least 8 characters."},
		{"mismatch", func(v url.Values) { v.Set("password_confirmation", "different one") }, "The password confirmation does not match."},
		{"73 bytes", func(v url.Values) {
			p := strings.Repeat("a", 73)
			v.Set("password", p)
			v.Set("password_confirmation", p)
		}, "The password must not be greater than 72 bytes."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := tests.New(t)
			v := validRegister()
			tc.mutate(v)
			r := c.PostForm("/register", v).AssertStatus(422).AssertSee(tc.want).AssertDontSee(v.Get("password"))
			if v.Get("name") != "" {
				r.AssertSee("Ada Lovelace")
			}
		})
	}
}

func TestRegisterDuplicateEmailAnyCase(t *testing.T) {
	c := tests.New(t)
	createUser(t, func(u *models.User) { u.Email = "foo@example.com" })
	v := validRegister()
	v.Set("email", "Foo@Example.COM")
	c.PostForm("/register", v).AssertStatus(422).AssertSee("has already been taken")
}

func TestGuestPagesRedirectUsers(t *testing.T) {
	c := tests.New(t)
	tests.LoginAs(c, createUser(t), false)
	assertRedirect(t, c.Get("/login"), "/dashboard")
	assertRedirect(t, c.Get("/register"), "/dashboard")
}

func TestRegisterRateLimited(t *testing.T) {
	c := tests.New(t)
	for i := 0; i < 10; i++ {
		c.PostForm("/register", url.Values{}).AssertStatus(422)
	}
	c.PostForm("/register", url.Values{}).AssertStatus(429)
}

func TestRegisterQueuesVerificationListener(t *testing.T) {
	c := tests.New(t)
	assertRedirect(t, c.PostForm("/register", validRegister()), "/dashboard")
	u, err := models.FindUserByEmail(context.Background(), tests.DB(t), "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	job := rivertest.RequireInserted(context.Background(), t, riverpgxv5.New(tests.DB(t)),
		&ievents.ListenerArgs{Name: "send_verification_email"}, nil)
	var ev events.UserRegistered // jsonb may reformat whitespace, so decode
	if err := json.Unmarshal(job.Args.Event, &ev); err != nil || ev.UserID != u.ID {
		t.Fatalf("event = %s (%v), want user_id %d", job.Args.Event, err, u.ID)
	}
	c.DrainJobs()
	sent := c.Mail().Sent()
	if len(sent) != 1 || sent[0].To != "ada@example.com" {
		t.Fatalf("sent %+v, want one verification mail to ada@example.com", sent)
	}
}
