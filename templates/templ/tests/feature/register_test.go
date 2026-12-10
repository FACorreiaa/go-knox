package feature_test

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/events"
	ievents "app/internal/events"
	"app/models"
	"app/tests"
	"app/workflows"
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

// registerAndDrain starts a workflows worker, registers Ada and runs the
// jobs until the onboarding workflow's verification mail is sent. The
// workflow then sleeps until the reminder; the test ends without waiting.
//
// Take any pool from tests.DB before calling it: a truncation registered
// after StartWorkflows runs before the worker shuts down.
func registerAndDrain(t *testing.T, c *tests.Client) {
	t.Helper()
	db := tests.DB(t)
	c.StartWorkflows()
	assertRedirect(t, c.PostForm("/register", validRegister()), "/dashboard")
	c.DrainJobs() // runs start_onboarding, which enqueues the workflow
	deadline := time.Now().Add(15 * time.Second)
	for {
		var n int
		if err := db.QueryRow(context.Background(),
			`SELECT count(*) FROM river_job WHERE kind = 'send_verification_email'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no send_verification_email job after 15s")
		}
		time.Sleep(20 * time.Millisecond)
	}
	c.DrainJobs()
}

func TestRegisterQueuesOnboardingListener(t *testing.T) {
	c := tests.New(t)
	db := tests.DB(t)
	registerAndDrain(t, c)
	u, err := models.FindUserByEmail(context.Background(), db, "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	job := rivertest.RequireInserted(context.Background(), t, riverpgxv5.New(db),
		&ievents.ListenerArgs{Name: "start_onboarding"}, nil)
	var ev events.UserRegistered // jsonb may reformat whitespace, so decode
	if err := json.Unmarshal(job.Args.Event, &ev); err != nil || ev.UserID != u.ID {
		t.Fatalf("event = %s (%v), want user_id %d", job.Args.Event, err, u.ID)
	}
	sent := c.Mail().Sent()
	if len(sent) != 1 || sent[0].To != "ada@example.com" {
		t.Fatalf("sent %+v, want one verification mail to ada@example.com", sent)
	}
}

// Without a worker the workflow is only enqueued: its row exists, by name.
func TestRegisterStartsOnboarding(t *testing.T) {
	c := tests.New(t)
	assertRedirect(t, c.PostForm("/register", validRegister()), "/dashboard")
	c.DrainJobs()
	u, err := models.FindUserByEmail(context.Background(), tests.DB(t), "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	var name string
	if err := tests.DB(t).QueryRow(context.Background(),
		`SELECT name FROM dbos.workflow_status WHERE workflow_uuid = $1`, workflows.OnboardingID(u.ID)).Scan(&name); err != nil {
		t.Fatalf("onboarding workflow row: %v", err)
	}
	if name != "onboarding" {
		t.Fatalf("workflow name %q, want onboarding", name)
	}
}
