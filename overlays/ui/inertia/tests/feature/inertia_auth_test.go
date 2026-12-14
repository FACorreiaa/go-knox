// Inertia tests of the auth pages: the component and props each one sends,
// and the Inertia answer to a form post (a 303 back with props.errors, or a
// 303 on with a flash). The UI-neutral flows are in the shared flow_test.go.
package feature_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/internal/accounts"
	"app/internal/auth"
	"app/jobs"
	"app/models"
	"app/tests"
)

// pageFlash returns page.flash, or an empty map when the page has none.
func pageFlash(page map[string]any) map[string]any {
	f, _ := page["flash"].(map[string]any)
	return f
}

// propErrors returns props.errors, or an empty map when there are none.
func propErrors(props map[string]any) map[string]any {
	e, _ := props["errors"].(map[string]any)
	return e
}

// from returns a client that sends a Referer for path on the test host, as
// a browser posting the form on that page does.
func from(c *tests.Client, path string) *tests.Client {
	return c.WithHeader("Referer", "http://example.test"+path)
}

func TestInertiaGuestPages(t *testing.T) {
	c, _ := inertiaClient(t)
	for path, component := range map[string]string{
		"/register":        "Auth/Register",
		"/login":           "Auth/Login",
		"/forgot-password": "Auth/ForgotPassword",
	} {
		c.Inertia(http.MethodGet, path, nil).AssertOK().AssertInertia(component)
		// A full page load carries the same page object.
		c.Get(path).AssertOK().AssertInertia(component)
	}
}

func TestInertiaRegister(t *testing.T) {
	c, _ := inertiaClient(t)
	res := from(c, "/register").Inertia(http.MethodPost, "/register", map[string]any{
		"name":                  "Ada Lovelace",
		"email":                 "  Ada@Example.COM ",
		"password":              "correct horse",
		"password_confirmation": "correct horse",
	})
	assertRedirect(t, res, "/dashboard")

	ctx := context.Background()
	u, err := models.FindUserByEmail(ctx, tests.DB(t), "ada@example.com")
	if err != nil {
		t.Fatalf("user not created: %v", err)
	}
	if u.Name != "Ada Lovelace" {
		t.Fatalf("name = %q", u.Name)
	}
	if err := models.MarkEmailVerified(ctx, tests.DB(t), u.ID); err != nil {
		t.Fatal(err)
	}
	page := c.Inertia(http.MethodGet, "/dashboard", nil).AssertOK().InertiaPage()
	if got := pageFlash(page)["success"]; got != accounts.WelcomeStatus {
		t.Fatalf("flash.success = %v, want %q", got, accounts.WelcomeStatus)
	}
}

// An unverified user lands on the notice through the auth middleware's
// redirect, and the welcome flash survives it.
func TestInertiaRegisterFlashSurvivesVerifyRedirect(t *testing.T) {
	c, _ := inertiaClient(t)
	assertRedirect(t, c.Inertia(http.MethodPost, "/register", map[string]any{
		"name": "Ada Lovelace", "email": "ada@example.com",
		"password": "correct horse", "password_confirmation": "correct horse",
	}), "/dashboard")
	assertRedirect(t, c.Inertia(http.MethodGet, "/dashboard", nil), "/verify-email")
	page := c.Inertia(http.MethodGet, "/verify-email", nil).AssertOK().InertiaPage()
	if got := pageFlash(page)["success"]; got != accounts.WelcomeStatus {
		t.Fatalf("flash.success = %v, want %q", got, accounts.WelcomeStatus)
	}
}

func TestInertiaRegisterErrorsShowOnce(t *testing.T) {
	c, _ := inertiaClient(t)
	res := from(c, "/register").Inertia(http.MethodPost, "/register", map[string]any{
		"name": "Ada", "email": "not-an-email", "password": "short", "password_confirmation": "short",
	})
	assertRedirect(t, res, "/register")

	p := c.Inertia(http.MethodGet, "/register", nil).AssertOK().AssertInertia("Auth/Register")
	errs := propErrors(p)
	if errs["email"] == nil || errs["password"] == nil {
		t.Fatalf("props.errors = %v, want email and password", p["errors"])
	}
	p = c.Inertia(http.MethodGet, "/register", nil).AssertOK().AssertInertia("Auth/Register")
	if errs := propErrors(p); len(errs) != 0 {
		t.Fatalf("errors shown twice: %v", errs)
	}
	if _, err := models.FindUserByEmail(context.Background(), tests.DB(t), "not-an-email"); err == nil {
		t.Fatal("an invalid registration created a user")
	}
}

func TestInertiaLogin(t *testing.T) {
	c, _ := inertiaClient(t)
	u := createUser(t, verified)

	// Wrong password and unknown email give the same error.
	for _, email := range []string{u.Email, "nobody@example.com"} {
		res := from(c, "/login").Inertia(http.MethodPost, "/login",
			map[string]any{"email": email, "password": "wrong password"})
		assertRedirect(t, res, "/login")
		p := c.Inertia(http.MethodGet, "/login", nil).AssertOK().AssertInertia("Auth/Login")
		if got := propErrors(p)["email"]; got != accounts.FailedLogin {
			t.Fatalf("%s: errors.email = %v, want %q", email, got, accounts.FailedLogin)
		}
	}
	assertRedirect(t, c.Inertia(http.MethodGet, "/dashboard", nil), "/login")

	assertRedirect(t, c.Inertia(http.MethodPost, "/login",
		map[string]any{"email": " " + strings.ToUpper(u.Email), "password": "password"}), "/dashboard")
	p := c.Inertia(http.MethodGet, "/dashboard", nil).AssertOK().AssertInertia("Dashboard")
	user, _ := p["auth"].(map[string]any)["user"].(map[string]any)
	if user["email"] != u.Email {
		t.Fatalf("props.auth.user = %v", user)
	}
}

// assertRemembered checks that res set a persistent session cookie when
// remember is true, and a browser-session one otherwise, as the Templ
// remember-me test does.
func assertRemembered(t *testing.T, res *tests.Response, remember bool) {
	t.Helper()
	const month = 29 * 24 * time.Hour
	cks := res.Cookies("session")
	if len(cks) != 1 {
		t.Fatalf("session cookies = %q", res.Header.Values("Set-Cookie"))
	}
	if remember && cks[0].MaxAge < int(month.Seconds()) {
		t.Fatalf("remember: cookie Max-Age = %d, want > 29 days", cks[0].MaxAge)
	}
	if !remember && (cks[0].MaxAge != 0 || !cks[0].Expires.IsZero()) {
		t.Fatalf("no remember: cookie Max-Age %d, Expires %v; want a session cookie", cks[0].MaxAge, cks[0].Expires)
	}
}

// remember is read as a bool: JSON true (Inertia) or a checkbox's "on" (a
// plain form, or a JSON string). Anything else is false, as in Templ.
func TestInertiaLoginRemember(t *testing.T) {
	cases := []struct {
		name     string
		post     func(c *tests.Client, email string) *tests.Response
		remember bool
	}{
		{"json true", func(c *tests.Client, email string) *tests.Response {
			return c.Inertia(http.MethodPost, "/login", map[string]any{"email": email, "password": "password", "remember": true})
		}, true},
		{"json false", func(c *tests.Client, email string) *tests.Response {
			return c.Inertia(http.MethodPost, "/login", map[string]any{"email": email, "password": "password", "remember": false})
		}, false},
		{"json on", func(c *tests.Client, email string) *tests.Response {
			return c.Inertia(http.MethodPost, "/login", map[string]any{"email": email, "password": "password", "remember": "on"})
		}, true},
		{"json string true", func(c *tests.Client, email string) *tests.Response {
			return c.Inertia(http.MethodPost, "/login", map[string]any{"email": email, "password": "password", "remember": "true"})
		}, false},
		{"form true", func(c *tests.Client, email string) *tests.Response {
			f := loginForm(email, "password")
			f.Set("remember", "true")
			return c.PostForm("/login", f)
		}, false},
		{"form on", func(c *tests.Client, email string) *tests.Response {
			f := loginForm(email, "password")
			f.Set("remember", "on")
			return c.PostForm("/login", f)
		}, true},
		{"form absent", func(c *tests.Client, email string) *tests.Response {
			return c.PostForm("/login", loginForm(email, "password"))
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := inertiaClient(t)
			u := createUser(t, verified)
			res := tc.post(c, u.Email)
			assertRedirect(t, res, "/dashboard")
			assertRemembered(t, res, tc.remember)
		})
	}
}

// A form post reads its fields from the body only, never from the URL
// query, as the throttle key does.
func TestInertiaFormPostsIgnoreQuery(t *testing.T) {
	c, _ := inertiaClient(t)
	u := createUser(t, verified)
	q := url.Values{"email": {u.Email}, "password": {"password"}}.Encode()
	// Each fails as a login with missing fields: back to the form.
	assertRedirect(t, c.PostForm("/login?"+q, url.Values{"remember": {"on"}}), "/login")
	assertRedirect(t, c.PostForm("/login?password=password", url.Values{"email": {u.Email}}), "/login")
	assertRedirect(t, c.Inertia(http.MethodPost, "/login?"+q, map[string]any{"remember": true}), "/login")
	assertRedirect(t, c.Get("/dashboard"), "/login")

	assertRedirect(t, c.PostForm("/forgot-password?email="+url.QueryEscape(u.Email), url.Values{"other": {"x"}}),
		"/forgot-password")
	var n int
	if err := tests.DB(t).QueryRow(context.Background(),
		`SELECT count(*) FROM river_job WHERE kind = 'send_password_reset'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d reset mails queued for the query's email", n)
	}
}

func TestInertiaForgotAndReset(t *testing.T) {
	c, _ := inertiaClient(t)
	u := createUser(t, func(u *models.User) { u.Email = "ada@example.com" })

	// Validation error: back with errors.email, nothing queued.
	assertRedirect(t, from(c, "/forgot-password").Inertia(http.MethodPost, "/forgot-password",
		map[string]any{"email": "not-an-email"}), "/forgot-password")
	p := c.Inertia(http.MethodGet, "/forgot-password", nil).AssertOK().AssertInertia("Auth/ForgotPassword")
	if propErrors(p)["email"] == nil {
		t.Fatalf("props.errors = %v, want email", p["errors"])
	}

	assertRedirect(t, from(c, "/forgot-password").Inertia(http.MethodPost, "/forgot-password",
		map[string]any{"email": " Ada@Example.com "}), "/forgot-password")
	page := c.Inertia(http.MethodGet, "/forgot-password", nil).AssertOK().InertiaPage()
	if got := pageFlash(page)["status"]; got != accounts.ForgotStatus {
		t.Fatalf("flash.status = %v, want %q", got, accounts.ForgotStatus)
	}
	job := rivertest.RequireInserted(context.Background(), t, riverpgxv5.New(tests.DB(t)), &jobs.SendPasswordResetArgs{}, nil)
	if job.Args.Email != "ada@example.com" {
		t.Fatalf("job email %q", job.Args.Email)
	}

	c.DrainJobs()
	sent := c.Mail().Sent()
	if len(sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sent))
	}
	raw := resetLink.FindString(sent[0].Text)
	link, err := url.Parse(raw)
	if raw == "" || err != nil {
		t.Fatalf("no reset link in %q", sent[0].Text)
	}
	token, email := tokenOf(t, link.RequestURI())

	// The new-password page gets the token and the email.
	p = c.Inertia(http.MethodGet, link.RequestURI(), nil).AssertOK().AssertInertia("Auth/ResetPassword")
	if p["token"] != token || p["email"] != email {
		t.Fatalf("props token=%v email=%v, want %q %q", p["token"], p["email"], token, email)
	}

	// A bad token goes back to the form with errors.email.
	badPage := "/reset-password/garbage?email=" + url.QueryEscape(email)
	assertRedirect(t, from(c, badPage).Inertia(http.MethodPost, "/reset-password", map[string]any{
		"token": "garbage", "email": email, "password": "brand new pass", "password_confirmation": "brand new pass",
	}), badPage)
	p = c.Inertia(http.MethodGet, badPage, nil).AssertOK().AssertInertia("Auth/ResetPassword")
	if propErrors(p)["email"] == nil {
		t.Fatalf("props.errors = %v, want email", p["errors"])
	}

	// A good reset goes to /login with the status flash.
	assertRedirect(t, from(c, link.RequestURI()).Inertia(http.MethodPost, "/reset-password", map[string]any{
		"token": token, "email": email, "password": "brand new pass", "password_confirmation": "brand new pass",
	}), "/login")
	page = c.Inertia(http.MethodGet, "/login", nil).AssertOK().InertiaPage()
	if got := pageFlash(page)["status"]; got != accounts.ResetStatus {
		t.Fatalf("flash.status = %v, want %q", got, accounts.ResetStatus)
	}
	if _, err := auth.Attempt(context.Background(), tests.DB(t), u.Email, "brand new pass"); err != nil {
		t.Fatalf("new password: %v", err)
	}
}

func TestInertiaVerifyNotice(t *testing.T) {
	c, _ := inertiaClient(t)
	tests.LoginAs(c, createUser(t), false)
	c.Inertia(http.MethodGet, "/verify-email", nil).AssertOK().AssertInertia("Auth/VerifyEmail")

	v, _ := inertiaClient(t)
	tests.LoginAs(v, createUser(t, verified), false)
	assertRedirect(t, v.Inertia(http.MethodGet, "/verify-email", nil), "/dashboard")
}

// A failed post without a Referer (a no-referrer policy, a privacy
// extension) goes back to its own form, whose page shows the errors once.
func TestInertiaFailuresWithoutReferer(t *testing.T) {
	c, _ := inertiaClient(t)
	u := createUser(t, func(u *models.User) { u.Email = "ada@example.com" })
	token, err := auth.CreateResetToken(context.Background(), tests.DB(t), u.Email)
	if err != nil {
		t.Fatal(err)
	}
	resetPage := "/reset-password/" + url.PathEscape(token) + "?email=ada%40example.com"

	cases := []struct {
		name, post, page, component, field string
		body                               map[string]any
	}{
		{"login", "/login", "/login", "Auth/Login", "email",
			map[string]any{"email": u.Email, "password": "wrong password"}},
		{"register", "/register", "/register", "Auth/Register", "password",
			map[string]any{"name": "Ada", "email": "new@example.com", "password": "short", "password_confirmation": "short"}},
		{"forgot", "/forgot-password", "/forgot-password", "Auth/ForgotPassword", "email",
			map[string]any{"email": "not-an-email"}},
		{"reset", "/reset-password", resetPage, "Auth/ResetPassword", "password",
			map[string]any{"token": token, "email": " Ada@Example.com ", "password": "short", "password_confirmation": "short"}},
		{"reset without token", "/reset-password", "/forgot-password", "Auth/ForgotPassword", "email",
			map[string]any{"token": "", "email": "ada@example.com", "password": "brand new pass", "password_confirmation": "brand new pass"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertRedirect(t, c.Inertia(http.MethodPost, tc.post, tc.body), tc.page)
			p := c.Inertia(http.MethodGet, tc.page, nil).AssertOK().AssertInertia(tc.component)
			if propErrors(p)[tc.field] == nil {
				t.Fatalf("props.errors = %v, want %s", p["errors"], tc.field)
			}
			p = c.Inertia(http.MethodGet, tc.page, nil).AssertOK().AssertInertia(tc.component)
			if errs := propErrors(p); len(errs) != 0 {
				t.Fatalf("errors shown twice: %v", errs)
			}
		})
	}
	// The reset form still works: the failed attempt did not use the token.
	assertRedirect(t, c.Inertia(http.MethodPost, "/reset-password", map[string]any{
		"token": token, "email": u.Email, "password": "brand new pass", "password_confirmation": "brand new pass",
	}), "/login")
}

// The login page links the favicon. (That a plain app links no manifest is
// checked by the generator test and scripts/e2e.sh: --pwa adds one.)
// This is a full (non-Inertia) page load, so it renders views/app.html.
func TestLoginPageLinksFavicon(t *testing.T) {
	c := tests.New(t)
	c.Get("/login").AssertOK().AssertSee(`<link rel="icon" href="/favicon.ico">`)
}
